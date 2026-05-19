package protocol

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/rs/xid"
)

var (
	ErrTopicExceedsMaxLength = errors.New("topic exceeds max length")
)

type Event struct {
	ID    xid.ID `json:"id"`    // 12 Bytes
	Topic string `json:"topic"` // N Bytes
}

// PublishEvent is the payload enveloped in a [TypePublish] Message.
// Wire format:
//
//	| ID (12B) | TopicLen (2B) | Topic (N) | DataLen (4B) | Data (N) |
type PublishEvent struct {
	Event

	Data json.RawMessage `json:"data"` // N Bytes
}

func NewPublishEvent(topic string, data []byte) *PublishEvent {
	return &PublishEvent{
		Event: Event{
			ID:    xid.New(),
			Topic: topic,
		},

		Data: data,
	}
}

// MarshalWire marshals [PublishEvent] into a binary format.
func (e *PublishEvent) MarshalWire() ([]byte, error) {
	topic := []byte(e.Topic)
	if len(topic) > math.MaxUint16 {
		return nil, fmt.Errorf("event: %w", ErrTopicExceedsMaxLength)
	}

	buf := make([]byte, 12+2+len(topic)+4+len(e.Data))
	offset := 0

	offset += copy(buf[offset:], e.ID[:])

	binary.BigEndian.PutUint16(buf[offset:], uint16(len(topic)))
	offset += 2

	offset += copy(buf[offset:], topic)

	binary.BigEndian.PutUint32(buf[offset:], uint32(len(e.Data)))
	offset += 4

	copy(buf[offset:], e.Data)

	return buf, nil
}

func (e *PublishEvent) UnmarshalWire(b []byte) error {
	offset := 0

	id, err := xid.FromBytes(b[:12])
	if err != nil {
		return fmt.Errorf("parse id: %w", err)
	}
	e.ID = id
	offset += 12

	topicLen := int(binary.BigEndian.Uint16(b[offset : offset+2]))
	offset += 2

	e.Topic = string(b[offset : offset+topicLen])
	offset += topicLen

	dataLen := int(binary.BigEndian.Uint32(b[offset : offset+4]))
	offset += 4

	e.Data = b[offset : offset+dataLen]

	return nil
}

// Message wraps the event in a [TypePublish] [Message] ready for the wire.
// The caller retains the event to access its ID for response correlation.
func (e *PublishEvent) Message() (*Message, error) {
	data, err := e.MarshalWire()
	if err != nil {
		return nil, err
	}
	return NewMessage(TypePublish, data), nil
}

type FetchEvent struct {
	Event

	// TODO
}

type AckEvent struct {
	Event

	// TODO
}

type SubscribeEvent struct {
	Event

	// TODO

}
