package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

type fakeEventPublisher struct {
	events []*model.Event
}

func (p *fakeEventPublisher) Publish(event *model.Event) {
	p.events = append(p.events, event)
}

func (p *fakeEventPublisher) types() []model.EventType {
	return xslices.Map(p.events, func(event *model.Event) model.EventType { return event.Type })
}

// TestDecisionItemServiceImplSetStatus covers:
// - when the user marks a pending item handled, stores it and tells the dashboard the queue changed
// - when the user puts an item back, stores it pending with when it was reopened
// - when the message has no item, returns ErrNotFound and tells the dashboard nothing
// - when the status is unknown, returns ErrUnknownStatus and stores nothing
func TestDecisionItemServiceImplSetStatus(t *testing.T) {
	ctx := context.Background()

	t.Run("when the user marks a pending item handled, stores it and tells the dashboard the queue changed", func(t *testing.T) {
		f := newItemFixture()
		f.addPendingItem("s1", "m1", model.NeedsDecide)
		events := &fakeEventPublisher{}
		f.service.Events = events

		item, err := f.service.SetStatus(ctx, "s1", "m1", model.DecisionItemHandled)

		require.NoError(t, err)
		assert.Equal(t, model.DecisionItemHandled, item.Status)
		assert.Equal(t, model.DecisionItemHandled, f.itemRepo.items["s1/m1"].Status)
		assert.Equal(t, []model.EventType{model.EventQueueUpdated}, events.types())
	})
	t.Run("when the user puts an item back, stores it pending with when it was reopened", func(t *testing.T) {
		f := newItemFixture()
		f.addPendingItem("s1", "m1", model.NeedsDecide)
		f.itemRepo.items["s1/m1"].Status = model.DecisionItemClosed

		_, err := f.service.SetStatus(ctx, "s1", "m1", model.DecisionItemPending)

		require.NoError(t, err)
		stored := f.itemRepo.items["s1/m1"]
		assert.Equal(t, model.DecisionItemPending, stored.Status)
		assert.False(t, stored.ReopenedAt.IsZero())
	})
	t.Run("when the message has no item, returns ErrNotFound and tells the dashboard nothing", func(t *testing.T) {
		f := newItemFixture()
		events := &fakeEventPublisher{}
		f.service.Events = events

		_, err := f.service.SetStatus(ctx, "s1", "ghost", model.DecisionItemHandled)

		assert.ErrorIs(t, err, model.ErrNotFound)
		assert.Empty(t, events.events)
	})
	t.Run("when the status is unknown, returns ErrUnknownStatus and stores nothing", func(t *testing.T) {
		f := newItemFixture()
		f.addPendingItem("s1", "m1", model.NeedsDecide)

		_, err := f.service.SetStatus(ctx, "s1", "m1", "done")

		assert.ErrorIs(t, err, model.ErrUnknownStatus)
		assert.Equal(t, model.DecisionItemPending, f.itemRepo.items["s1/m1"].Status)
	})
}

type queueFixture struct {
	items      *fakeDecisionItemRepo
	messages   *fakeMessageRepo
	directions *fakeDirectionRepo
	lister     *fakeSessionLister
	service    *service_impl.DecisionQueueServiceImpl
}

func newQueueFixture(t *testing.T) *queueFixture {
	t.Helper()
	f := &queueFixture{
		items:      newFakeDecisionItemRepo(),
		messages:   newFakeMessageRepo(),
		directions: &fakeDirectionRepo{},
		lister:     &fakeSessionLister{sessions: []*model.Session{{ID: "s1", CLI: "claude-code", WorkingDirectory: "/repo", Task: model.Task{Kind: "needs_you"}}}},
	}
	f.service = &service_impl.DecisionQueueServiceImpl{
		DecisionItemRepo: f.items,
		MessageRepo:      f.messages,
		DirectionRepo:    f.directions,
		SessionLister:    f.lister,
		ObsidianVault:    "notes",
	}
	direction, err := model.NewDirection("proj", "")
	require.NoError(t, err)
	direction.Assign("s1")
	direction.AssignNotesFile("proj")
	require.NoError(t, f.directions.Create(context.Background(), direction))
	f.messages.cursors["s1"] = &model.TranscriptCursor{SessionID: "s1", Title: "session one"}
	for i, id := range []string{"m1", "m2"} {
		at := time.Unix(int64(100*(i+1)), 0)
		f.messages.sessionMessages = append(f.messages.sessionMessages, &model.SessionMessage{Message: model.Message{SessionID: "s1", ID: id, At: at, Text: "please decide " + id}})
		f.items.items["s1/"+id] = &model.DecisionItem{SessionID: "s1", MessageID: id, Needs: model.NeedsDecide, MessageAt: at, Status: model.DecisionItemPending}
	}
	f.items.items["s2/m3"] = &model.DecisionItem{SessionID: "s2", MessageID: "m3", Needs: model.NeedsReview, MessageAt: time.Unix(50, 0), Status: model.DecisionItemHandled}
	return f
}

// TestDecisionQueueServiceImplList covers:
// - when items are pending, returns them newest first with their message, session title, botmux session, direction and notes link
// - when the query picks every status, returns the items of every status
// - when botmux can not list the sessions, returns the items without them and keeps the error
// - when an item's message is gone, returns the item with an empty message
func TestDecisionQueueServiceImplList(t *testing.T) {
	ctx := context.Background()
	pending := &model.QueueQuery{Statuses: []string{model.DecisionItemPending}}

	t.Run("when items are pending, returns them newest first with their message, session title, botmux session, direction and notes link", func(t *testing.T) {
		f := newQueueFixture(t)

		queue, err := f.service.List(ctx, pending)

		require.NoError(t, err)
		require.Len(t, queue.Entries, 2)
		entry := queue.Entries[0]
		assert.Equal(t, "m2", entry.Item.MessageID)
		assert.Equal(t, "please decide m2", entry.MessageText)
		assert.Equal(t, "session one", entry.SessionTitle)
		assert.Equal(t, "/repo", entry.Session.WorkingDirectory)
		assert.Equal(t, "proj", entry.DirectionName())
		assert.Equal(t, "obsidian://open?vault=notes&file=directions%2Fproj", entry.ObsidianURL)
		assert.NoError(t, queue.SessionsErr)
	})
	t.Run("when the query picks every status, returns the items of every status", func(t *testing.T) {
		f := newQueueFixture(t)

		queue, err := f.service.List(ctx, &model.QueueQuery{Statuses: []string{model.DecisionItemPending, model.DecisionItemHandled, model.DecisionItemClosed}})

		require.NoError(t, err)
		assert.Len(t, queue.Entries, 3)
		assert.Nil(t, queue.Entries[2].Direction)
	})
	t.Run("when botmux can not list the sessions, returns the items without them and keeps the error", func(t *testing.T) {
		f := newQueueFixture(t)
		f.lister.sessions, f.lister.err = nil, errors.New("botmux down")

		queue, err := f.service.List(ctx, pending)

		require.NoError(t, err)
		assert.Len(t, queue.Entries, 2)
		assert.Nil(t, queue.Entries[0].Session)
		assert.EqualError(t, queue.SessionsErr, "botmux down")
	})
	t.Run("when an item's message is gone, returns the item with an empty message", func(t *testing.T) {
		f := newQueueFixture(t)
		f.messages.sessionMessages = f.messages.sessionMessages[:1]

		queue, err := f.service.List(ctx, pending)

		require.NoError(t, err)
		assert.Empty(t, queue.Entries[0].MessageText)
	})
}

// TestSessionServiceImplBoard covers:
// - when botmux lists sessions, returns them with their direction and pending items
// - when botmux can not list the sessions, returns the sessions Kowalski knows and the error
func TestSessionServiceImplBoard(t *testing.T) {
	ctx := context.Background()

	t.Run("when botmux lists sessions, returns them with their direction and pending items", func(t *testing.T) {
		f := newQueueFixture(t)
		service := &service_impl.SessionServiceImpl{SessionLister: f.lister, MessageRepo: f.messages, DirectionRepo: f.directions, DecisionItemRepo: f.items}

		board, err := service.Board(ctx)

		require.NoError(t, err)
		require.Len(t, board.Entries, 1)
		assert.Equal(t, "proj", board.Entries[0].Direction.Name)
		assert.Equal(t, 2, board.Entries[0].PendingItems)
		assert.Equal(t, model.SessionNeedsYou, board.Entries[0].State())
	})
	t.Run("when botmux can not list the sessions, returns the sessions Kowalski knows and the error", func(t *testing.T) {
		f := newQueueFixture(t)
		f.lister.sessions, f.lister.err = nil, errors.New("botmux down")
		f.messages.known = []*model.KnownSession{{ID: "s1", Title: "session one"}, {ID: "s9"}}
		service := &service_impl.SessionServiceImpl{SessionLister: f.lister, MessageRepo: f.messages, DirectionRepo: f.directions, DecisionItemRepo: f.items}

		board, err := service.Board(ctx)

		require.NoError(t, err)
		assert.Len(t, board.Entries, 2)
		assert.Equal(t, model.SessionUnknown, board.Entries[0].State())
		assert.EqualError(t, board.SessionsErr, "botmux down")
	})
}

// TestSessionServiceImplMessages covers:
// - when the window centers on a message, returns the messages around it with the session title
// - when the session does not have the message, returns ErrNotFound
func TestSessionServiceImplMessages(t *testing.T) {
	ctx := context.Background()

	t.Run("when the window centers on a message, returns the messages around it with the session title", func(t *testing.T) {
		f := newQueueFixture(t)
		service := &service_impl.SessionServiceImpl{MessageRepo: f.messages}

		messages, err := service.Messages(ctx, model.NewMessageWindow("s1", "m1", 3))

		require.NoError(t, err)
		assert.Equal(t, "session one", messages.Title)
		assert.Equal(t, "m1", messages.TargetID)
		assert.Len(t, messages.Messages, 2)
	})
	t.Run("when the session does not have the message, returns ErrNotFound", func(t *testing.T) {
		f := newQueueFixture(t)
		service := &service_impl.SessionServiceImpl{MessageRepo: f.messages}

		_, err := service.Messages(ctx, model.NewMessageWindow("s1", "ghost", 3))

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestHealthServiceImplHealth covers:
// - when rounds finished, returns the newest of each kind with the botmux status
// - when the LLM is openai, names the key variable and says whether it is set, never its value
// - when the LLM is a CLI, leaves out the endpoint and the key variable
// - when botmux can not list the sessions, says it is unreachable and why
func TestHealthServiceImplHealth(t *testing.T) {
	ctx := context.Background()
	newService := func(config *model.Config, lister *fakeSessionLister) *service_impl.HealthServiceImpl {
		return &service_impl.HealthServiceImpl{
			RoundRepo:     repo_impl.NewRoundRepo(),
			SessionLister: lister,
			Config:        config,
			Home:          "/home/kow",
			PID:           42,
			StartedAt:     time.Unix(100, 0),
			LookupEnv: func(name string) (string, bool) {
				if name == "MY_KEY" {
					return "sk-secret", true
				}
				return "", false
			},
		}
	}

	t.Run("when rounds finished, returns the newest of each kind with the botmux status", func(t *testing.T) {
		service := newService(model.DefaultConfig(), &fakeSessionLister{sessions: []*model.Session{{ID: "s1"}}, unreachable: []string{"cli_x"}})
		round := model.NewRoundReport(model.RoundKindDecisions)
		service.RoundRepo.Save(round)

		health := service.Health(ctx)

		assert.Same(t, round, health.DecisionRound)
		assert.Nil(t, health.NotesRound)
		assert.True(t, health.Botmux.Reachable)
		assert.Equal(t, 1, health.Botmux.Sessions)
		assert.Equal(t, []string{"cli_x"}, health.Botmux.UnreachableBotAppIDs)
		assert.Equal(t, "/home/kow/notes", health.NotesDir)
		assert.Equal(t, "notes", health.ObsidianVault)
		assert.Equal(t, 42, health.PID)
	})
	t.Run("when the LLM is openai, names the key variable and says whether it is set, never its value", func(t *testing.T) {
		config := &model.Config{LLMCLI: model.LLMCLIOpenAI, LLMModel: "gpt", LLMAPIKeyEnv: "MY_KEY"}

		health := newService(config, &fakeSessionLister{}).Health(ctx)

		assert.Equal(t, model.LLMSettings{CLI: "openai", Model: "gpt", BaseURL: "https://api.openai.com/v1", APIKeyEnv: "MY_KEY", APIKeySet: true}, health.LLM)
	})
	t.Run("when the LLM is a CLI, leaves out the endpoint and the key variable", func(t *testing.T) {
		health := newService(&model.Config{LLMCLI: model.LLMCLIClaude, LLMAPIKeyEnv: "MY_KEY"}, &fakeSessionLister{}).Health(ctx)

		assert.Equal(t, model.LLMSettings{CLI: "claude"}, health.LLM)
	})
	t.Run("when botmux can not list the sessions, says it is unreachable and why", func(t *testing.T) {
		health := newService(model.DefaultConfig(), &fakeSessionLister{err: errors.New("botmux down")}).Health(ctx)

		assert.False(t, health.Botmux.Reachable)
		assert.EqualError(t, health.Botmux.Err, "botmux down")
	})
}

// TestRoundServiceImplEvents covers:
// - when a round finishes, keeps its report and tells the dashboard the queue changed and the round finished
// - when a round told the user about urgent items, also tells the dashboard how many
// - when a notes round finishes, keeps its report as a notes round
func TestRoundServiceImplEvents(t *testing.T) {
	ctx := context.Background()

	t.Run("when a round finishes, keeps its report and tells the dashboard the queue changed and the round finished", func(t *testing.T) {
		steps, service := newRoundFixture()
		steps.errMap[model.RoundStepSendUrgentDecisions] = errors.New("no channel")
		events := &fakeEventPublisher{}
		service.Events, service.RoundRepo = events, repo_impl.NewRoundRepo()

		report := service.RunRound(ctx, newRoundOptions())

		assert.Same(t, report, service.RoundRepo.Latest(model.RoundKindDecisions))
		assert.Equal(t, []model.EventType{model.EventUrgentRaised, model.EventQueueUpdated, model.EventRoundFinished}, events.types())
		assert.Equal(t, model.RoundKindDecisions, events.events[2].Round)
	})
	t.Run("when a round told the user about urgent items, also tells the dashboard how many", func(t *testing.T) {
		_, service := newRoundFixture()
		events := &fakeEventPublisher{}
		service.Events = events

		service.RunRound(ctx, newRoundOptions())

		assert.Equal(t, 1, events.events[0].Count)
	})
	t.Run("when a notes round finishes, keeps its report as a notes round", func(t *testing.T) {
		_, service := newRoundFixture()
		service.RoundRepo = repo_impl.NewRoundRepo()

		report := service.RunNotesRound(ctx, newRoundOptions())

		assert.Equal(t, model.RoundKindNotes, report.Kind)
		assert.Same(t, report, service.RoundRepo.Latest(model.RoundKindNotes))
		assert.Nil(t, service.RoundRepo.Latest(model.RoundKindDecisions))
	})
}

// TestDirectionServiceImplEvents covers:
// - when a direction is added, renamed or gets sessions, tells the dashboard the direction changed
// - when a comment is added, tells the dashboard the notes changed
// - when a comment is edited or deleted, tells the dashboard the notes changed
// - when editing or deleting a comment fails, tells the dashboard nothing
// - when the notes are read, gives the link that opens them in Obsidian
func TestDirectionServiceImplEvents(t *testing.T) {
	ctx := context.Background()

	t.Run("when a direction is added, renamed or gets sessions, tells the dashboard the direction changed", func(t *testing.T) {
		service, _ := newTestService(t)
		events := &fakeEventPublisher{}
		service.Events = events

		_, err := service.Add(ctx, "proj", "")
		require.NoError(t, err)
		_, err = service.Rename(ctx, "proj", "proj2")
		require.NoError(t, err)
		_, err = service.Assign(ctx, "proj2", "s1")
		require.NoError(t, err)

		assert.Equal(t, []model.EventType{model.EventDirectionUpdated, model.EventDirectionUpdated, model.EventDirectionUpdated}, events.types())
		assert.Equal(t, "proj2", events.events[2].Direction)
	})
	t.Run("when a comment is added, tells the dashboard the notes changed", func(t *testing.T) {
		service, _ := newTestService(t, "proj")
		events := &fakeEventPublisher{}
		service.Events = events

		_, err := service.AddNoteComment(ctx, "proj", model.NoteCommentFromDashboard, model.NoteQuote{}, "shorter please")

		require.NoError(t, err)
		assert.Equal(t, []model.EventType{model.EventNotesUpdated}, events.types())
	})
	t.Run("when a comment is edited or deleted, tells the dashboard the notes changed", func(t *testing.T) {
		service, _ := newTestService(t, "proj")
		comment, err := service.AddNoteComment(ctx, "proj", model.NoteCommentFromDashboard, model.NoteQuote{}, "shorter please")
		require.NoError(t, err)
		events := &fakeEventPublisher{}
		service.Events = events

		_, err = service.EditNoteComment(ctx, comment.ID, "much shorter")
		require.NoError(t, err)
		require.NoError(t, service.DeleteNoteComment(ctx, comment.ID))

		assert.Equal(t, []model.EventType{model.EventNotesUpdated, model.EventNotesUpdated}, events.types())
	})
	t.Run("when editing or deleting a comment fails, tells the dashboard nothing", func(t *testing.T) {
		service, _ := newTestService(t, "proj")
		events := &fakeEventPublisher{}
		service.Events = events

		_, editErr := service.EditNoteComment(ctx, 42, "much shorter")
		deleteErr := service.DeleteNoteComment(ctx, 42)

		assert.ErrorIs(t, editErr, model.ErrNotFound)
		assert.ErrorIs(t, deleteErr, model.ErrNotFound)
		assert.Empty(t, events.types())
	})
	t.Run("when the notes are read, gives the link that opens them in Obsidian", func(t *testing.T) {
		service, repo := newTestService(t, "proj")
		service.ObsidianVault = "vault"
		repo.stored[0].NotesFile = "proj"

		snapshot, err := service.Notes(ctx, "proj")

		require.NoError(t, err)
		assert.Equal(t, "obsidian://open?vault=vault&file=directions%2Fproj", snapshot.ObsidianURL)
	})
}
