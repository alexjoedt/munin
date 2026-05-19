package protocol

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type errorReader struct {
	err error
}

func (r errorReader) Read(_ []byte) (int, error) {
	if r.err == nil {
		return 0, errors.New("errorReader err is nil")
	}
	return 0, r.err
}

type failWriter struct{ err error }

func (f failWriter) Write(_ []byte) (int, error) { return 0, f.err }

func TestRead(t *testing.T) {
	payload := []byte(`{"foo":"bar"}`)
	msg := NewMessage(TypePublish, payload)
	data, err := msg.MarshalWire()
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	noPayloadMsg := NewMessage(TypeHandshake, nil)
	noPayloadData, err := noPayloadMsg.MarshalWire()
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	testCases := []struct {
		name           string
		reader         io.Reader
		wantMessage    *Message
		wantErr        bool
		wantErrContain string
	}{
		{
			name:        "valid message with payload",
			reader:      bytes.NewReader(data),
			wantMessage: msg,
		},
		{
			name:        "valid message without payload",
			reader:      bytes.NewReader(noPayloadData),
			wantMessage: noPayloadMsg,
		},
		{
			name:           "header short read",
			reader:         bytes.NewReader(data[:HeaderLength-1]),
			wantErr:        true,
			wantErrContain: "read header",
		},
		{
			name:           "header reader error",
			reader:         errorReader{err: io.ErrUnexpectedEOF},
			wantErr:        true,
			wantErrContain: "read header: unexpected EOF",
		},
		{
			name:           "payload short read",
			reader:         bytes.NewReader(data[:HeaderLength+len(payload)-1]),
			wantErr:        true,
			wantErrContain: "read payload",
		},
		{
			name:           "payload reader error",
			reader:         io.MultiReader(bytes.NewReader(data[:HeaderLength]), errorReader{err: io.ErrUnexpectedEOF}),
			wantErr:        true,
			wantErrContain: "read payload: unexpected EOF",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gotMsg, readErr := Read(tc.reader)
			if tc.wantErr {
				if readErr == nil {
					t.Fatal("expected error, got nil")
				}
				if tc.wantErrContain != "" && !strings.Contains(readErr.Error(), tc.wantErrContain) {
					t.Fatalf("expected error to contain %q, got %q", tc.wantErrContain, readErr.Error())
				}
				if gotMsg != nil {
					t.Fatalf("expected nil message, got %v", gotMsg)
				}
				return
			}
			if readErr != nil {
				t.Fatalf("unexpected error: %v", readErr)
			}
			if gotMsg == nil {
				t.Fatal("expected message, got nil")
			}
			if !bytes.Equal(gotMsg.Payload, tc.wantMessage.Payload) {
				t.Errorf("payload: expected %s, got %s", tc.wantMessage.Payload, gotMsg.Payload)
			}
			if gotMsg.Type != tc.wantMessage.Type {
				t.Errorf("type: expected %d, got %d", tc.wantMessage.Type, gotMsg.Type)
			}
			if gotMsg.Length != tc.wantMessage.Length {
				t.Errorf("length: expected %d, got %d", tc.wantMessage.Length, gotMsg.Length)
			}
		})
	}
}

func TestWrite(t *testing.T) {
	payload := []byte(`{"topic":"t","data":"x"}`)
	msg := NewMessage(TypePublish, payload)

	tests := []struct {
		name       string
		msg        *Message
		w          io.Writer
		wantN      int
		wantErr    bool
		errContain string
	}{
		{
			name:  "valid message",
			msg:   msg,
			w:     &bytes.Buffer{},
			wantN: HeaderLength + len(payload),
		},
		{
			name:       "nil message propagates marshal error",
			msg:        nil,
			w:          &bytes.Buffer{},
			wantErr:    true,
			errContain: "marshal",
		},
		{
			name:       "writer error propagates",
			msg:        msg,
			w:          failWriter{err: errors.New("disk full")},
			wantErr:    true,
			errContain: "disk full",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := Write(tt.w, tt.msg)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.errContain != "" && !strings.Contains(err.Error(), tt.errContain) {
					t.Fatalf("error %q does not contain %q", err, tt.errContain)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if n != tt.wantN {
				t.Fatalf("wrote %d bytes, want %d", n, tt.wantN)
			}

			// Round-trip: bytes written must decode back to the original message.
			buf := tt.w.(*bytes.Buffer)
			var got Message
			if err := got.UnmarshalWire(buf.Bytes()); err != nil {
				t.Fatalf("round-trip unmarshal: %v", err)
			}
			if !bytes.Equal(got.Payload, payload) {
				t.Fatalf("payload mismatch: got %q want %q", got.Payload, payload)
			}
		})
	}
}
