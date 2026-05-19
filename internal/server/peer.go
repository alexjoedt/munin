package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"syscall"
	"time"

	"github.com/rs/xid"
	"golang.org/x/sync/errgroup"

	"github.com/alexjoedt/backoff"
	"github.com/alexjoedt/munin/internal/protocol"
	"github.com/alexjoedt/munin/internal/transport"
)

var (
	ErrPeerClosed = errors.New("peer closed the connection")
	ErrPeerReset  = errors.New("peer reset the connection")
)

type Peer struct {
	logger     *slog.Logger
	id         xid.ID
	conn       net.Conn
	cancelFunc context.CancelFunc

	inC  chan *protocol.Message
	outC chan *protocol.Message
}

func newPeer(conn net.Conn, cancelFunc context.CancelFunc, logger *slog.Logger) *Peer {
	id := xid.New()
	return &Peer{
		logger:     logger.With("peer_id", id, "remote_addr", conn.RemoteAddr()),
		id:         id,
		conn:       transport.New(conn),
		cancelFunc: cancelFunc,

		inC:  make(chan *protocol.Message),
		outC: make(chan *protocol.Message),
	}
}

func (peer *Peer) Serve(ctx context.Context) error {
	pCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer peer.conn.Close()

	peer.logger.Info("peer connected")

	if err := handshake(peer.conn); err != nil {
		return fmt.Errorf("handshake: %w", err)
	}

	// When the context is cancelled, unblock the blocking ReadString by
	// expiring the deadline immediately. The resulting timeout error is
	// detected below and causes the loop to exit cleanly.
	go func() {
		<-pCtx.Done()
		_ = peer.conn.SetDeadline(time.Now())
	}()

	errGrp, eCtx := errgroup.WithContext(pCtx)

	errGrp.Go(func() error { return peer.readLoop(eCtx, peer.conn, peer.inC) })
	errGrp.Go(func() error { return peer.writeLoop(eCtx, peer.conn, peer.outC) })
	errGrp.Go(func() error { return peer.ingressHandler(eCtx, peer.inC) })

	if err := errGrp.Wait(); err != nil {
		return fmt.Errorf("peer exited with an error: %w", err)
	}

	return nil
}

// Close cancels the peer's context, triggering a graceful shutdown.
func (peer *Peer) Close() {
	if peer.cancelFunc != nil {
		peer.cancelFunc()
	}
}

func (peer *Peer) readLoop(ctx context.Context, conn net.Conn, in chan<- *protocol.Message) error {
	defer func() {
		close(peer.inC)
		peer.cancelFunc()
	}()

	for {
		if err := conn.SetReadDeadline(time.Now().Add(protocol.ReadTimeout)); err != nil {
			_, err = handleErr(err, peer.id.String())
			return fmt.Errorf("peer read: set read deadline: %w", err)
		}

		msg, err := protocol.Read(conn)
		if err != nil {
			shouldRetry, peerErr := handleErr(err, peer.id.String())
			if shouldRetry && ctx.Err() == nil {
				peer.logger.Warn("peer read", "error", err)
				continue
			}
			return peerErr
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("peer read: %w", ctx.Err())
		case in <- msg:
		}
	}
}

func (peer *Peer) writeLoop(ctx context.Context, conn net.Conn, out <-chan *protocol.Message) error {
	defer func() {
		peer.cancelFunc()
	}()

	maxRetries := 3

	for {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-out:
			if !ok {
				return errors.New("out channel closed")
			}

			err := conn.SetWriteDeadline(time.Now().Add(protocol.WriteTimeout))
			if err != nil {
				_, err = handleErr(err, peer.id.String())
				return err
			}

			if err := peer.writeWithRetry(ctx, conn, msg, maxRetries); err != nil {
				return err
			}
		}
	}
}

func (peer *Peer) writeWithRetry(ctx context.Context, conn net.Conn, msg *protocol.Message, retries int) error {
	const (
		wait    = 150 * time.Millisecond
		minWait = 100 * time.Millisecond
		maxWait = 500 * time.Millisecond
		factor  = 1.2
	)

	bf := backoff.NewDecorrelated(
		wait, factor,
		backoff.WithJitter(),
		backoff.WithMaxRetries(retries),
		backoff.WithMinInterval(minWait),
		backoff.WithMaxInterval(maxWait),
	)

	for ctx.Err() == nil {
		_, err := protocol.Write(conn, msg)
		if err != nil {
			shouldRetry, peerErr := handleErr(err, peer.id.String())
			if shouldRetry && ctx.Err() == nil {
				peer.logger.Warn("peer write", "error", err)
				delay, ok := bf.Next()
				if !ok {
					return fmt.Errorf("write failed after %d retries", retries)
				}
				time.Sleep(delay)
				continue
			}
			return peerErr
		}
		return nil
	}

	return nil
}

func (peer *Peer) ingressHandler(ctx context.Context, in <-chan *protocol.Message) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-in:
			if !ok {
				return nil
			}
			peer.logger.Info("message received", "type", msg.Type.String())
			// TODO: dispatch messages
		}
	}
}

// handshake performs the protocol handshake synchronously.
// It applies a deadline of [protocol.HandshakeTimeout].
func handshake(raw net.Conn) error {
	if err := raw.SetDeadline(time.Now().Add(protocol.HandshakeTimeout)); err != nil {
		return fmt.Errorf("handshake set deadline: %w", err)
	}
	defer raw.SetDeadline(time.Time{}) //nolint:errcheck // best-effort deadline clear

	incoming, err := protocol.Read(raw)
	if err != nil {
		return fmt.Errorf("read incoming handshake messge: %w", err)
	}

	if incoming.MagicByte != protocol.MagicByte {
		return fmt.Errorf("invalid magic byte uint32(%d)", incoming.MagicByte)
	}

	if incoming.Type != protocol.TypeHandshake {
		return fmt.Errorf("unexpected messge type: %s", incoming.Type.String())
	}

	reply := protocol.NewMessage(protocol.TypeHandshake, nil)
	if _, err := protocol.Write(raw, reply); err != nil {
		return fmt.Errorf("write handshake reply: %w", err)
	}

	return nil
}

// handleErr classifies a read error into one of three outcomes:
//   - true, nil  — transient error (e.g. idle timeout); caller should retry the read.
//   - false, nil — connection was closed cleanly (locally or by context); no action needed.
//   - false, err — connection was lost or an unexpected error occurred; caller should return the error.
func handleErr(err error, peerID string) (bool, error) {
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.ErrClosedPipe):
		// Remote peer closed the connection cleanly or dropped it mid-message.
		return false, &PeerError{Err: fmt.Errorf("%w: %w", ErrPeerClosed, err), PeerID: peerID}
	case errors.Is(err, net.ErrClosed):
		// Connection was closed locally (e.g. context cancellation triggered SetDeadline).
		return false, nil
	}

	netErr, ok := errors.AsType[*net.OpError](err)
	if !ok {
		return false, err
	}

	switch {
	case errors.Is(netErr.Err, syscall.ECONNRESET):
		// Remote peer reset the connection abruptly.
		return false, &PeerError{Err: fmt.Errorf("%w: %w", ErrPeerReset, err), PeerID: peerID}
	case netErr.Timeout():
		// Read deadline expired — idle timeout (retry) or context cancellation (checked by caller).
		return true, nil
	default:
		return false, &PeerError{Err: err, PeerID: peerID}
	}
}
