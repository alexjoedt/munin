package storage

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
)

const (
	headerSize     = 8
	maxPayloadSize = 1024 * 1024 // 1 MB
)

type LogEntry struct {
	Length  uint32 // 4B
	CRC32   uint32 // 4B
	Payload []byte // N
}

func NewLogEntry(payload []byte) *LogEntry {
	if len(payload) > math.MaxUint32 {
		panic("length of payload exceeds uint32")
	}

	return &LogEntry{
		Length:  uint32(len(payload)),
		CRC32:   crc32.ChecksumIEEE(payload),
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

func readLogEntry(r io.Reader) (*LogEntry, error) {
	buf := make([]byte, headerSize)
	_, err := io.ReadFull(r, buf)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, err //nolint: wrapcheck // io.EOF
		}
		return nil, fmt.Errorf("read log entry: %w", err)
	}
	offset := 0
	dataLen := binary.BigEndian.Uint32(buf[offset:4])
	offset += 4

	expCRC32 := binary.BigEndian.Uint32(buf[offset:])

	if dataLen > maxPayloadSize {
		return nil, errors.New("payload size exceeds maximum")
	}

	payload := make([]byte, dataLen)
	_, err = io.ReadFull(r, payload)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.ErrUnexpectedEOF //nolint: wrapcheck // io.EOF
		}
		return nil, fmt.Errorf("read data from log entry: %w", err)
	}

	gotCRC32 := crc32.ChecksumIEEE(payload)

	if gotCRC32 != expCRC32 {
		return nil, errors.New("corrupted log entry")
	}

	return &LogEntry{
		Length:  dataLen,
		CRC32:   gotCRC32,
		Payload: payload,
	}, nil
}
