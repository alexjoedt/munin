package munin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alexjoedt/munin/internal/protocol"
	"github.com/alexjoedt/munin/internal/server"
	"github.com/alexjoedt/munin/internal/transport"
	"github.com/rs/xid"
)

var ErrConnectionClosed = errors.New("munin: connection closed")

const (
	// msgBufferSize is the capacity of the inbound and outbound message channels.
	msgBufferSize = 64
)

type Conn struct {
	logger *slog.Logger
	addr   string
	raw    *transport.Conn

	mux *Mux

	isConnected atomic.Bool

	outC chan *protocol.Message // writeLoop drains this
	inC  chan *protocol.Message // readLoop fills this; caller reads via Messages()

	// done is closed by closeWithError to unblock any pending Send calls.
	done chan struct{}
	// cancel cancels the internal context, triggering the deadline-setter goroutine.
	cancel context.CancelFunc

	wg        sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

func Dial(ctx context.Context, addr string) (*Conn, error) {
	address, err := server.ParseAddr(addr)
	if err != nil {
		return nil, fmt.Errorf("address: %w", err)
	}

	var d net.Dialer
	raw, err := d.DialContext(ctx, address.Network, address.Address())
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}

	if err = handshake(raw); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("handshake: %w", err)
	}

	cCtx, cancel := context.WithCancel(ctx)
	c := &Conn{
		addr:        address.String(),
		raw:         transport.New(raw),
		mux:         &Mux{handler: make(map[xid.ID]HandlerFunc)},
		outC:        make(chan *protocol.Message, msgBufferSize),
		inC:         make(chan *protocol.Message, msgBufferSize),
		done:        make(chan struct{}),
		cancel:      cancel,
		isConnected: atomic.Bool{},
	}

	// When the context is cancelled, immediately expire the deadline so
	// the blocking protocol.Read in readLoop unblocks cleanly.
	go func() {
		<-cCtx.Done()
		_ = raw.SetDeadline(time.Now())
	}()

	c.wg.Go(func() { c.readLoop(cCtx) })
	c.wg.Go(func() { c.writeLoop(cCtx) })
	// TODO: heartbeat ticker

	c.isConnected.Store(true)
	return c, nil
}

func (conn *Conn) Publish(ctx context.Context, namespace string, payload []byte) (PublishResult, error) {
	// TODO
	return PublishResult{}, nil
}

// handshake performs the protocol handshake synchronously.
// It applies a deadline of a 5-second.
func handshake(raw net.Conn) error {
	if err := raw.SetDeadline(time.Now().Add(protocol.HandshakeTimeout)); err != nil {
		return fmt.Errorf("set deadline: %w", err)
	}
	defer raw.SetDeadline(time.Time{}) //nolint:errcheck // best-effort deadline clear

	msg := protocol.NewMessage(protocol.TypeHandshake, nil)
	if _, err := protocol.Write(raw, msg); err != nil {
		return fmt.Errorf("write handshake: %w", err)
	}

	reply, err := protocol.Read(raw)
	if err != nil {
		return fmt.Errorf("read reply: %w", err)
	}

	// TODO: check magic byte
	if reply.Type != protocol.TypeHandshake {
		return fmt.Errorf("unexpected reply type: %s", reply.Type)
	}
	return nil
}

func (conn *Conn) readLoop(ctx context.Context) {
	defer close(conn.inC)

	for {
		_ = conn.raw.SetDeadline(time.Now().Add(protocol.ReadTimeout))

		msg, err := protocol.Read(conn.raw)
		if err != nil {
			fmt.Println("read error", err)
			if ctx.Err() != nil {
				return // closed intentionally
			}
			var netErr *net.OpError
			if errors.As(err, &netErr) && netErr.Timeout() {
				continue // idle timeout — not fatal
			}
			conn.closeWithError(fmt.Errorf("read: %w", err))
			return
		}
		conn.logger.Info("message received", "type", msg.Type, "payload", string(msg.Payload))

		// Heartbeat is handled transparently — reply and don't surface to caller.
		if msg.Type == protocol.TypeHeartbeat {
			_ = conn.enqueue(protocol.NewMessage(protocol.TypeHeartbeat, nil))
			continue
		}

		select {
		case conn.inC <- msg:
		case <-ctx.Done():
			return
		}
	}
}

func (conn *Conn) writeLoop(ctx context.Context) {
	for {
		select {
		case msg, ok := <-conn.outC:
			if !ok {
				return
			}

			if _, err := protocol.Write(conn.raw, msg); err != nil {
				if ctx.Err() != nil {
					return
				}
				conn.closeWithError(fmt.Errorf("write: %w", err))
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// send enqueues msg for internal delivery. Returns ErrConnectionClosed if the
// connection is no longer active.
func (conn *Conn) send(msg *protocol.Message) error {
	select {
	case conn.outC <- msg:
		return nil
	case <-conn.done:
		return ErrConnectionClosed
	}
}

// messages returns the inbound message channel. The channel is closed when
// the connection terminates. Callers should check Err() afterwards.
func (conn *Conn) messages() <-chan *protocol.Message {
	return conn.inC
}

// Err returns the first non-nil error that caused the connection to close.
// Only meaningful after Messages() is closed.
func (conn *Conn) Err() error {
	return conn.closeErr
}

func (conn *Conn) IsConnected() bool {
	return conn.isConnected.Load()
}

// Close shuts down the connection and waits for both loops to exit.
func (conn *Conn) Close() error {
	conn.closeWithError(nil)
	conn.wg.Wait()
	return conn.closeErr
}

func (conn *Conn) closeWithError(err error) {
	conn.closeOnce.Do(func() {
		conn.closeErr = err
		conn.cancel()        // triggers the deadline-setter goroutine; unblocks readLoop
		_ = conn.raw.Close() // belt-and-suspenders
		close(conn.done)     // unblocks any Send() waiting on the connection
		conn.isConnected.Store(false)
	})
}

// enqueue is the non-blocking internal send path used for heartbeat replies.
func (conn *Conn) enqueue(msg *protocol.Message) error {
	select {
	case conn.outC <- msg:
		return nil
	default:
		return errors.New("send buffer full")
	}
}
