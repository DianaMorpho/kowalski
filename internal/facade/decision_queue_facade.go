package facade

import (
	"context"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type QueueInput struct {
	// Status is pending (the default), handled, closed, done for handled and closed, or all.
	Status string
	// Group is urgent, decide, review, operate or track; empty for all.
	Group      string
	Direction  string
	Unassigned bool
	Text       string
}

type QueueSessionView struct {
	Title            string `json:"title"`
	State            string `json:"state"`
	CLI              string `json:"cli,omitempty"`
	BotName          string `json:"botName,omitempty"`
	WorkingDirectory string `json:"workingDirectory,omitempty"`
	Link             string `json:"link,omitempty"`
}

type QueueItemView struct {
	SessionID      string                      `json:"sessionId"`
	MessageID      string                      `json:"messageId"`
	Needs          string                      `json:"needs"`
	Group          string                      `json:"group"`
	Status         string                      `json:"status"`
	Urgent         bool                        `json:"urgent"`
	Headline       string                      `json:"headline"`
	Summary        *DecisionSummaryContentView `json:"summary"`
	Message        string                      `json:"message"`
	MessageAt      time.Time                   `json:"messageAt"`
	WaitingSeconds int64                       `json:"waitingSeconds"`
	UpdatedAt      time.Time                   `json:"updatedAt,omitzero"`
	Direction      string                      `json:"direction"`
	ObsidianURL    string                      `json:"obsidianUrl,omitempty"`
	// MessageLink opens the message itself when the message link command found it; the session's link opens its chat.
	MessageLink string            `json:"messageLink,omitempty"`
	Session     *QueueSessionView `json:"session"`
	// ReplyMode is headless when the dashboard can reply to the session, managed_thread when Kowalski passes the reply
	// on in the thread of the session's task, and open_only when the user must reply in its chat.
	ReplyMode string `json:"replyMode"`
	ReplyHint string `json:"replyHint"`
	// TaskID is the open task the session runs, absent for a session the user runs.
	TaskID int64 `json:"taskId,omitempty"`
}

type QueueView struct {
	Items           []*QueueItemView `json:"items"`
	GroupCounts     map[string]int   `json:"groupCounts"`
	DirectionCounts map[string]int   `json:"directionCounts"`
	UnassignedCount int              `json:"unassignedCount"`
	// SessionsError says why the items come without their botmux sessions.
	SessionsError string `json:"sessionsError,omitempty"`
}

type DecisionItemStatusView struct {
	SessionID string    `json:"sessionId"`
	MessageID string    `json:"messageId"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type ReplyView struct {
	*DecisionItemStatusView
	// TriggerID is botmux's id of the turn the reply started, empty for a reply Kowalski posted in a task's thread.
	TriggerID string `json:"triggerId"`
	// TaskID and ThreadMessageID are the task and the message Kowalski posted in its thread.
	TaskID          int64  `json:"taskId,omitempty"`
	ThreadMessageID string `json:"threadMessageId,omitempty"`
}

func (f *DecisionItemFacade) Queue(ctx context.Context, input *QueueInput) (*QueueView, error) {
	query, err := model.NewQueueQuery(strings.TrimSpace(input.Status), strings.TrimSpace(input.Group), input.Direction, input.Unassigned, input.Text)
	if err != nil {
		return nil, err
	}
	queue, err := f.DecisionQueueService.List(ctx, query)
	if err != nil {
		return nil, err
	}
	return toQueueView(queue, time.Now()), nil
}

func (f *DecisionItemFacade) SetStatus(ctx context.Context, sessionID, messageID, status string) (*DecisionItemStatusView, error) {
	item, err := f.DecisionItemService.SetStatus(ctx, strings.TrimSpace(sessionID), strings.TrimSpace(messageID), strings.TrimSpace(status))
	if err != nil {
		return nil, err
	}
	return &DecisionItemStatusView{SessionID: item.SessionID, MessageID: item.MessageID, Status: item.Status, UpdatedAt: item.UpdatedAt}, nil
}

func (f *DecisionItemFacade) Reply(ctx context.Context, sessionID, messageID, text string) (*ReplyView, error) {
	item, receipt, err := f.DecisionItemService.Reply(ctx, strings.TrimSpace(sessionID), strings.TrimSpace(messageID), text)
	if err != nil {
		return nil, err
	}
	return &ReplyView{
		DecisionItemStatusView: &DecisionItemStatusView{SessionID: item.SessionID, MessageID: item.MessageID, Status: item.Status, UpdatedAt: item.UpdatedAt},
		TriggerID:              receipt.TriggerID,
		TaskID:                 receipt.TaskID,
		ThreadMessageID:        receipt.ThreadMessageID,
	}, nil
}

func toQueueView(queue *model.DecisionQueue, now time.Time) *QueueView {
	view := &QueueView{
		Items:           xslices.Map(queue.Entries, func(entry *model.QueueEntry) *QueueItemView { return toQueueItemView(entry, now) }),
		GroupCounts:     map[string]int{},
		DirectionCounts: map[string]int{},
	}
	for _, group := range model.QueueGroups() {
		view.GroupCounts[group] = queue.GroupCounts[group]
	}
	for name, count := range queue.DirectionCounts {
		if name == "" {
			view.UnassignedCount = count
			continue
		}
		view.DirectionCounts[name] = count
	}
	if queue.SessionsErr != nil {
		view.SessionsError = queue.SessionsErr.Error()
	}
	return view
}

func toQueueItemView(entry *model.QueueEntry, now time.Time) *QueueItemView {
	item := entry.Item
	view := &QueueItemView{
		SessionID:      item.SessionID,
		MessageID:      item.MessageID,
		Needs:          item.Needs,
		Group:          entry.Group(),
		Status:         item.Status,
		Urgent:         item.Urgent,
		Headline:       entry.Headline(),
		Message:        entry.MessageText,
		MessageAt:      item.MessageAt,
		WaitingSeconds: int64(item.Waiting(now) / time.Second),
		UpdatedAt:      item.UpdatedAt,
		Direction:      entry.DirectionName(),
		ObsidianURL:    entry.ObsidianURL,
		MessageLink:    item.MessageLink,
		Session:        &QueueSessionView{Title: entry.SessionTitle, State: string(model.SessionUnknown), Link: item.SessionLink},
	}
	channel := entry.ReplyChannel()
	view.ReplyMode, view.ReplyHint = string(channel.Mode), channel.Hint
	if entry.Task != nil {
		view.TaskID = entry.Task.ID
	}
	if item.Summary != nil {
		view.Summary = toDecisionSummaryContentView(item.Summary)
	}
	if session := entry.Session; session != nil {
		view.Session.State = string(session.State())
		view.Session.CLI = session.CLI
		view.Session.BotName = session.BotName
		view.Session.WorkingDirectory = session.WorkingDirectory
		if view.Session.Title == "" {
			view.Session.Title = session.Title
		}
		if session.Link != "" {
			view.Session.Link = session.Link
		}
	}
	return view
}
