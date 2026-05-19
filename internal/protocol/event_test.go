package protocol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/rs/xid"
)

func TestEventUnmarshalBinary(t *testing.T) {
	fixedID := xid.ID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C}
	anotherID := xid.ID{0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1A, 0x1B}

	tests := []struct {
		name        string
		binaryEvent []byte
		want        *PublishEvent
		wantErr     bool
	}{
		{
			name:        "event with topic and data",
			binaryEvent: eventBinary(t, fixedID, "users.created", []byte(`{"email": "test@munin.com"}`)),
			want: &PublishEvent{
				Event: Event{ID: fixedID, Topic: "users.created"},
				Data:  []byte(`{"email": "test@munin.com"}`),
			},
		},
		{
			name:        "event with empty topic and empty data",
			binaryEvent: eventBinary(t, anotherID, "", []byte{}),
			want:        &PublishEvent{Event: Event{ID: anotherID, Topic: ""}, Data: []byte{}},
		},
		{
			name:        "event with topic and empty data",
			binaryEvent: eventBinary(t, anotherID, "users.updated", []byte{}),
			want: &PublishEvent{
				Event: Event{ID: anotherID, Topic: "users.updated"},
				Data:  []byte{},
			},
		},
		{
			name:        "event with empty topic and data",
			binaryEvent: eventBinary(t, anotherID, "", []byte(`{"ok":true}`)),
			want:        &PublishEvent{Event: Event{ID: anotherID, Topic: ""}, Data: []byte(`{"ok":true}`)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := &PublishEvent{}
			err := event.UnmarshalWire(tt.binaryEvent)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("UnmarshalBinary(): error = nil; want non-nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("UnmarshalBinary(): error = %v; want nil", err)
			}

			if !reflect.DeepEqual(tt.want, event) {
				t.Fatalf("want %v, got %v", tt.want, event)
			}
		})
	}
}

func TestEventMarshalBinary(t *testing.T) {
	fixedID := xid.ID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0B, 0x0C}

	tests := []struct {
		name    string
		event   *PublishEvent
		want    []byte
		wantErr bool
		errIs   error
	}{
		{
			name: "marshal event with topic and data",
			event: &PublishEvent{
				Event: Event{ID: fixedID, Topic: "orders.created"},
				Data:  []byte(`{"order_id":42}`),
			},
			want: eventBinary(t, fixedID, "orders.created", []byte(`{"order_id":42}`)),
		},
		{
			name: "marshal event with empty topic and empty data",
			event: &PublishEvent{
				Event: Event{ID: fixedID, Topic: ""},
				Data:  []byte{},
			},
			want: eventBinary(t, fixedID, "", []byte{}),
		},
		{
			name: "topic exceeding max uint16 returns error",
			event: &PublishEvent{
				Event: Event{ID: fixedID, Topic: strings.Repeat("a", int(math.MaxUint16)+1)},
				Data:  []byte(`{"ok":true}`),
			},
			wantErr: true,
			errIs:   ErrTopicExceedsMaxLength,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.event.MarshalWire()

			if tt.wantErr {
				if err == nil {
					t.Fatalf("MarshalBinary() error = nil, want non-nil")
				}

				if tt.errIs != nil && !errors.Is(err, tt.errIs) {
					t.Fatalf("MarshalBinary() error = %v, want error matching %v", err, tt.errIs)
				}

				return
			}

			if err != nil {
				t.Fatalf("MarshalBinary() unexpected error = %v", err)
			}

			if !bytes.Equal(got, tt.want) {
				t.Fatalf("MarshalBinary() bytes mismatch\nwant: % X\ngot:  % X", tt.want, got)
			}
		})
	}
}

func TestEventMarshalBinary_WireSegments(t *testing.T) {
	fixedID := xid.ID{0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1A, 0x1B}

	tests := []struct {
		name  string
		event *PublishEvent
	}{
		{
			name: "non-empty topic and data",
			event: &PublishEvent{
				Event: Event{ID: fixedID, Topic: "invoice.paid"},
				Data:  []byte(`{"invoice_id":"inv-1","paid":true}`),
			},
		},
		{
			name: "empty topic and data",
			event: &PublishEvent{
				Event: Event{ID: fixedID, Topic: ""},
				Data:  []byte{},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.event.MarshalWire()
			if err != nil {
				t.Fatalf("MarshalBinary() unexpected error = %v", err)
			}

			topicBytes := []byte(tt.event.Topic)
			dataBytes := []byte(tt.event.Data)
			wantLen := 12 + 2 + len(topicBytes) + 4 + len(dataBytes)
			if len(got) != wantLen {
				t.Fatalf("MarshalBinary() len = %d, want %d", len(got), wantLen)
			}

			offset := 0

			if !bytes.Equal(got[offset:offset+12], tt.event.ID[:]) {
				t.Fatalf("ID mismatch\nwant: % X\ngot:  % X", tt.event.ID[:], got[offset:offset+12])
			}
			offset += 12

			topicLen := int(binary.BigEndian.Uint16(got[offset : offset+2]))
			if topicLen != len(topicBytes) {
				t.Fatalf("TopicLen mismatch = %d, want %d", topicLen, len(topicBytes))
			}
			offset += 2

			if !bytes.Equal(got[offset:offset+topicLen], topicBytes) {
				t.Fatalf("Topic mismatch\nwant: % X\ngot:  % X", topicBytes, got[offset:offset+topicLen])
			}
			offset += topicLen

			dataLen := int(binary.BigEndian.Uint32(got[offset : offset+4]))
			if dataLen != len(dataBytes) {
				t.Fatalf("DataLen mismatch = %d, want %d", dataLen, len(dataBytes))
			}
			offset += 4

			if !bytes.Equal(got[offset:offset+dataLen], dataBytes) {
				t.Fatalf("Data mismatch\nwant: % X\ngot:  % X", dataBytes, got[offset:offset+dataLen])
			}
		})
	}
}

func eventBinary(t *testing.T, id xid.ID, topic string, data []byte) []byte {
	t.Helper()
	topicBytes := []byte(topic)
	buf := make([]byte, 12+2+len(topicBytes)+4+len(data))
	offset := 0

	offset += copy(buf[offset:], id[:])
	binary.BigEndian.PutUint16(buf[offset:], uint16(len(topicBytes)))
	offset += 2
	offset += copy(buf[offset:], topicBytes)
	binary.BigEndian.PutUint32(buf[offset:], uint32(len(data)))
	offset += 4
	copy(buf[offset:], data)

	return buf
}
