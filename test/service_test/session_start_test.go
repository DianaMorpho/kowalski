package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

// TestDirectionServiceImplStartSession covers:
// - when the direction has notes, starts the session with a prompt that names the direction, its description and its notes file, then the task
// - when botmux created the session, records it as the user's with its headless id, so Kowalski reads it
// - when botmux created the session, assigns it to the direction and tells the dashboard the direction changed
// - when the direction has no notes yet, says so in the prompt
// - when the direction does not exist, returns ErrNotFound and starts nothing
// - when botmux fails to start the session, returns its error and assigns nothing
// - when recording the started session fails, returns the session and the error and assigns nothing
// - when assigning the started session fails, returns the session and the error
func TestDirectionServiceImplStartSession(t *testing.T) {
	ctx := context.Background()
	start := &model.SessionStart{BotAppID: "app-1", WorkingDir: "/work", Title: "延迟排查", Task: "查清楚延迟"}
	newFixture := func(t *testing.T) (*service_impl.DirectionServiceImpl, *fakeDirectionRepo, *fakeSessionController, *fakeEventPublisher) {
		service, repo := newTestService(t)
		_, err := service.Add(ctx, "proj", "美区延迟")
		require.NoError(t, err)
		controller := &fakeSessionController{}
		events := &fakeEventPublisher{}
		service.SessionController, service.Events, service.StartedSessionRepo = controller, events, &fakeStartedSessionRepo{}
		return service, repo, controller, events
	}

	t.Run("when the direction has notes, starts the session with a prompt that names the direction, its description and its notes file, then the task", func(t *testing.T) {
		service, repo, controller, _ := newFixture(t)
		repo.stored[0].NotesFile = "proj"

		_, err := service.StartSession(ctx, "proj", start)

		require.NoError(t, err)
		assert.Equal(t, []*model.SessionStart{start}, controller.starts)
		require.Len(t, controller.prompts, 1)
		assert.Contains(t, controller.prompts[0], "「proj」")
		assert.Contains(t, controller.prompts[0], "方向描述：美区延迟")
		assert.Contains(t, controller.prompts[0], "方向笔记：/vault/directions/proj.md")
		assert.Contains(t, controller.prompts[0], "任务：\n查清楚延迟")
	})
	t.Run("when botmux created the session, records it as the user's with its headless id, so Kowalski reads it", func(t *testing.T) {
		service, _, _, _ := newFixture(t)

		_, err := service.StartSession(ctx, "proj", start)

		require.NoError(t, err)
		started := service.StartedSessionRepo.(*fakeStartedSessionRepo).saved
		require.Len(t, started, 1)
		assert.Equal(t, "new-session", started[0].SessionID)
		assert.Equal(t, "hl_new", started[0].HeadlessID)
	})
	t.Run("when botmux created the session, assigns it to the direction and tells the dashboard the direction changed", func(t *testing.T) {
		service, repo, _, events := newFixture(t)

		started, err := service.StartSession(ctx, "proj", start)

		require.NoError(t, err)
		assert.Equal(t, "new-session", started.SessionID)
		assert.Equal(t, []string{"new-session"}, repo.stored[0].SessionIDs)
		assert.Equal(t, []model.EventType{model.EventDirectionUpdated}, events.types())
		assert.Equal(t, "proj", events.events[0].Direction)
	})
	t.Run("when the direction has no notes yet, says so in the prompt", func(t *testing.T) {
		service, _, controller, _ := newFixture(t)

		_, err := service.StartSession(ctx, "proj", start)

		require.NoError(t, err)
		assert.Contains(t, controller.prompts[0], "这个方向还没有笔记")
		assert.NotContains(t, controller.prompts[0], "方向笔记：")
	})
	t.Run("when the direction does not exist, returns ErrNotFound and starts nothing", func(t *testing.T) {
		service, _, controller, _ := newFixture(t)

		_, err := service.StartSession(ctx, "ghost", start)

		assert.ErrorIs(t, err, model.ErrNotFound)
		assert.Empty(t, controller.starts)
	})
	t.Run("when botmux fails to start the session, returns its error and assigns nothing", func(t *testing.T) {
		service, repo, controller, events := newFixture(t)
		controller.startErr = model.ErrBotmuxCallFailed

		_, err := service.StartSession(ctx, "proj", start)

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.Empty(t, repo.stored[0].SessionIDs)
		assert.Empty(t, events.events)
	})
	t.Run("when recording the started session fails, returns the session and the error and assigns nothing", func(t *testing.T) {
		service, repo, _, _ := newFixture(t)
		service.StartedSessionRepo = &fakeStartedSessionRepo{saveErr: errors.New("disk full")}

		started, err := service.StartSession(ctx, "proj", start)

		assert.ErrorContains(t, err, "disk full")
		assert.ErrorContains(t, err, "new-session")
		require.NotNil(t, started)
		assert.Empty(t, repo.stored[0].SessionIDs)
	})
	t.Run("when assigning the started session fails, returns the session and the error", func(t *testing.T) {
		service, repo, _, _ := newFixture(t)
		repo.updateErr = errors.New("disk full")

		started, err := service.StartSession(ctx, "proj", start)

		assert.ErrorContains(t, err, "disk full")
		assert.ErrorContains(t, err, "new-session")
		require.NotNil(t, started)
		assert.Equal(t, "new-session", started.SessionID)
	})
}

// TestSessionServiceImplBots covers:
// - when botmux lists sessions, returns their bots with the recent working directories
// - when botmux can not list the sessions, returns the error
func TestSessionServiceImplBots(t *testing.T) {
	ctx := context.Background()

	t.Run("when botmux lists sessions, returns their bots with the recent working directories", func(t *testing.T) {
		lister := &fakeSessionLister{sessions: []*model.Session{
			{ID: "s1", BotAppID: "app-1", BotName: "Claude", CLI: "claude-code", WorkingDirectory: "/work", LastActivityAt: time.Unix(100, 0)},
		}}
		service := &service_impl.SessionServiceImpl{SessionLister: lister}

		bots, err := service.Bots(ctx)

		require.NoError(t, err)
		assert.Equal(t, []*model.Bot{{AppID: "app-1", Name: "Claude", CLI: "claude-code", WorkingDirs: []string{"/work"}}}, bots)
	})
	t.Run("when botmux can not list the sessions, returns the error", func(t *testing.T) {
		service := &service_impl.SessionServiceImpl{SessionLister: &fakeSessionLister{err: errors.New("botmux down")}}

		_, err := service.Bots(ctx)

		assert.EqualError(t, err, "botmux down")
	})
}
