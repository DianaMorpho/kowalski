package model

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	DecisionItemPending = "pending"
	DecisionItemHandled = "handled"
	DecisionItemClosed  = "closed"

	urgentMessageMaxAge = 30 * time.Minute
	raisedHandDelay     = time.Minute
	raisedHandSkew      = 5 * time.Second
	sessionTitleLabel   = "会话："
	messageLinkLabel    = "会话消息："
	headlineMaxLetters  = 80
	textlessHeadline    = "（消息没有文字，请打开会话查看）"
)

type GradedMessage struct {
	Message *SessionMessage
	Needs   string
}

type GradedMessageQuery struct {
	Needs               []string
	WithoutDecisionItem bool
}

type SessionActivity struct {
	LastHumanAt time.Time
	Closed      bool
	// AgentSubSession is set when another agent started the session for its own work; see Session.IsAgentSubSession.
	AgentSubSession bool
}

type DecisionItem struct {
	SessionID string
	MessageID string
	Needs     string
	MessageAt time.Time
	Status    string
	Summary   *DecisionSummary
	// MessageLink opens the message itself, as the message link command found it; empty until it did.
	MessageLink         string
	SessionLink         string
	Urgent              bool
	UrgentMessageSentAt time.Time
	// ReopenedAt is when the user last put the item back on the queue; zero when they never did.
	ReopenedAt time.Time
	UpdatedAt  time.Time
}

func DecisionItemNeeds() []string {
	return []string{NeedsDecide, NeedsReview, NeedsOperate, NeedsTrack}
}

func NewDecisionItem(graded *GradedMessage) (*DecisionItem, error) {
	if !slices.Contains(DecisionItemNeeds(), graded.Needs) {
		return nil, fmt.Errorf("message %q needs %s: %w", graded.Message.ID, graded.Needs, ErrNoDecisionNeeded)
	}
	return &DecisionItem{
		SessionID: graded.Message.SessionID,
		MessageID: graded.Message.ID,
		Needs:     graded.Needs,
		Urgent:    graded.Message.RaisedHand,
		MessageAt: graded.Message.At,
		Status:    DecisionItemPending,
		UpdatedAt: time.Now(),
	}, nil
}

// UpdateStatus marks the item handled once the user wrote to the session after the item came up or was reopened, and
// closed once the session closed or when another agent started the session, unless the user reopened it.
func (i *DecisionItem) UpdateStatus(activity SessionActivity) {
	if !i.IsPending() {
		return
	}
	switch {
	case activity.AgentSubSession && i.ReopenedAt.IsZero():
		i.Status = DecisionItemClosed
	case activity.LastHumanAt.After(i.pendingSince()):
		i.Status = DecisionItemHandled
	case activity.Closed && i.ReopenedAt.IsZero():
		i.Status = DecisionItemClosed
	default:
		return
	}
	i.UpdatedAt = time.Now()
}

func (i *DecisionItem) pendingSince() time.Time {
	if i.ReopenedAt.After(i.MessageAt) {
		return i.ReopenedAt
	}
	return i.MessageAt
}

// SetStatusByUser takes the status the user chose: handled or closed takes the item off the queue, and pending puts it
// back until the user next writes to the session.
func (i *DecisionItem) SetStatusByUser(status string) error {
	switch status {
	case DecisionItemHandled, DecisionItemClosed:
		if i.Status == status {
			return nil
		}
	case DecisionItemPending:
		if i.IsPending() {
			return nil
		}
		i.ReopenedAt = time.Now()
	default:
		return fmt.Errorf("%w: %q", ErrUnknownStatus, status)
	}
	i.Status = status
	i.UpdatedAt = time.Now()
	return nil
}

func TakeRaisedHand(items []*DecisionItem, raisedAt time.Time) {
	raisedItems := xslices.Filter(items, func(item *DecisionItem) bool {
		return item.IsPending() && !item.MessageAt.After(raisedAt.Add(raisedHandSkew)) && raisedAt.Sub(item.MessageAt) <= raisedHandDelay
	})
	item, found := xslices.MaxBy(raisedItems, func(a, b *DecisionItem) bool { return a.MessageAt.Before(b.MessageAt) })
	if !found || item.Urgent {
		return
	}
	item.Urgent = true
	item.UpdatedAt = time.Now()
}

func (i *DecisionItem) IsPending() bool {
	return i.Status == DecisionItemPending
}

// Waiting is how long the item waited for the user: until now while it is pending, until it left the queue after.
func (i *DecisionItem) Waiting(now time.Time) time.Duration {
	end := now
	if !i.IsPending() && !i.UpdatedAt.IsZero() {
		end = i.UpdatedAt
	}
	return max(0, end.Sub(i.MessageAt))
}

func (i *DecisionItem) NeedsSummary() bool {
	return i.IsPending() && i.Summary == nil
}

func (i *DecisionItem) SetSummary(summary *DecisionSummary) {
	i.Summary = summary
	i.UpdatedAt = time.Now()
}

func (i *DecisionItem) SetSessionLink(link string) {
	if link == "" || link == i.SessionLink {
		return
	}
	i.SessionLink = link
	i.UpdatedAt = time.Now()
}

// NeedsMessageLink says whether the message link command is to find the link that opens the item's message.
func (i *DecisionItem) NeedsMessageLink() bool {
	return i.IsPending() && i.MessageLink == ""
}

// SetMessageLink keeps the link that opens the item's message, and returns false for an item that has one or left the
// queue meanwhile.
func (i *DecisionItem) SetMessageLink(link string) bool {
	if link == "" || !i.NeedsMessageLink() {
		return false
	}
	i.MessageLink = link
	i.UpdatedAt = time.Now()
	return true
}

func (i *DecisionItem) SourceLink() string {
	return cmp.Or(i.MessageLink, i.SessionLink)
}

// Headline is the line a list of decisions shows for the item: the summary's title, or else the first line of the message.
func (i *DecisionItem) Headline(messageText string) string {
	if i.Summary != nil && i.Summary.Title != "" {
		return i.Summary.Title
	}
	for _, line := range strings.Split(messageText, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return AbbreviateText(line, headlineMaxLetters)
		}
	}
	return textlessHeadline
}

func (i *DecisionItem) NeedsUrgentMessage(now time.Time) bool {
	return i.IsPending() && i.Urgent && i.UrgentMessageSentAt.IsZero() && now.Sub(i.MessageAt) <= urgentMessageMaxAge
}

func (i *DecisionItem) BuildUrgentNotice(sessionTitle, messageText string) *UrgentNotice {
	notice := &UrgentNotice{
		Headline:     i.Headline(messageText),
		SessionTitle: sessionTitle,
		Link:         i.SourceLink(),
		RequestID:    i.urgentRequestID(),
	}
	if i.Summary != nil {
		notice.Description = i.Summary.Text()
	}
	return notice
}

func (i *DecisionItem) RecordUrgentMessageSent() {
	i.UrgentMessageSentAt = time.Now()
	i.UpdatedAt = i.UrgentMessageSentAt
}

func (i *DecisionItem) urgentRequestID() string {
	sum := sha256.Sum256([]byte(i.SessionID + "/" + i.MessageID))
	return "kow-urgent-" + hex.EncodeToString(sum[:12])
}

type DecisionItemReport struct {
	Created              int
	StatusCounts         map[string]int
	UnreachableBotAppIDs []string
}
