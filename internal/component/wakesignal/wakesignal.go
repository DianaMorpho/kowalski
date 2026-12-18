package wakesignal

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"syscall"
	"time"
)

const (
	network        = "unix"
	dialTimeout    = time.Second
	lockFileSuffix = ".lock"
)

var (
	ErrNotListening     = errors.New("no kow run is listening")
	ErrAlreadyListening = errors.New("another kow run is already listening")
)

type Listener struct {
	listener net.Listener
	lockFile *os.File
	wakes    chan struct{}
}

// Listen holds an exclusive lock on path.lock while it listens, so of several listeners started at once only one takes the path.
func Listen(path string) (*Listener, error) {
	lockFile, err := lockExclusively(path + lockFileSuffix)
	if err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		lockFile.Close()
		return nil, fmt.Errorf("remove stale socket %s: %w", path, err)
	}
	listener, err := net.Listen(network, path)
	if err != nil {
		lockFile.Close()
		return nil, fmt.Errorf("listen on %s: %w", path, err)
	}
	l := &Listener{listener: listener, lockFile: lockFile, wakes: make(chan struct{}, 1)}
	go l.accept()
	return l, nil
}

func lockExclusively(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file %s: %w", path, err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrAlreadyListening
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return file, nil
}

// WaitForRound returns true when a round should start, and false once ctx is done, even if a tick or a wake came at the same time.
func (l *Listener) WaitForRound(ctx context.Context, ticks <-chan time.Time, delay time.Duration) bool {
	select {
	case <-ctx.Done():
	case <-ticks:
	case <-l.wakes:
		l.collectWakes(ctx, delay)
	}
	return ctx.Err() == nil
}

// collectWakes waits for the delay and drops the wakes that came meanwhile, since the round that starts next covers them.
func (l *Listener) collectWakes(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	select {
	case <-l.wakes:
	default:
	}
}

func (l *Listener) Close() error {
	return errors.Join(l.listener.Close(), l.lockFile.Close())
}

func (l *Listener) accept() {
	for {
		conn, err := l.listener.Accept()
		if err != nil {
			return
		}
		conn.Close()
		select {
		case l.wakes <- struct{}{}:
		default:
		}
	}
}

// Listening tells whether a kow run listens on path, by its lock on path.lock, without waking it.
func Listening(path string) (bool, error) {
	file, err := os.Open(path + lockFileSuffix)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("open lock file %s: %w", path+lockFileSuffix, err)
	}
	defer file.Close()
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock %s: %w", path+lockFileSuffix, err)
	}
	return false, syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
}

func Notify(path string) error {
	conn, err := net.DialTimeout(network, path, dialTimeout)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		return ErrNotListening
	}
	if err != nil {
		return fmt.Errorf("dial %s: %w", path, err)
	}
	return conn.Close()
}

// Notifier wakes the kow run that listens on Path, and does nothing when none listens.
type Notifier struct {
	Path string
}

func (n Notifier) Wake() {
	_ = Notify(n.Path)
}
