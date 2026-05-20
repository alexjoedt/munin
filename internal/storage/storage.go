package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const (
	logLocation  = "./test"
	maxBytes     = 256 * 1024
	syncInterval = 30 * time.Second
)

// AppendLog manages events per topic
type AppendLog struct {
	topic    string
	logIndex int
	index    int

	mu      sync.Mutex
	f       *os.File
	written int

	syncC    chan struct{}
	cancelFn context.CancelFunc
	done     chan struct{}
}

func NewAppendLog(topic string /*TODO: option funcs */) (*AppendLog, error) {
	al := AppendLog{
		topic: topic,
		syncC: make(chan struct{}, 1),
		done:  make(chan struct{}),
	}
	fp := filepath.Join(logLocation, topic, fmt.Sprintf("%d.log", al.logIndex))

	f, err := os.OpenFile(fp, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open file: %w", err)
	}
	al.f = f

	ctx, cancel := context.WithCancel(context.Background())
	al.cancelFn = cancel
	go al.syncWorker(ctx, al.syncC)
	return &al, nil
}

func (al *AppendLog) Write(b []byte) (int, error) {
	le := NewLogEntry(b)

	al.mu.Lock()
	n, err := writeLogEntry(al.f, le)
	if err != nil {
		al.mu.Unlock()
		return 0, fmt.Errorf("write: %w", err)
	}
	al.written += n

	if al.written >= maxBytes {
		select {
		case al.syncC <- struct{}{}:
		default:
			// drop sync if buffer is full
		}
	}
	al.mu.Unlock()

	return n, err
}

func (al *AppendLog) Close() error {
	al.cancelFn()
	<-al.done

	al.mu.Lock()
	defer al.mu.Unlock()
	err := fdatasync(al.f.Fd())
	if err != nil {
		return err
	}
	err = al.f.Close()
	if err != nil {
		return fmt.Errorf("append log: %w", err)
	}
	return nil
}

func (al *AppendLog) sync() error {
	al.mu.Lock()
	defer al.mu.Unlock()
	al.written = 0
	return fdatasync(al.f.Fd())
}

func fdatasync(fd uintptr) error {
	_, _, sysErr := syscall.Syscall(syscall.SYS_FDATASYNC, fd, 0, 0)
	if sysErr != 0 {
		var err error = sysErr
		return fmt.Errorf("fdatasync: %w", err)
	}
	return nil
}

func (al *AppendLog) syncWorker(ctx context.Context, syncC <-chan struct{}) {
	ticker := time.NewTicker(syncInterval)
	defer ticker.Stop()
	defer close(al.done)

	for {
		select {
		case <-ctx.Done():
			return
		case <-syncC:
			ticker.Reset(syncInterval)
			if err := al.sync(); err != nil {
				// TODO: log and handle error
				return
			}
		case <-ticker.C:
			if err := al.sync(); err != nil {
				// TODO: log and handle error
				return
			}
		}
	}
}
