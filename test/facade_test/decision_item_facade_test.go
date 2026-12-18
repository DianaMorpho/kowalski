package facade

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeDecisionItemService struct {
	report     *model.DecisionItemReport
	sent       int
	err        error
	calls      int
	statusArgs []string
	replyArgs  []string
}

func (s *fakeDecisionItemService) Update(ctx context.Context) (*model.DecisionItemReport, error) {
	return s.report, s.err
}

func (s *fakeDecisionItemService) SendUrgentMessages(ctx context.Context) (int, error) {
	s.calls++
	return s.sent, s.err
}

func (s *fakeDecisionItemService) SetStatus(ctx context.Context, sessionID, messageID, status string) (*model.DecisionItem, error) {
	s.statusArgs = []string{sessionID, messageID, status}
	if s.err != nil {
		return nil, s.err
	}
	item := &model.DecisionItem{SessionID: sessionID, MessageID: messageID, Status: model.DecisionItemPending, UpdatedAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	if err := item.SetStatusByUser(status); err != nil {
		return nil, err
	}
	item.UpdatedAt = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	return item, nil
}

func (s *fakeDecisionItemService) LinkMessages(ctx context.Context) (int, error) {
	return 0, s.err
}

func (s *fakeDecisionItemService) CloseSessionItems(ctx context.Context, sessionID string) (int, error) {
	return 0, errors.New("not used by the decision item facade")
}

func (s *fakeDecisionItemService) HandleSessionItems(ctx context.Context, sessionID string) (int, error) {
	return 0, errors.New("not used by the decision item facade")
}

func (s *fakeDecisionItemService) Escalate(ctx context.Context, item *model.DecisionItem) (*model.DecisionItem, error) {
	return nil, errors.New("not used by the decision item facade")
}

func (s *fakeDecisionItemService) SettleByKowalski(ctx context.Context, sessionID, messageID string) error {
	return errors.New("not used by the decision item facade")
}

func (s *fakeDecisionItemService) RecordUrgentSent(ctx context.Context, sessionID, messageID string) error {
	return errors.New("not used by the decision item facade")
}

func (s *fakeDecisionItemService) Reply(ctx context.Context, sessionID, messageID, text string) (*model.DecisionItem, *model.ReplyReceipt, error) {
	s.replyArgs = []string{sessionID, messageID, text}
	if s.err != nil {
		return nil, nil, s.err
	}
	item := &model.DecisionItem{SessionID: sessionID, MessageID: messageID, Status: model.DecisionItemHandled, UpdatedAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	return item, &model.ReplyReceipt{SessionID: "hl_1", TriggerID: "trg_1"}, nil
}

// TestDecisionItemFacadeUpdate covers:
// - when the service returns a report, returns the created count, the counts by status and the unreachable bots with camelCase keys
// - when the service fails, returns its error
func TestDecisionItemFacadeUpdate(t *testing.T) {
	ctx := context.Background()

	t.Run("when the service returns a report, returns the created count, the counts by status and the unreachable bots with camelCase keys", func(t *testing.T) {
		report := &model.DecisionItemReport{Created: 2, StatusCounts: map[string]int{"pending": 1, "handled": 1}}
		f := &facade.DecisionItemFacade{DecisionItemService: &fakeDecisionItemService{report: report}}

		view, err := f.Update(ctx)

		require.NoError(t, err)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"created":2,"statuses":{"pending":1,"handled":1},"unreachableBotAppIds":[]}`, string(data))
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		errService := errors.New("boom")
		f := &facade.DecisionItemFacade{DecisionItemService: &fakeDecisionItemService{err: errService}}

		_, err := f.Update(ctx)

		assert.ErrorIs(t, err, errService)
	})
}

// TestDecisionItemFacadeSendUrgentMessages covers:
// - when the service sends messages, returns the sent count with a camelCase key
// - when some items went out and a channel failed, returns the sent count and the error
// - when nothing went out and a channel failed, returns only the error
func TestDecisionItemFacadeSendUrgentMessages(t *testing.T) {
	ctx := context.Background()

	t.Run("when the service sends messages, returns the sent count with a camelCase key", func(t *testing.T) {
		f := &facade.DecisionItemFacade{DecisionItemService: &fakeDecisionItemService{sent: 2}}

		view, err := f.SendUrgentMessages(ctx)

		require.NoError(t, err)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"sent":2}`, string(data))
	})
	t.Run("when some items went out and a channel failed, returns the sent count and the error", func(t *testing.T) {
		errSend := errors.New("botmux down")
		f := &facade.DecisionItemFacade{DecisionItemService: &fakeDecisionItemService{sent: 1, err: errSend}}

		view, err := f.SendUrgentMessages(ctx)

		assert.ErrorIs(t, err, errSend)
		assert.Equal(t, 1, view.Sent)
	})
	t.Run("when nothing went out and a channel failed, returns only the error", func(t *testing.T) {
		errSend := errors.New("botmux down")
		f := &facade.DecisionItemFacade{DecisionItemService: &fakeDecisionItemService{err: errSend}}

		view, err := f.SendUrgentMessages(ctx)

		assert.ErrorIs(t, err, errSend)
		assert.Nil(t, view)
	})
}
