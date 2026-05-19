package server

import "fmt"

// PeerError represents an error originating from a connected peer.
type PeerError struct {
	PeerID  string
	Message string
	Err     error
}

func (e *PeerError) Error() string {
	var msg string
	if e.Message != "" {
		msg = e.Message
	}

	if e.Err != nil {
		if msg != "" {
			msg += ": " + e.Err.Error()
		} else {
			msg = e.Err.Error()
		}
	}

	if msg != "" && e.PeerID != "" {
		msg += fmt.Sprintf(" (peerID: %s)", e.PeerID)
	}

	return msg
}

func (e *PeerError) Unwrap() error {
	return e.Err
}
