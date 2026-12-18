package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type DecisionItemService interface {
	// Update creates items for the messages that need the user to decide, review, operate or track and have none,
	// marks an item urgent when its session raised its hand with the message,
	// then updates the pending items from what happened in their sessions.
	Update(ctx context.Context) (*model.DecisionItemReport, error)

	// SendUrgentMessages tells the user about each pending urgent item whose message is recent, once per item, through
	// every notification channel, and returns how many items it told the user about.
	SendUrgentMessages(ctx context.Context) (int, error)

	// SetStatus takes the status the user chose for the item of the session's message: handled, closed, or pending to
	// put it back on the queue. It returns model.ErrNotFound when the message has no item.
	SetStatus(ctx context.Context, sessionID, messageID, status string) (*model.DecisionItem, error)

	// Reply gives the user's reply to the item's message to its session as the session's next turn, and marks the item
	// handled once botmux took the reply. It returns model.ErrReplyUnsupported, leaving the item as it is, when the
	// session takes replies only in its chat, and model.ErrNotFound when the message has no item.
	Reply(ctx context.Context, sessionID, messageID, text string) (*model.DecisionItem, *model.ReplyReceipt, error)

	// Escalate puts the item Kowalski raised about a task's bot on the queue with Kowalski's summary, and returns the
	// item as stored; an item the message already has keeps its status and urgency and takes what the item needs and
	// its summary.
	Escalate(ctx context.Context, item *model.DecisionItem) (*model.DecisionItem, error)

	// SettleByKowalski marks the pending item of the message handled, since Kowalski answered it, sent it back or found
	// it needs nothing; a message without a pending item stays as it is.
	SettleByKowalski(ctx context.Context, sessionID, messageID string) error

	// RecordUrgentSent records that the user was told about the item, so the urgent notices do not tell the user again.
	RecordUrgentSent(ctx context.Context, sessionID, messageID string) error

	// LinkMessages finds the links that open the messages of the pending items without one, through the message link
	// command in one call, and keeps them on the items, so that the command is asked about a message until it found
	// its link. It returns how many items it linked; without the command it does nothing.
	LinkMessages(ctx context.Context) (int, error)

	// CloseSessionItems closes the pending items of the session, as when the user closed the task the session worked
	// on, and returns how many it closed.
	CloseSessionItems(ctx context.Context, sessionID string) (int, error)

	// HandleSessionItems marks the pending items of the session handled, as when Kowalski passed the user's reply on to
	// the session, and returns how many it marked.
	HandleSessionItems(ctx context.Context, sessionID string) (int, error)
}
