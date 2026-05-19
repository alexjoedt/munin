package protocol

import "time"

const (
	HandshakeTimeout = 5 * time.Second
	ReadTimeout      = 15 * time.Second
	WriteTimeout     = 15 * time.Second
	Timeout          = 15 * time.Second
)
