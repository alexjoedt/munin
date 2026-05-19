package protocol

import (
	"fmt"
	"io"
)

// Read reads a single [Message] from r.
func Read(r io.Reader) (*Message, error) {
	headerBuf := make([]byte, HeaderLength)
	if _, err := io.ReadFull(r, headerBuf); err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}

	var h Header
	if err := h.UnmarshalWire(headerBuf); err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}

	if h.Length == 0 {
		return &Message{Header: h}, nil
	}

	payload := make([]byte, h.Length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, fmt.Errorf("read payload: %w", err)
	}

	return &Message{Header: h, Payload: payload}, nil
}

// Write marshals msg into its wire format and writes it to w.
// It returns the number of bytes written to w.
func Write(w io.Writer, msg *Message) (int, error) {
	data, err := msg.MarshalWire()
	if err != nil {
		return 0, fmt.Errorf("marshal: %w", err)
	}
	return w.Write(data)
}
