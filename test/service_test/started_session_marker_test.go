package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

// TestStartedSessionMarkerList covers:
// - when the user started some headless sessions from the dashboard, lists every session with those marked and the unreachable bots
// - when botmux can not list the sessions, returns its error
// - when reading the started sessions fails, returns the error
func TestStartedSessionMarkerList(t *testing.T) {
	ctx := context.Background()
	newMarker := func() (*service_impl.StartedSessionMarker, *fakeStartedSessionRepo) {
		repo := &fakeStartedSessionRepo{saved: []*model.StartedSession{{SessionID: "mine", HeadlessID: "hl_2"}}}
		lister := &fakeSessionLister{
			sessions:    []*model.Session{{ID: "agent", HeadlessID: "hl_1"}, {ID: "mine", HeadlessID: "hl_2"}},
			unreachable: []string{"cli_x"},
		}
		return &service_impl.StartedSessionMarker{Lister: lister, StartedSessionRepo: repo}, repo
	}

	t.Run("when the user started some headless sessions from the dashboard, lists every session with those marked and the unreachable bots", func(t *testing.T) {
		marker, _ := newMarker()

		sessions, unreachable, err := marker.List(ctx)

		require.NoError(t, err)
		require.Len(t, sessions, 2)
		assert.True(t, sessions[0].IsAgentSubSession())
		assert.False(t, sessions[1].IsAgentSubSession())
		assert.Equal(t, []string{"cli_x"}, unreachable)
	})
	t.Run("when botmux can not list the sessions, returns its error", func(t *testing.T) {
		marker, _ := newMarker()
		marker.Lister.(*fakeSessionLister).err = errors.New("botmux down")

		_, _, err := marker.List(ctx)

		assert.ErrorContains(t, err, "botmux down")
	})
	t.Run("when reading the started sessions fails, returns the error", func(t *testing.T) {
		marker, repo := newMarker()
		repo.listErr = errors.New("disk full")

		_, _, err := marker.List(ctx)

		assert.ErrorContains(t, err, "disk full")
	})
}
