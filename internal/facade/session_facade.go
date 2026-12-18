package facade

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

var errEmptySessionID = errors.New("session id is empty")

type SessionView struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	State            string `json:"state"`
	TaskKind         string `json:"taskKind,omitempty"`
	CLI              string `json:"cli,omitempty"`
	BotName          string `json:"botName,omitempty"`
	WorkingDirectory string `json:"workingDirectory,omitempty"`
	Link             string `json:"link,omitempty"`
	// AgentSubSession is set on a headless session another agent started for its own work, which Kowalski does not read.
	AgentSubSession bool `json:"agentSubSession,omitempty"`
	// NodeID is the kow node whose machine runs the session, empty for a session of this machine.
	NodeID         string    `json:"nodeId,omitempty"`
	LastActivityAt time.Time `json:"lastActivityAt,omitzero"`
	Direction      string    `json:"direction"`
	PendingItems   int       `json:"pendingItems"`
	UrgentItems    int       `json:"urgentItems"`
}

type SessionBoardView struct {
	Sessions             []*SessionView `json:"sessions"`
	UnreachableBotAppIDs []string       `json:"unreachableBotAppIds"`
	// SessionsError says why the sessions are only those Kowalski knows, with the state unknown.
	SessionsError string `json:"sessionsError,omitempty"`
}

type SessionMessageView struct {
	ID       string    `json:"id"`
	Sender   string    `json:"sender"`
	At       time.Time `json:"at"`
	Text     string    `json:"text"`
	IsTarget bool      `json:"isTarget"`
}

type SessionMessagesView struct {
	SessionID string                `json:"sessionId"`
	Title     string                `json:"title"`
	TargetID  string                `json:"targetId,omitempty"`
	Messages  []*SessionMessageView `json:"messages"`
}

type BotView struct {
	BotAppID    string   `json:"botAppId"`
	BotName     string   `json:"botName"`
	CLI         string   `json:"cli,omitempty"`
	WorkingDirs []string `json:"workingDirs"`
}

type SessionFacade struct {
	SessionService service.SessionService
}

func (f *SessionFacade) Board(ctx context.Context) (*SessionBoardView, error) {
	board, err := f.SessionService.Board(ctx)
	if err != nil {
		return nil, err
	}
	view := &SessionBoardView{
		Sessions:             xslices.Map(board.Entries, toSessionView),
		UnreachableBotAppIDs: append([]string{}, board.UnreachableBotAppIDs...),
	}
	if board.SessionsErr != nil {
		view.SessionsError = board.SessionsErr.Error()
	}
	return view, nil
}

// Messages returns limit messages of the session: the newest ones, or those around aroundMessageID when it is set.
func (f *SessionFacade) Messages(ctx context.Context, sessionID, aroundMessageID string, limit int) (*SessionMessagesView, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errEmptySessionID
	}
	messages, err := f.SessionService.Messages(ctx, model.NewMessageWindow(sessionID, strings.TrimSpace(aroundMessageID), limit))
	if err != nil {
		return nil, err
	}
	return &SessionMessagesView{
		SessionID: messages.SessionID,
		Title:     messages.Title,
		TargetID:  messages.TargetID,
		Messages: xslices.Map(messages.Messages, func(message *model.Message) *SessionMessageView {
			return &SessionMessageView{
				ID:       message.ID,
				Sender:   message.Sender,
				At:       message.At,
				Text:     message.Text,
				IsTarget: message.ID == messages.TargetID,
			}
		}),
	}, nil
}

func (f *SessionFacade) Bots(ctx context.Context) ([]*BotView, error) {
	bots, err := f.SessionService.Bots(ctx)
	if err != nil {
		return nil, err
	}
	return xslices.Map(bots, func(bot *model.Bot) *BotView {
		return &BotView{BotAppID: bot.AppID, BotName: bot.Name, CLI: bot.CLI, WorkingDirs: append([]string{}, bot.WorkingDirs...)}
	}), nil
}

func toSessionView(entry *model.SessionBoardEntry) *SessionView {
	view := &SessionView{
		ID:             entry.ID,
		Title:          entry.Title,
		State:          string(entry.State()),
		LastActivityAt: entry.LastActivityAt(),
		PendingItems:   entry.PendingItems,
		UrgentItems:    entry.UrgentItems,
	}
	if entry.Direction != nil {
		view.Direction = entry.Direction.Name
	}
	if session := entry.Session; session != nil {
		view.TaskKind = session.Task.Kind
		view.CLI = session.CLI
		view.BotName = session.BotName
		view.WorkingDirectory = session.WorkingDirectory
		view.Link = session.Link
		view.AgentSubSession = session.IsAgentSubSession()
		view.NodeID = session.NodeID
	}
	return view
}
