package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	HeaderLength = 10
	MagicByte    = 0x0539
	Version      = 1
)

type Header struct {
	MagicByte uint32 // 4 Byte
	Version   uint8  // 1 Byte
	Type      Type   // 1 Byte
	Length    uint32 // 4 Byte
}

// MarshalWire marshals [Header] in the wire format.
func (h *Header) MarshalWire() ([]byte, error) {
	if h == nil {
		return nil, errors.New("header is nil")
	}

	buf := make([]byte, HeaderLength)
	binary.LittleEndian.PutUint32(buf, h.MagicByte)
	buf[4] = h.Version
	buf[5] = uint8(h.Type)
	binary.BigEndian.PutUint32(buf[6:10], h.Length)

	return buf, nil
}

// UnmarshalWire unmarshals [Header] from the wire format.
func (h *Header) UnmarshalWire(b []byte) error {
	if h == nil {
		return errors.New("header is nil")
	}

	if len(b) < HeaderLength {
		return fmt.Errorf("buffer too short for header: got=%d want>=%d", len(b), HeaderLength)
	}

	offset := 0
	h.MagicByte = binary.LittleEndian.Uint32(b[offset : offset+4])
	offset += 4

	h.Version = b[offset]
	offset++

	h.Type = Type(b[offset])
	offset++

	h.Length = binary.BigEndian.Uint32(b[offset : offset+4])

	return nil
}

// Message is the message that represents the wire format, it acts as envelope to transport the message type payload.
//
//	| MagicByte (4B) | Version (1B) | Type (1B) | Length (4B) | Payload (N) |
type Message struct {
	Header

	Payload []byte
}

type Type uint8

const (
	TypeUnknown Type = iota
	TypeHandshake
	TypeHeartbeat
	TypePublish
	TypeSubscribe
	TypeAck
)

func (t Type) String() string {
	switch t {
	case TypeHandshake:
		return "Handshake"
	case TypeHeartbeat:
		return "Heartbeat"
	case TypePublish:
		return "Publish"
	case TypeSubscribe:
		return "Subscribe"
	case TypeAck:
		return "Ack"
	default:
		return "Unknown"
	}
}

// NewMessage is a helper for a munin message.
func NewMessage(t Type, event []byte) *Message {
	payloadLen := len(event)
	length := uint32(math.MaxUint32)
	if payloadLen <= math.MaxUint32 {
		length = uint32(payloadLen)
	}

	return &Message{
		Header: Header{
			MagicByte: MagicByte,
			Version:   Version,
			Type:      t,
			Length:    length,
		},
		Payload: event,
	}
}

// MarshalWire marshals [Message] in the wire format.
func (msg *Message) MarshalWire() ([]byte, error) {
	if msg == nil {
		return nil, errors.New("message is nil")
	}
	payloadLen := len(msg.Payload)
	if payloadLen > math.MaxUint32 {
		return nil, fmt.Errorf("payload too large: %d bytes", payloadLen)
	}

	if msg.Length != uint32(payloadLen) {
		return nil, fmt.Errorf("message length mismatch: header=%d payload=%d", msg.Length, payloadLen)
	}

	headerData, err := msg.Header.MarshalWire()
	if err != nil {
		return nil, err
	}

	buf := make([]byte, HeaderLength+payloadLen)
	copy(buf, headerData)
	copy(buf[10:], msg.Payload)

	return buf, nil
}

func (msg *Message) UnmarshalWire(b []byte) error {
	if msg == nil {
		return errors.New("message is nil")
	}

	if len(b) < HeaderLength {
		return fmt.Errorf("buffer too short for header: got=%d want>=%d", len(b), HeaderLength)
	}

	if err := msg.Header.UnmarshalWire(b[:HeaderLength]); err != nil {
		return err
	}

	payloadEnd := HeaderLength + int(msg.Length)
	if payloadEnd > len(b) {
		return fmt.Errorf("buffer too short for payload: got=%d need=%d", len(b), payloadEnd)
	}

	msg.Payload = append(msg.Payload[:0], b[HeaderLength:payloadEnd]...)

	return nil
}
