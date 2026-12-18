package model

import (
	"slices"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

type SendNeedsCheck struct {
	Values []string
	// MentionsUser says that a session running a task Kowalski handed to its bot mentions the user, which only
	// Kowalski does while the user is away from the task's thread.
	MentionsUser bool
	// AsksUserWithoutFinal says that a session running a task Kowalski handed to its bot asks the user to act in a send
	// that is not final, which Kowalski, taking up only the final answers of a task, would miss.
	AsksUserWithoutFinal bool
}

func (c *SendNeedsCheck) InvalidValues() []string {
	return xslices.Filter(c.Values, func(value string) bool { return !IsNeeds(value) })
}

func (c *SendNeedsCheck) NeedsPassed() bool {
	return len(c.InvalidValues()) == 0
}

func (c *SendNeedsCheck) Passed() bool {
	return c.NeedsPassed() && !c.MentionsUser && !c.AsksUserWithoutFinal
}

// AsksUserWithoutFinal says whether the send asks the user to decide, review, operate or track without --response-kind
// final; botmux sends a message that names no response kind as progress.
func (m *SessionMessage) AsksUserWithoutFinal() bool {
	return slices.Contains(DecisionItemNeeds(), m.Needs) && m.ResponseKind != responseKindFinal
}

// Mentions says whether the send mentions anyone.
func (m *SessionMessage) Mentions() bool {
	return m.MentionBack || len(m.MentionOpenIDs) > 0
}

// TaskMentionGuard keeps the bot of a task from mentioning the user, which only Kowalski does, unless the user writes in
// the task's thread right now and so talks to the bot directly.
type TaskMentionGuard struct {
	UserPresent bool
	// OpenIDs tells the user and the bots apart; an open id that is no known bot's may be the user's.
	OpenIDs *KnownOpenIDs
}

// Blocks says whether the send mentions the user: a mention back, which answers whoever wrote last, or a mention of an
// open id that is the user's or no known bot's.
func (g *TaskMentionGuard) Blocks(send *SessionMessage) bool {
	if g.UserPresent {
		return false
	}
	return send.MentionBack || slices.ContainsFunc(send.MentionOpenIDs, func(openID string) bool {
		return g.OpenIDs.IsUser(openID) || !g.OpenIDs.IsBot(openID)
	})
}
