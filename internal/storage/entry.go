package storage

import (
	"encoding/binary"
	"fmt"
	"io"
)

type LogEntry struct {
	Length  uint32 // 4B
	CRC32   uint32 // 4B
	Payload []byte // N
}

func NewLogEntry(payload []byte) *LogEntry {
	length := uint32(len(payload))
	// TODO: compute crc32

	return &LogEntry{
		Length:  length,
		CRC32:   0, // TODO
		Payload: payload,
	}
}

func writeLogEntry(w io.Writer, le *LogEntry) (int, error) {
	buf := make([]byte, 4+4+le.Length)
	offset := 0

	binary.BigEndian.PutUint32(buf[offset:], le.Length)
	offset += 4
	binary.BigEndian.PutUint32(buf[offset:], le.CRC32)
	offset += 4
	copy(buf[offset:], le.Payload)

	n, err := w.Write(buf)
	if err != nil {
		return 0, fmt.Errorf("write log entry: %w", err)
	}
	return n, nil
}
