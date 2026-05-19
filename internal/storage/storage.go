package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const (
	logLocation = "./test"
)

// AppendLog manages events per topic
type AppendLog struct {
	topic    string
	logIndex int
	index    int
	f        *os.File
}

func NewAppendLog(topic string /*TODO: option funcs */) (*AppendLog, error) {
	al := AppendLog{topic: topic}
	fp := filepath.Join(logLocation, topic, fmt.Sprintf("%d.log", al.logIndex))

	f, err := os.OpenFile(fp, os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		return nil, fmt.Errorf("open file: %w", err)
	}
	al.f = f
	return &al, nil
}

func (al *AppendLog) sync() error {
	_, _, sysErr := syscall.Syscall(syscall.SYS_FDATASYNC, al.f.Fd(), 0, 0)
	if sysErr != 0 {
		var err error = sysErr
		return fmt.Errorf("sync: %w", err)
	}
	return nil
}
