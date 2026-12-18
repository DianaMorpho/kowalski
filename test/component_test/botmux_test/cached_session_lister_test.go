package botmux

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type countingLister struct {
	calls int
	err   error
}

func (l *countingLister) List(ctx context.Context) ([]*model.Session, []string, error) {
	l.calls++
	return []*model.Session{{ID: "s1"}}, []string{"cli_down"}, l.err
}

// TestCachedSessionLister covers:
// - when asked again within the TTL, returns the first answer without listing again
// - when asked after the TTL, lists again
// - when listing failed, returns the error until the TTL passes
func TestCachedSessionLister(t *testing.T) {
	ctx := context.Background()

	t.Run("when asked again within the TTL, returns the first answer without listing again", func(t *testing.T) {
		lister := &countingLister{}
		now := time.Unix(1000, 0)
		cached := botmux.NewCachedSessionLister(lister, 10*time.Second)
		cached.Now = func() time.Time { return now }

		_, _, err := cached.List(ctx)
		require.NoError(t, err)
		now = now.Add(9 * time.Second)
		sessions, unreachable, err := cached.List(ctx)

		require.NoError(t, err)
		assert.Equal(t, 1, lister.calls)
		assert.Equal(t, "s1", sessions[0].ID)
		assert.Equal(t, []string{"cli_down"}, unreachable)
	})
	t.Run("when asked after the TTL, lists again", func(t *testing.T) {
		lister := &countingLister{}
		now := time.Unix(1000, 0)
		cached := botmux.NewCachedSessionLister(lister, 10*time.Second)
		cached.Now = func() time.Time { return now }

		_, _, _ = cached.List(ctx)
		now = now.Add(10 * time.Second)
		_, _, _ = cached.List(ctx)

		assert.Equal(t, 2, lister.calls)
	})
	t.Run("when listing failed, returns the error until the TTL passes", func(t *testing.T) {
		errObserve := errors.New("botmux down")
		lister := &countingLister{err: errObserve}
		cached := botmux.NewCachedSessionLister(lister, time.Minute)

		_, _, first := cached.List(ctx)
		_, _, second := cached.List(ctx)

		assert.ErrorIs(t, first, errObserve)
		assert.ErrorIs(t, second, errObserve)
		assert.Equal(t, 1, lister.calls)
	})
}
