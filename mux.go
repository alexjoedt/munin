package munin

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/rs/xid"
)

// Mux is the multiplexer that dispatches messages to the right handler
type Mux struct {
	mu      sync.RWMutex
	handler map[xid.ID]HandlerFunc
}

func (m *Mux) Handle(id xid.ID, event *Event) error {
	m.mu.RLock()
	handler, ok := m.handler[id]
	if !ok {
		m.mu.RUnlock()
		return errors.New("no handler registred")
	}
	m.mu.RUnlock()

	fmt.Println("handle event", event.ID.String())
	return handler(event)
}

type HandlerFunc func(event *Event) error

type Event struct {
	ID      xid.ID
	Topic   string
	Payload json.RawMessage
}
