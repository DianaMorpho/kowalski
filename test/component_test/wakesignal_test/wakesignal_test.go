package wakesignal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/wakesignal"
)

func newSocketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ws")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "kow.sock")
}

func listen(t *testing.T, path string) *wakesignal.Listener {
	t.Helper()
	listener, err := wakesignal.Listen(path)
	require.NoError(t, err)
	t.Cleanup(func() { listener.Close() })
	return listener
}

func waitForWake(listener *wakesignal.Listener) bool {
	return listener.WaitForRound(context.Background(), nil, 0)
}

// TestListen covers:
// - when another listener is on the path, returns ErrAlreadyListening
// - when several listeners start on the same path at once, only one of them listens
// - when the listener on the path closes, a new listener can take the path
// - when a socket file is left by a listener that stopped, replaces it
func TestListen(t *testing.T) {
	t.Run("when another listener is on the path, returns ErrAlreadyListening", func(t *testing.T) {
		path := newSocketPath(t)
		listen(t, path)

		_, err := wakesignal.Listen(path)

		assert.ErrorIs(t, err, wakesignal.ErrAlreadyListening)
	})
	t.Run("when several listeners start on the same path at once, only one of them listens", func(t *testing.T) {
		path := newSocketPath(t)
		var listening, refused atomic.Int32
		var starts sync.WaitGroup
		for range 20 {
			starts.Go(func() {
				listener, err := wakesignal.Listen(path)
				if errors.Is(err, wakesignal.ErrAlreadyListening) {
					refused.Add(1)
					return
				}
				if !assert.NoError(t, err) {
					return
				}
				listening.Add(1)
				t.Cleanup(func() { listener.Close() })
			})
		}
		starts.Wait()

		assert.Equal(t, int32(1), listening.Load())
		assert.Equal(t, int32(19), refused.Load())
	})
	t.Run("when the listener on the path closes, a new listener can take the path", func(t *testing.T) {
		path := newSocketPath(t)
		first, err := wakesignal.Listen(path)
		require.NoError(t, err)
		require.NoError(t, first.Close())

		second := listen(t, path)

		require.NoError(t, wakesignal.Notify(path))
		assert.True(t, waitForWake(second))
	})
	t.Run("when a socket file is left by a listener that stopped, replaces it", func(t *testing.T) {
		path := newSocketPath(t)
		require.NoError(t, os.WriteFile(path, nil, 0o600))

		listener := listen(t, path)

		require.NoError(t, wakesignal.Notify(path))
		assert.True(t, waitForWake(listener))
	})
}

// TestNotify covers:
// - when a listener is on the path, wakes it
// - when nothing listens on the path, returns ErrNotListening
func TestNotify(t *testing.T) {
	t.Run("when a listener is on the path, wakes it", func(t *testing.T) {
		path := newSocketPath(t)
		listener := listen(t, path)

		require.NoError(t, wakesignal.Notify(path))

		assert.True(t, waitForWake(listener))
	})
	t.Run("when nothing listens on the path, returns ErrNotListening", func(t *testing.T) {
		err := wakesignal.Notify(newSocketPath(t))

		assert.ErrorIs(t, err, wakesignal.ErrNotListening)
	})
}

// TestListening covers:
// - when a listener is on the path, returns true without waking it
// - when the listener closed, returns false
// - when no kow run ever listened on the path, returns false and creates no lock file
func TestListening(t *testing.T) {
	t.Run("when a listener is on the path, returns true without waking it", func(t *testing.T) {
		path := newSocketPath(t)
		listener := listen(t, path)

		listening, err := wakesignal.Listening(path)

		require.NoError(t, err)
		assert.True(t, listening)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		assert.False(t, listener.WaitForRound(ctx, nil, 0))
	})
	t.Run("when the listener closed, returns false", func(t *testing.T) {
		path := newSocketPath(t)
		listener, err := wakesignal.Listen(path)
		require.NoError(t, err)
		require.NoError(t, listener.Close())

		listening, err := wakesignal.Listening(path)

		require.NoError(t, err)
		assert.False(t, listening)
	})
	t.Run("when no kow run ever listened on the path, returns false and creates no lock file", func(t *testing.T) {
		path := newSocketPath(t)

		listening, err := wakesignal.Listening(path)

		require.NoError(t, err)
		assert.False(t, listening)
		assert.NoFileExists(t, path+".lock")
	})
}

// TestListenerWaitForRound covers:
// - when the ticker ticks, returns true
// - when woken, returns true after the delay
// - when woken several times before the delay ends, starts one round for all of them
// - when the context is done, returns false
// - when the context is done while a tick is ready, returns false
// - when the context is done while a wake is pending, returns false
// - when the context is done during the delay after a wake, returns false
func TestListenerWaitForRound(t *testing.T) {
	t.Run("when the ticker ticks, returns true", func(t *testing.T) {
		listener := listen(t, newSocketPath(t))
		ticks := make(chan time.Time, 1)
		ticks <- time.Now()

		assert.True(t, listener.WaitForRound(context.Background(), ticks, time.Hour))
	})
	t.Run("when woken, returns true after the delay", func(t *testing.T) {
		path := newSocketPath(t)
		listener := listen(t, path)
		require.NoError(t, wakesignal.Notify(path))
		start := time.Now()

		ok := listener.WaitForRound(context.Background(), nil, 50*time.Millisecond)

		assert.True(t, ok)
		assert.GreaterOrEqual(t, time.Since(start), 50*time.Millisecond)
	})
	t.Run("when woken several times before the delay ends, starts one round for all of them", func(t *testing.T) {
		path := newSocketPath(t)
		listener := listen(t, path)
		require.NoError(t, wakesignal.Notify(path))
		go func() {
			time.Sleep(20 * time.Millisecond)
			wakesignal.Notify(path)
		}()

		require.True(t, listener.WaitForRound(context.Background(), nil, 100*time.Millisecond))
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()

		assert.False(t, listener.WaitForRound(ctx, nil, 0))
	})
	t.Run("when the context is done, returns false", func(t *testing.T) {
		listener := listen(t, newSocketPath(t))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		assert.False(t, listener.WaitForRound(ctx, nil, 0))
	})
	t.Run("when the context is done while a tick is ready, returns false", func(t *testing.T) {
		listener := listen(t, newSocketPath(t))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		for range 100 {
			ticks := make(chan time.Time, 1)
			ticks <- time.Now()
			require.False(t, listener.WaitForRound(ctx, ticks, 0))
		}
	})
	t.Run("when the context is done while a wake is pending, returns false", func(t *testing.T) {
		path := newSocketPath(t)
		listener := listen(t, path)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		for range 20 {
			require.NoError(t, wakesignal.Notify(path))
			time.Sleep(5 * time.Millisecond)
			require.False(t, listener.WaitForRound(ctx, nil, 0))
		}
	})
	t.Run("when the context is done during the delay after a wake, returns false", func(t *testing.T) {
		path := newSocketPath(t)
		listener := listen(t, path)
		require.NoError(t, wakesignal.Notify(path))
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()

		assert.False(t, listener.WaitForRound(ctx, nil, time.Hour))
	})
}
