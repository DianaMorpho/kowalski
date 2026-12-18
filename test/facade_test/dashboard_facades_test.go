package facade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/eventbus"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

type fakeDecisionQueueService struct {
	queue *model.DecisionQueue
	query *model.QueueQuery
	err   error
}

func (s *fakeDecisionQueueService) List(ctx context.Context, query *model.QueueQuery) (*model.DecisionQueue, error) {
	s.query = query
	return s.queue, s.err
}

func newFacadeQueue() *model.DecisionQueue {
	at := time.Now().Add(-time.Hour)
	entry := &model.QueueEntry{
		Item: &model.DecisionItem{
			SessionID: "s1", MessageID: "m1", Needs: model.NeedsDecide, Status: model.DecisionItemPending, Urgent: true, MessageAt: at,
			SessionLink: "https://example.com/thread/s1",
			Summary: &model.DecisionSummary{DecisionSummaryContent: model.DecisionSummaryContent{
				Title: "Merge?", Ask: "merge now?", Options: []model.DecisionOption{{Key: "A", Text: "yes"}}, Recommendation: "A",
			}},
		},
		MessageText:  "full message",
		SessionTitle: "session one",
		Session:      &model.Session{ID: "s1", CLI: "claude-code", WorkingDirectory: "/repo", Task: model.Task{Kind: "needs_you"}},
		Direction:    &model.Direction{Name: "proj"},
		ObsidianURL:  "obsidian://open?vault=notes&file=directions%2Fproj",
	}
	return &model.DecisionQueue{
		Entries:         []*model.QueueEntry{entry},
		GroupCounts:     map[string]int{"urgent": 1},
		DirectionCounts: map[string]int{"proj": 1, "": 2},
	}
}

// TestDecisionItemFacadeQueue covers:
// - when the input has filters, passes the query they make to the service
// - when the service returns a queue, returns its items with camelCase keys, every group's count and the unassigned count
// - when botmux could not list the sessions, returns the items with the unknown session state and the reason
// - when the user started the headless session from the dashboard, says the dashboard can reply to it
// - when the session is a chat session or botmux did not list it, says the user must reply in its chat and why
// - when the message link command found the item's message link, returns it as messageLink next to the session's link, and leaves it out otherwise
// - when the filter is unknown, returns ErrUnknownFilter without asking the service
func TestDecisionItemFacadeQueue(t *testing.T) {
	ctx := context.Background()

	t.Run("when the input has filters, passes the query they make to the service", func(t *testing.T) {
		service := &fakeDecisionQueueService{queue: newFacadeQueue()}
		f := &facade.DecisionItemFacade{DecisionQueueService: service}

		_, err := f.Queue(ctx, &facade.QueueInput{Status: "done", Group: "review", Direction: "proj", Text: "mr"})

		require.NoError(t, err)
		assert.Equal(t, &model.QueueQuery{Statuses: []string{"handled", "closed"}, Group: "review", Direction: "proj", Text: "mr"}, service.query)
	})
	t.Run("when the service returns a queue, returns its items with camelCase keys, every group's count and the unassigned count", func(t *testing.T) {
		f := &facade.DecisionItemFacade{DecisionQueueService: &fakeDecisionQueueService{queue: newFacadeQueue()}}

		view, err := f.Queue(ctx, &facade.QueueInput{})

		require.NoError(t, err)
		assert.Equal(t, map[string]int{"urgent": 1, "decide": 0, "review": 0, "operate": 0, "track": 0}, view.GroupCounts)
		assert.Equal(t, map[string]int{"proj": 1}, view.DirectionCounts)
		assert.Equal(t, 2, view.UnassignedCount)
		item := view.Items[0]
		assert.InDelta(t, 3600, item.WaitingSeconds, 5)
		data, err := json.Marshal(item)
		require.NoError(t, err)
		var fields map[string]any
		require.NoError(t, json.Unmarshal(data, &fields))
		assert.Equal(t, "urgent", fields["group"])
		assert.Equal(t, "Merge?", fields["headline"])
		assert.Equal(t, "full message", fields["message"])
		assert.Equal(t, "proj", fields["direction"])
		assert.Equal(t, "obsidian://open?vault=notes&file=directions%2Fproj", fields["obsidianUrl"])
		assert.Equal(t, map[string]any{
			"title": "session one", "state": "needs_you", "cli": "claude-code", "workingDirectory": "/repo", "link": "https://example.com/thread/s1",
		}, fields["session"])
		assert.Equal(t, "merge now?", fields["summary"].(map[string]any)["ask"])
	})
	t.Run("when botmux could not list the sessions, returns the items with the unknown session state and the reason", func(t *testing.T) {
		queue := newFacadeQueue()
		queue.Entries[0].Session = nil
		queue.SessionsErr = errors.New("botmux down")
		f := &facade.DecisionItemFacade{DecisionQueueService: &fakeDecisionQueueService{queue: queue}}

		view, err := f.Queue(ctx, &facade.QueueInput{})

		require.NoError(t, err)
		assert.Equal(t, "unknown", view.Items[0].Session.State)
		assert.Equal(t, "botmux down", view.SessionsError)
	})
	t.Run("when the user started the headless session from the dashboard, says the dashboard can reply to it", func(t *testing.T) {
		queue := newFacadeQueue()
		queue.Entries[0].Session.HeadlessID = "hl_1"
		queue.Entries[0].Session.StartedInKowalski = true
		f := &facade.DecisionItemFacade{DecisionQueueService: &fakeDecisionQueueService{queue: queue}}

		view, err := f.Queue(ctx, &facade.QueueInput{})

		require.NoError(t, err)
		assert.Equal(t, "headless", view.Items[0].ReplyMode)
		assert.NotEmpty(t, view.Items[0].ReplyHint)
	})
	t.Run("when the session is a chat session or botmux did not list it, says the user must reply in its chat and why", func(t *testing.T) {
		queue := newFacadeQueue()
		queue.Entries[0].Session.ChatType = "p2p"
		unlisted := *queue.Entries[0]
		unlisted.Session = nil
		queue.Entries = append(queue.Entries, &unlisted)
		f := &facade.DecisionItemFacade{DecisionQueueService: &fakeDecisionQueueService{queue: queue}}

		view, err := f.Queue(ctx, &facade.QueueInput{})

		require.NoError(t, err)
		for _, item := range view.Items {
			assert.Equal(t, "open_only", item.ReplyMode)
			assert.NotEmpty(t, item.ReplyHint)
		}
		assert.NotEqual(t, view.Items[0].ReplyHint, view.Items[1].ReplyHint)
	})
	t.Run("when the message link command found the item's message link, returns it as messageLink next to the session's link, and leaves it out otherwise", func(t *testing.T) {
		queue := newFacadeQueue()
		unlinked := *queue.Entries[0]
		unlinkedItem := *unlinked.Item
		unlinked.Item = &unlinkedItem
		queue.Entries[0].Item.MessageLink = "https://chat.example.com/message/m1"
		queue.Entries = append(queue.Entries, &unlinked)
		f := &facade.DecisionItemFacade{DecisionQueueService: &fakeDecisionQueueService{queue: queue}}

		view, err := f.Queue(ctx, &facade.QueueInput{})

		require.NoError(t, err)
		data, err := json.Marshal(view.Items)
		require.NoError(t, err)
		var fields []map[string]any
		require.NoError(t, json.Unmarshal(data, &fields))
		assert.Equal(t, "https://chat.example.com/message/m1", fields[0]["messageLink"])
		assert.Equal(t, "https://example.com/thread/s1", fields[0]["session"].(map[string]any)["link"])
		assert.NotContains(t, fields[1], "messageLink")
	})
	t.Run("when the filter is unknown, returns ErrUnknownFilter without asking the service", func(t *testing.T) {
		service := &fakeDecisionQueueService{}
		f := &facade.DecisionItemFacade{DecisionQueueService: service}

		_, err := f.Queue(ctx, &facade.QueueInput{Status: "open"})

		assert.ErrorIs(t, err, model.ErrUnknownFilter)
		assert.Nil(t, service.query)
	})
}

// TestDecisionItemFacadeSetStatus covers:
// - when the ids and status have spaces, sets the trimmed status of the trimmed item and returns it with camelCase keys
// - when the service fails, returns its error
func TestDecisionItemFacadeSetStatus(t *testing.T) {
	ctx := context.Background()

	t.Run("when the ids and status have spaces, sets the trimmed status of the trimmed item and returns it with camelCase keys", func(t *testing.T) {
		service := &fakeDecisionItemService{}
		f := &facade.DecisionItemFacade{DecisionItemService: service}

		view, err := f.SetStatus(ctx, " s1 ", " m1 ", " handled ")

		require.NoError(t, err)
		assert.Equal(t, []string{"s1", "m1", "handled"}, service.statusArgs)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"sessionId":"s1","messageId":"m1","status":"handled","updatedAt":"2026-12-10T09:00:00Z"}`, string(data))
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		f := &facade.DecisionItemFacade{DecisionItemService: &fakeDecisionItemService{err: model.ErrNotFound}}

		_, err := f.SetStatus(ctx, "s1", "m1", "handled")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDecisionItemFacadeReply covers:
// - when the ids have spaces, replies to the trimmed item with the text as it is and returns the item's new status and botmux's turn with camelCase keys
// - when the service fails, returns its error
func TestDecisionItemFacadeReply(t *testing.T) {
	ctx := context.Background()

	t.Run("when the ids have spaces, replies to the trimmed item with the text as it is and returns the item's new status and botmux's turn with camelCase keys", func(t *testing.T) {
		service := &fakeDecisionItemService{}
		f := &facade.DecisionItemFacade{DecisionItemService: service}

		view, err := f.Reply(ctx, " s1 ", " m1 ", " 用 B ")

		require.NoError(t, err)
		assert.Equal(t, []string{"s1", "m1", " 用 B "}, service.replyArgs)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"sessionId":"s1","messageId":"m1","status":"handled","updatedAt":"2026-12-10T09:00:00Z","triggerId":"trg_1"}`, string(data))
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		f := &facade.DecisionItemFacade{DecisionItemService: &fakeDecisionItemService{err: model.ErrReplyUnsupported}}

		_, err := f.Reply(ctx, "s1", "m1", "用 B")

		assert.ErrorIs(t, err, model.ErrReplyUnsupported)
	})
}

type fakeSessionService struct {
	board    *model.SessionBoard
	messages *model.SessionMessages
	window   *model.MessageWindow
	bots     []*model.Bot
	err      error
}

func (s *fakeSessionService) Bots(ctx context.Context) ([]*model.Bot, error) {
	return s.bots, s.err
}

func (s *fakeSessionService) Board(ctx context.Context) (*model.SessionBoard, error) {
	return s.board, s.err
}

func (s *fakeSessionService) Messages(ctx context.Context, window *model.MessageWindow) (*model.SessionMessages, error) {
	s.window = window
	return s.messages, s.err
}

// TestSessionFacadeBoard covers:
// - when the service returns a board, returns each session with its state, botmux details, direction and counts
// - when botmux could not list the sessions, returns the reason
// - when another agent started a headless session, marks it as an agent sub-session and leaves the one the user started unmarked
func TestSessionFacadeBoard(t *testing.T) {
	ctx := context.Background()

	t.Run("when the service returns a board, returns each session with its state, botmux details, direction and counts", func(t *testing.T) {
		board := &model.SessionBoard{Entries: []*model.SessionBoardEntry{{
			ID: "s1", Title: "one", PendingItems: 2, UrgentItems: 1, Direction: &model.Direction{Name: "proj"},
			Session: &model.Session{CLI: "codex", BotName: "Codex", WorkingDirectory: "/w", Link: "https://example.com/t", LastActivityAt: time.Unix(100, 0).UTC(), Task: model.Task{Kind: "working"}},
		}}}
		f := &facade.SessionFacade{SessionService: &fakeSessionService{board: board}}

		view, err := f.Board(ctx)

		require.NoError(t, err)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"sessions":[{"id":"s1","title":"one","state":"working","taskKind":"working","cli":"codex","botName":"Codex","workingDirectory":"/w","link":"https://example.com/t","lastActivityAt":"1970-01-01T00:01:40Z","direction":"proj","pendingItems":2,"urgentItems":1}],"unreachableBotAppIds":[]}`, string(data))
	})
	t.Run("when botmux could not list the sessions, returns the reason", func(t *testing.T) {
		board := &model.SessionBoard{Entries: []*model.SessionBoardEntry{{ID: "s1"}}, SessionsErr: errors.New("botmux down")}
		f := &facade.SessionFacade{SessionService: &fakeSessionService{board: board}}

		view, err := f.Board(ctx)

		require.NoError(t, err)
		assert.Equal(t, "unknown", view.Sessions[0].State)
		assert.Equal(t, "botmux down", view.SessionsError)
	})
	t.Run("when another agent started a headless session, marks it as an agent sub-session and leaves the one the user started unmarked", func(t *testing.T) {
		board := &model.SessionBoard{Entries: []*model.SessionBoardEntry{
			{ID: "agent", Session: &model.Session{ID: "agent", HeadlessID: "hl_1"}},
			{ID: "mine", Session: &model.Session{ID: "mine", HeadlessID: "hl_2", StartedInKowalski: true}},
		}}
		f := &facade.SessionFacade{SessionService: &fakeSessionService{board: board}}

		view, err := f.Board(ctx)

		require.NoError(t, err)
		assert.True(t, view.Sessions[0].AgentSubSession)
		assert.False(t, view.Sessions[1].AgentSubSession)
	})
}

// TestSessionFacadeMessages covers:
// - when asked for the messages around one, passes the window and marks that message
// - when the session id is empty, returns an error without asking the service
func TestSessionFacadeMessages(t *testing.T) {
	ctx := context.Background()

	t.Run("when asked for the messages around one, passes the window and marks that message", func(t *testing.T) {
		service := &fakeSessionService{messages: &model.SessionMessages{SessionID: "s1", Title: "one", TargetID: "m2", Messages: []*model.Message{
			{ID: "m1", Sender: "human", Text: "a"}, {ID: "m2", Sender: "session", Text: "b"},
		}}}
		f := &facade.SessionFacade{SessionService: service}

		view, err := f.Messages(ctx, " s1 ", " m2 ", 10)

		require.NoError(t, err)
		assert.Equal(t, &model.MessageWindow{SessionID: "s1", AroundMessageID: "m2", Before: 4, After: 5}, service.window)
		assert.False(t, view.Messages[0].IsTarget)
		assert.True(t, view.Messages[1].IsTarget)
	})
	t.Run("when the session id is empty, returns an error without asking the service", func(t *testing.T) {
		service := &fakeSessionService{}
		f := &facade.SessionFacade{SessionService: service}

		_, err := f.Messages(ctx, " ", "", 0)

		assert.Error(t, err)
		assert.Equal(t, facade.ErrorBadInput, facade.KindOf(err))
		assert.Nil(t, service.window)
	})
}

type fakeHealthService struct {
	health *model.Health
}

func (s *fakeHealthService) Health(ctx context.Context) *model.Health {
	return s.health
}

// TestHealthFacadeHealth covers:
// - when rounds finished, returns each with its steps, which failed or were skipped, and its summary line
// - when no round finished yet, returns null rounds
// - when botmux failed, returns why
func TestHealthFacadeHealth(t *testing.T) {
	ctx := context.Background()
	newHealth := func() *model.Health {
		return &model.Health{Home: "/h", PID: 7, StartedAt: time.Now().Add(-time.Minute), NotesInterval: time.Hour, LLM: model.LLMSettings{CLI: "agy"}, NotesDir: "/h/notes", ObsidianVault: "notes"}
	}

	t.Run("when rounds finished, returns each with its steps, which failed or were skipped, and its summary line", func(t *testing.T) {
		health := newHealth()
		round := &model.RoundReport{Kind: model.RoundKindDecisions, StartedAt: time.Date(2026, 12, 10, 9, 30, 0, 0, time.Local), Duration: 1500 * time.Millisecond}
		round.RecordStep(model.RoundStepSync, nil)
		round.RecordStep(model.RoundStepUpdateDecisionItems, errors.New("db locked"))
		round.RecordStep(model.RoundStepSendUrgentDecisions, fmt.Errorf("%w: update-decision-items", model.ErrEarlierStepFailed))
		round.Sync = model.NewSyncReport(nil)
		health.DecisionRound = round
		f := &facade.HealthFacade{HealthService: &fakeHealthService{health: health}}

		view := f.Health(ctx)

		assert.Equal(t, "decisions", view.DecisionRound.Kind)
		assert.Equal(t, int64(1500), view.DecisionRound.DurationMs)
		assert.True(t, view.DecisionRound.Failed)
		assert.Equal(t, "09:30:00 newMessages=0 update-decision-items=failed send-urgent-decisions=skipped took=1.5s", view.DecisionRound.Summary)
		assert.Equal(t, &facade.RoundStepView{Step: "update-decision-items", Error: "db locked"}, view.DecisionRound.Steps[1])
		assert.True(t, view.DecisionRound.Steps[2].Skipped)
		assert.InDelta(t, 60, view.UptimeSeconds, 2)
		assert.Equal(t, int64(3600), view.NotesIntervalSeconds)
	})
	t.Run("when no round finished yet, returns null rounds", func(t *testing.T) {
		f := &facade.HealthFacade{HealthService: &fakeHealthService{health: newHealth()}}

		data, err := json.Marshal(f.Health(ctx))

		require.NoError(t, err)
		var fields map[string]any
		require.NoError(t, json.Unmarshal(data, &fields))
		assert.Nil(t, fields["decisionRound"])
		assert.Nil(t, fields["notesRound"])
	})
	t.Run("when botmux failed, returns why", func(t *testing.T) {
		health := newHealth()
		health.Botmux = model.BotmuxStatus{Err: errors.New("botmux down")}
		f := &facade.HealthFacade{HealthService: &fakeHealthService{health: health}}

		view := f.Health(ctx)

		assert.False(t, view.Botmux.Reachable)
		assert.Equal(t, "botmux down", view.Botmux.Error)
	})
}

// TestEventFacadeSubscribe covers:
// - when an event is published, returns it as a view with camelCase keys
// - when ctx is done, closes the channel and ends the subscription
func TestEventFacadeSubscribe(t *testing.T) {
	t.Run("when an event is published, returns it as a view with camelCase keys", func(t *testing.T) {
		bus := eventbus.New()
		f := &facade.EventFacade{EventService: &service_impl.EventServiceImpl{Subscriber: bus}}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		views := f.Subscribe(ctx)

		bus.Publish(&model.Event{Type: model.EventNotesUpdated, At: time.Unix(0, 0).UTC(), Direction: "proj"})

		data, err := json.Marshal(<-views)
		require.NoError(t, err)
		assert.JSONEq(t, `{"type":"notes.updated","at":"1970-01-01T00:00:00Z","direction":"proj"}`, string(data))
	})
	t.Run("when ctx is done, closes the channel and ends the subscription", func(t *testing.T) {
		bus := eventbus.New()
		f := &facade.EventFacade{EventService: &service_impl.EventServiceImpl{Subscriber: bus}}
		ctx, cancel := context.WithCancel(context.Background())
		views := f.Subscribe(ctx)

		cancel()

		select {
		case _, open := <-views:
			assert.False(t, open)
		case <-time.After(time.Second):
			t.Fatal("the channel stayed open")
		}
	})
}

// TestKindOf covers:
// - when the error says something is missing, returns ErrorNotFound
// - when the error says something exists or changed meanwhile, or the session takes no reply from the dashboard, returns ErrorConflict
// - when the error is about the input, returns ErrorBadInput
// - when botmux failed a call, returns ErrorUpstream
// - when the error is anything else, returns ErrorInternal
func TestKindOf(t *testing.T) {
	t.Run("when the error says something is missing, returns ErrorNotFound", func(t *testing.T) {
		assert.Equal(t, facade.ErrorNotFound, facade.KindOf(fmt.Errorf("direction %q: %w", "x", model.ErrNotFound)))
	})
	t.Run("when the error says something exists or changed meanwhile, or the session takes no reply from the dashboard, returns ErrorConflict", func(t *testing.T) {
		assert.Equal(t, facade.ErrorConflict, facade.KindOf(model.ErrExists))
		assert.Equal(t, facade.ErrorConflict, facade.KindOf(model.ErrNoteChanged))
		assert.Equal(t, facade.ErrorConflict, facade.KindOf(fmt.Errorf("%w: chat", model.ErrReplyUnsupported)))
	})
	t.Run("when the error is about the input, returns ErrorBadInput", func(t *testing.T) {
		for _, err := range []error{
			model.ErrEmptyName, model.ErrEmptyComment, model.ErrUnknownStatus, model.ErrUnknownFilter,
			model.ErrEmptyReply, model.ErrNoBot, model.ErrRelativeWorkingDir, model.ErrEmptyTask,
		} {
			assert.Equal(t, facade.ErrorBadInput, facade.KindOf(err), err.Error())
		}
	})
	t.Run("when botmux failed a call, returns ErrorUpstream", func(t *testing.T) {
		assert.Equal(t, facade.ErrorUpstream, facade.KindOf(fmt.Errorf("reply: %w: busy", model.ErrBotmuxCallFailed)))
	})
	t.Run("when the error is anything else, returns ErrorInternal", func(t *testing.T) {
		assert.Equal(t, facade.ErrorInternal, facade.KindOf(errors.New("disk full")))
	})
}

// TestSessionFacadeBots covers:
// - when the service returns bots, returns each with its app id, name, CLI and working directories with camelCase keys
// - when the service fails, returns its error
func TestSessionFacadeBots(t *testing.T) {
	ctx := context.Background()

	t.Run("when the service returns bots, returns each with its app id, name, CLI and working directories with camelCase keys", func(t *testing.T) {
		f := &facade.SessionFacade{SessionService: &fakeSessionService{bots: []*model.Bot{
			{AppID: "app-1", Name: "Claude", CLI: "claude-code", WorkingDirs: []string{"/work"}},
			{AppID: "app-2", Name: "app-2", WorkingDirs: []string{}},
		}}}

		views, err := f.Bots(ctx)

		require.NoError(t, err)
		data, err := json.Marshal(views)
		require.NoError(t, err)
		assert.JSONEq(t, `[{"botAppId":"app-1","botName":"Claude","cli":"claude-code","workingDirs":["/work"]},{"botAppId":"app-2","botName":"app-2","workingDirs":[]}]`, string(data))
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		f := &facade.SessionFacade{SessionService: &fakeSessionService{err: model.ErrBotmuxCallFailed}}

		_, err := f.Bots(ctx)

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
	})
}
