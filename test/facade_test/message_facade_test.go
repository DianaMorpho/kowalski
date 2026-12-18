package facade

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeMessageSyncService struct {
	excluded []string
	report   *model.SyncReport
	err      error
}

func (s *fakeMessageSyncService) Sync(ctx context.Context, excludedBotAppIDs []string) (*model.SyncReport, error) {
	s.excluded = excludedBotAppIDs
	return s.report, s.err
}

func (s *fakeMessageSyncService) SyncSession(ctx context.Context, sessionID string) error {
	return s.err
}

// TestMessageFacadeSync covers:
// - when the bot ids have spaces, blanks and repeats, passes trimmed unique non-blank ids to the service
// - when the service returns a report, returns its counts, errors and unreachable bots as a view
// - when the report is empty, returns empty lists instead of null
// - when the service fails, returns the error
func TestMessageFacadeSync(t *testing.T) {
	ctx := context.Background()

	t.Run("when the bot ids have spaces, blanks and repeats, passes trimmed unique non-blank ids to the service", func(t *testing.T) {
		service := &fakeMessageSyncService{report: model.NewSyncReport(nil)}
		f := &facade.MessageFacade{MessageSyncService: service}

		_, err := f.Sync(ctx, []string{" cli_b", "", "cli_a ", "cli_b"})

		require.NoError(t, err)
		assert.Equal(t, []string{"cli_b", "cli_a"}, service.excluded)
	})
	t.Run("when the service returns a report, returns its counts, errors and unreachable bots as a view", func(t *testing.T) {
		report := model.NewSyncReport([]string{"cli_x"})
		report.AddSession(&model.SessionSync{SessionID: "s1", NewHuman: 2, NewSession: 1, NewSystem: 1})
		report.AddError("s2", errors.New("open transcript: gone"))
		f := &facade.MessageFacade{MessageSyncService: &fakeMessageSyncService{report: report}}

		view, err := f.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, &facade.SyncReportView{
			Sessions:             []*facade.SessionSyncView{{SessionID: "s1", NewHuman: 2, NewSession: 1, NewSystem: 1, Total: 4}},
			Errors:               []*facade.SessionSyncErrorView{{SessionID: "s2", Error: "open transcript: gone"}},
			UnreachableBotAppIDs: []string{"cli_x"},
			ClaimedTasks:         []int64{},
		}, view)
	})
	t.Run("when the report is empty, returns empty lists instead of null", func(t *testing.T) {
		f := &facade.MessageFacade{MessageSyncService: &fakeMessageSyncService{report: model.NewSyncReport(nil)}}

		view, err := f.Sync(ctx, nil)

		require.NoError(t, err)
		assert.NotNil(t, view.Sessions)
		assert.NotNil(t, view.Errors)
		assert.NotNil(t, view.UnreachableBotAppIDs)
	})
	t.Run("when the service fails, returns the error", func(t *testing.T) {
		boom := errors.New("boom")
		f := &facade.MessageFacade{MessageSyncService: &fakeMessageSyncService{err: boom}}

		_, err := f.Sync(ctx, nil)

		assert.ErrorIs(t, err, boom)
	})
}
