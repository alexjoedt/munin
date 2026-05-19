package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/alexjoedt/munin/internal/protocol"
)

func TestReadLoop(t *testing.T) {
	tests := []struct {
		name    string
		send    func(t *testing.T, client net.Conn)
		wantMsg *protocol.Message
		wantErr error
	}{
		{
			name: "valid handshake message is forwarded to inC",
			send: func(t *testing.T, client net.Conn) {
				t.Helper()
				msg := protocol.NewMessage(protocol.TypeHandshake, []byte(`{}`))
				data, err := msg.MarshalWire()
				if err != nil {
					t.Fatal(err)
				}
				if _, err = client.Write(data); err != nil {
					t.Fatal(err)
				}
			},
			wantMsg: protocol.NewMessage(protocol.TypeHandshake, []byte(`{}`)),
		},
		{
			name: "valid heartbeat message is forwarded to inC",
			send: func(t *testing.T, client net.Conn) {
				t.Helper()
				msg := protocol.NewMessage(protocol.TypeHeartbeat, nil)
				data, err := msg.MarshalWire()
				if err != nil {
					t.Fatal(err)
				}
				if _, err = client.Write(data); err != nil {
					t.Fatal(err)
				}
			},
			wantMsg: protocol.NewMessage(protocol.TypeHeartbeat, nil),
		},
		{
			name: "remote close returns ErrPeerClosed",
			send: func(_ *testing.T, client net.Conn) {
				client.Close()
			},
			wantErr: ErrPeerClosed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverConn, clientConn := net.Pipe()
			t.Cleanup(func() {
				serverConn.Close()
				clientConn.Close()
			})

			logger := slog.New(slog.DiscardHandler)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			peer := newPeer(serverConn, cancel, logger)

			errC := make(chan error, 1)
			go func() {
				errC <- peer.readLoop(ctx, serverConn, peer.inC)
			}()

			tt.send(t, clientConn)

			if tt.wantMsg != nil {
				assertMessage(t, peer.inC, errC, tt.wantMsg)
				clientConn.Close()
			}

			assertLoopExit(t, errC, tt.wantErr)
		})
	}
}

// assertMessage waits for a message on inC and deep-equals it against want.
func assertMessage(t *testing.T, inC <-chan *protocol.Message, errC <-chan error, want *protocol.Message) {
	t.Helper()
	select {
	case got, ok := <-inC:
		if !ok {
			t.Fatal("inC closed before message was delivered")
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v; want %v", got, want)
		}
	case <-errC:
		t.Fatal("readLoop exited before delivering message")
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

// assertLoopExit waits for readLoop to return and checks the error.
func assertLoopExit(t *testing.T, errC <-chan error, wantErr error) {
	t.Helper()
	select {
	case err := <-errC:
		if wantErr != nil && !errors.Is(err, wantErr) {
			t.Fatalf("got error %v; want %v", err, wantErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for readLoop to exit")
	}
}

func TestWriteLoop(t *testing.T) {
	tests := []struct {
		name    string
		act     func(t *testing.T, peer *Peer, client net.Conn, cancel context.CancelFunc)
		wantErr error
	}{
		{
			name: "valid message is written to conn",
			act: func(t *testing.T, peer *Peer, client net.Conn, cancel context.CancelFunc) {
				t.Helper()
				want := protocol.NewMessage(protocol.TypeHandshake, []byte(`{}`))
				peer.outC <- want
				assertWritten(t, client, want)
				cancel()
			},
			wantErr: nil,
		},
		{
			name: "context cancel returns nil",
			act: func(_ *testing.T, _ *Peer, _ net.Conn, cancel context.CancelFunc) {
				cancel()
			},
			wantErr: nil,
		},
		{
			name: "remote close returns ErrPeerClosed",
			act: func(_ *testing.T, peer *Peer, client net.Conn, _ context.CancelFunc) {
				client.Close()
				peer.outC <- protocol.NewMessage(protocol.TypeHeartbeat, nil)
			},
			wantErr: ErrPeerClosed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverConn, clientConn := net.Pipe()
			t.Cleanup(func() {
				serverConn.Close()
				clientConn.Close()
			})

			logger := slog.New(slog.DiscardHandler)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			peer := newPeer(serverConn, cancel, logger)

			errC := make(chan error, 1)
			go func() {
				errC <- peer.writeLoop(ctx, serverConn, peer.outC)
			}()

			tt.act(t, peer, clientConn, cancel)

			assertLoopExit(t, errC, tt.wantErr)
		})
	}
}

// assertWritten reads one message from client and deep-equals it against want.
func assertWritten(t *testing.T, client net.Conn, want *protocol.Message) {
	t.Helper()
	if err := client.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	got, err := protocol.Read(client)
	if err != nil {
		t.Fatalf("reading written message from client: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v; want %v", got, want)
	}
}
