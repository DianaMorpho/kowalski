package service_impl

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type DecisionItemServiceImpl struct {
	DecisionItemRepo repo.DecisionItemRepo
	MessageRepo      repo.MessageRepo
	SessionLister    SessionLister
	// UrgentNotifiers are the channels that tell the user about urgent decisions.
	UrgentNotifiers   []UrgentNotifier
	Events            EventPublisher
	SessionController SessionController
	// Tasks passes a reply to the session of an open task through Kowalski, in the task's thread; nil replies to every
	// session as one the user runs.
	Tasks service.TaskService
	// MessageLinkResolver runs the message link command; nil when none is configured, and items open their session.
	MessageLinkResolver MessageLinkResolver

	// mu keeps the round and the user from writing an item at once, so the round does not write back a status it read
	// before the user changed it.
	mu sync.Mutex
}

func (impl *DecisionItemServiceImpl) Update(ctx context.Context) (*model.DecisionItemReport, error) {
	impl.mu.Lock()
	defer impl.mu.Unlock()
	newItems, err := impl.createItems(ctx)
	if err != nil {
		return nil, err
	}
	pendingItems, err := impl.DecisionItemRepo.ListByStatus(ctx, model.DecisionItemPending)
	if err != nil {
		return nil, err
	}
	sessions, unreachableBotAppIDs, err := impl.SessionLister.List(ctx)
	if err != nil {
		return nil, err
	}
	lastHumanAtMap, err := impl.MessageRepo.LatestHumanMessageTimes(ctx)
	if err != nil {
		return nil, err
	}
	sessionMap := xslices.ToMap(sessions, func(session *model.Session) (string, *model.Session) { return session.ID, session })
	items := append(newItems, pendingItems...)
	for _, item := range items {
		activity := model.SessionActivity{LastHumanAt: lastHumanAtMap[item.SessionID]}
		if session, listed := sessionMap[item.SessionID]; listed {
			activity.Closed, activity.AgentSubSession = session.Closed, session.IsAgentSubSession()
		}
		item.UpdateStatus(activity)
	}
	sessionItemsMap := xslices.GroupBy(items, func(item *model.DecisionItem) string { return item.SessionID })
	for _, session := range sessions {
		model.TakeRaisedHand(sessionItemsMap[session.ID], session.RaisedHandAt())
	}
	sessionLinkMap := xslices.ToMap(sessions, func(session *model.Session) (string, string) { return session.ID, session.Link })
	for _, item := range items {
		item.SetSessionLink(sessionLinkMap[item.SessionID])
	}
	if err := impl.DecisionItemRepo.Save(ctx, items); err != nil {
		return nil, err
	}
	return &model.DecisionItemReport{
		Created:              len(newItems),
		StatusCounts:         xslices.CountValuesBy(items, func(item *model.DecisionItem) string { return item.Status }),
		UnreachableBotAppIDs: unreachableBotAppIDs,
	}, nil
}

func (impl *DecisionItemServiceImpl) createItems(ctx context.Context) ([]*model.DecisionItem, error) {
	query := &model.GradedMessageQuery{
		Needs:               model.DecisionItemNeeds(),
		WithoutDecisionItem: true,
	}
	gradedMessages, err := impl.DecisionItemRepo.ListGradedMessages(ctx, query)
	if err != nil {
		return nil, err
	}
	return xslices.TryMap(gradedMessages, model.NewDecisionItem)
}

func (impl *DecisionItemServiceImpl) SendUrgentMessages(ctx context.Context) (int, error) {
	pendingItems, err := impl.DecisionItemRepo.ListByStatus(ctx, model.DecisionItemPending)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	items := xslices.Filter(pendingItems, func(item *model.DecisionItem) bool { return item.NeedsUrgentMessage(now) })
	sent := 0
	var errs []error
	for _, item := range items {
		delivered, err := impl.notifyUrgent(ctx, item)
		if err != nil {
			errs = append(errs, err)
		}
		if delivered {
			sent++
		}
	}
	return sent, errors.Join(errs...)
}

// notifyUrgent tells the user about the item through every channel, and records it as sent when at least one channel
// took it, so a broken channel does not repeat the notice on the others every round; the channels that failed still
// return their error.
func (impl *DecisionItemServiceImpl) notifyUrgent(ctx context.Context, item *model.DecisionItem) (bool, error) {
	message, err := impl.MessageRepo.GetSessionMessage(ctx, item.SessionID, item.MessageID)
	if err != nil {
		return false, err
	}
	sessionTitle, err := readSessionTitle(ctx, impl.MessageRepo, item.SessionID)
	if err != nil {
		return false, err
	}
	notice := item.BuildUrgentNotice(sessionTitle, message.Text)
	var errs []error
	for _, notifier := range impl.UrgentNotifiers {
		errs = append(errs, notifier.Notify(ctx, notice))
	}
	if delivered := slices.Contains(errs, nil); !delivered {
		return false, errors.Join(errs...)
	}
	if err := impl.recordUrgentMessageSent(ctx, item); err != nil {
		return false, err
	}
	return true, errors.Join(errs...)
}

// recordUrgentMessageSent reads the item again before it records the notice, keeping a status the user set meanwhile.
func (impl *DecisionItemServiceImpl) recordUrgentMessageSent(ctx context.Context, item *model.DecisionItem) error {
	impl.mu.Lock()
	defer impl.mu.Unlock()
	current, err := impl.DecisionItemRepo.Get(ctx, item.SessionID, item.MessageID)
	if err != nil {
		return err
	}
	current.RecordUrgentMessageSent()
	return impl.DecisionItemRepo.Save(ctx, []*model.DecisionItem{current})
}

func (impl *DecisionItemServiceImpl) LinkMessages(ctx context.Context) (int, error) {
	if impl.MessageLinkResolver == nil {
		return 0, nil
	}
	externalItemsMap, err := impl.listUnlinkedItems(ctx)
	if err != nil || len(externalItemsMap) == 0 {
		return 0, err
	}
	links, err := impl.MessageLinkResolver.ResolveLinks(ctx, slices.Sorted(maps.Keys(externalItemsMap)))
	if err != nil {
		return 0, err
	}
	return impl.saveMessageLinks(ctx, externalItemsMap, links)
}

// listUnlinkedItems returns the pending items without a message link by the id the chat app gives their message,
// leaving out the messages it gave none.
func (impl *DecisionItemServiceImpl) listUnlinkedItems(ctx context.Context) (map[string][]*model.DecisionItem, error) {
	pendingItems, err := impl.DecisionItemRepo.ListByStatus(ctx, model.DecisionItemPending)
	if err != nil {
		return nil, err
	}
	externalItemsMap := map[string][]*model.DecisionItem{}
	for _, item := range xslices.Filter(pendingItems, (*model.DecisionItem).NeedsMessageLink) {
		message, err := impl.MessageRepo.GetSessionMessage(ctx, item.SessionID, item.MessageID)
		if errors.Is(err, model.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if message.ExternalMessageID != "" {
			externalItemsMap[message.ExternalMessageID] = append(externalItemsMap[message.ExternalMessageID], item)
		}
	}
	return externalItemsMap, nil
}

// saveMessageLinks keeps each web link the command found on the items of its message, read again so a status the user
// set meanwhile stays; a link of another scheme is left out and returned as an error.
func (impl *DecisionItemServiceImpl) saveMessageLinks(ctx context.Context, externalItemsMap map[string][]*model.DecisionItem, links map[string]string) (int, error) {
	impl.mu.Lock()
	defer impl.mu.Unlock()
	var linked []*model.DecisionItem
	var errs []error
	for _, externalID := range slices.Sorted(maps.Keys(links)) {
		items, asked := externalItemsMap[externalID]
		if !asked || strings.TrimSpace(links[externalID]) == "" {
			continue
		}
		link, err := model.NewMessageLink(links[externalID])
		if err != nil {
			errs = append(errs, fmt.Errorf("message %s: %w", externalID, err))
			continue
		}
		for _, item := range items {
			current, err := impl.DecisionItemRepo.Get(ctx, item.SessionID, item.MessageID)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if current.SetMessageLink(link) {
				linked = append(linked, current)
			}
		}
	}
	if err := impl.DecisionItemRepo.Save(ctx, linked); err != nil {
		return 0, err
	}
	if len(linked) > 0 {
		publish(impl.Events, model.NewEvent(model.EventQueueUpdated))
	}
	return len(linked), errors.Join(errs...)
}

func (impl *DecisionItemServiceImpl) SetStatus(ctx context.Context, sessionID, messageID, status string) (*model.DecisionItem, error) {
	impl.mu.Lock()
	defer impl.mu.Unlock()
	item, err := impl.DecisionItemRepo.Get(ctx, sessionID, messageID)
	if err != nil {
		return nil, err
	}
	if err := item.SetStatusByUser(status); err != nil {
		return nil, err
	}
	if err := impl.DecisionItemRepo.Save(ctx, []*model.DecisionItem{item}); err != nil {
		return nil, err
	}
	publish(impl.Events, model.NewEvent(model.EventQueueUpdated))
	return item, nil
}

func (impl *DecisionItemServiceImpl) Reply(ctx context.Context, sessionID, messageID, text string) (*model.DecisionItem, *model.ReplyReceipt, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil, model.ErrEmptyReply
	}
	item, err := impl.DecisionItemRepo.Get(ctx, sessionID, messageID)
	if err != nil {
		return nil, nil, err
	}
	if thread, found, err := impl.openTask(ctx, sessionID); err != nil || found {
		if err != nil {
			return nil, nil, err
		}
		return impl.replyInThread(ctx, item, thread, text)
	}
	sessions, _, err := impl.SessionLister.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	session, _ := xslices.Find(sessions, func(session *model.Session) bool { return session.ID == sessionID })
	if channel := model.ReplyChannelOf(session); !channel.CanReply() {
		return nil, nil, fmt.Errorf("%w: %s", model.ErrReplyUnsupported, channel.Hint)
	}
	messageText, err := readMessageText(ctx, impl.MessageRepo, item)
	if err != nil {
		return nil, nil, err
	}
	receipt, err := impl.SessionController.Reply(ctx, session.HeadlessID, model.BuildReplyPrompt(item.Headline(messageText), text))
	if err != nil {
		return nil, nil, err
	}
	item, err = impl.SetStatus(ctx, sessionID, messageID, model.DecisionItemHandled)
	if err != nil {
		return nil, receipt, fmt.Errorf("botmux took the reply as turn %s, but marking the item handled failed: %w", receipt.TriggerID, err)
	}
	return item, receipt, nil
}

func (impl *DecisionItemServiceImpl) Escalate(ctx context.Context, item *model.DecisionItem) (*model.DecisionItem, error) {
	impl.mu.Lock()
	defer impl.mu.Unlock()
	stored, err := impl.DecisionItemRepo.Get(ctx, item.SessionID, item.MessageID)
	switch {
	case errors.Is(err, model.ErrNotFound):
		stored = item
	case err != nil:
		return nil, err
	default:
		stored.Needs, stored.Urgent = item.Needs, stored.Urgent || item.Urgent
		stored.SetSummary(item.Summary)
	}
	if err := impl.DecisionItemRepo.Save(ctx, []*model.DecisionItem{stored}); err != nil {
		return nil, err
	}
	publish(impl.Events, model.NewEvent(model.EventQueueUpdated))
	return stored, nil
}

func (impl *DecisionItemServiceImpl) SettleByKowalski(ctx context.Context, sessionID, messageID string) error {
	impl.mu.Lock()
	defer impl.mu.Unlock()
	item, err := impl.DecisionItemRepo.Get(ctx, sessionID, messageID)
	if errors.Is(err, model.ErrNotFound) {
		return nil
	}
	if err != nil || !item.IsPending() {
		return err
	}
	if err := item.SetStatusByUser(model.DecisionItemHandled); err != nil {
		return err
	}
	if err := impl.DecisionItemRepo.Save(ctx, []*model.DecisionItem{item}); err != nil {
		return err
	}
	publish(impl.Events, model.NewEvent(model.EventQueueUpdated))
	return nil
}

func (impl *DecisionItemServiceImpl) RecordUrgentSent(ctx context.Context, sessionID, messageID string) error {
	return impl.recordUrgentMessageSent(ctx, &model.DecisionItem{SessionID: sessionID, MessageID: messageID})
}

func (impl *DecisionItemServiceImpl) openTask(ctx context.Context, sessionID string) (*model.ManagedThread, bool, error) {
	if impl.Tasks == nil {
		return nil, false, nil
	}
	thread, err := impl.Tasks.FindOpenBySession(ctx, sessionID)
	if errors.Is(err, model.ErrNotFound) {
		return nil, false, nil
	}
	return thread, err == nil, err
}

// replyInThread posts the user's reply in the task's thread through Kowalski, which ends the rounds Kowalski answered
// alone and takes the task back to work, then marks the item handled.
func (impl *DecisionItemServiceImpl) replyInThread(ctx context.Context, item *model.DecisionItem, thread *model.ManagedThread, text string) (*model.DecisionItem, *model.ReplyReceipt, error) {
	sent, err := impl.Tasks.Send(ctx, strconv.FormatInt(thread.ID, 10), &model.TaskSend{Kind: model.SendUserReply, Text: text})
	if err != nil {
		return nil, nil, err
	}
	receipt := &model.ReplyReceipt{SessionID: item.SessionID, TaskID: sent.Thread.ID, ThreadMessageID: sent.MessageID}
	item, err = impl.SetStatus(ctx, item.SessionID, item.MessageID, model.DecisionItemHandled)
	if err != nil {
		return nil, receipt, fmt.Errorf("Kowalski posted the reply as message %s in the thread of task %d, but marking the item handled failed: %w", sent.MessageID, sent.Thread.ID, err)
	}
	return item, receipt, nil
}

func (impl *DecisionItemServiceImpl) CloseSessionItems(ctx context.Context, sessionID string) (int, error) {
	return impl.settleSessionItems(ctx, sessionID, model.DecisionItemClosed)
}

func (impl *DecisionItemServiceImpl) HandleSessionItems(ctx context.Context, sessionID string) (int, error) {
	return impl.settleSessionItems(ctx, sessionID, model.DecisionItemHandled)
}

// settleSessionItems takes the pending items of the session off the queue with the status, handled or closed.
func (impl *DecisionItemServiceImpl) settleSessionItems(ctx context.Context, sessionID, status string) (int, error) {
	impl.mu.Lock()
	defer impl.mu.Unlock()
	pendingItems, err := impl.DecisionItemRepo.ListByStatus(ctx, model.DecisionItemPending)
	if err != nil {
		return 0, err
	}
	items := xslices.Filter(pendingItems, func(item *model.DecisionItem) bool { return item.SessionID == sessionID })
	if len(items) == 0 {
		return 0, nil
	}
	for _, item := range items {
		if err := item.SetStatusByUser(status); err != nil {
			return 0, err
		}
	}
	if err := impl.DecisionItemRepo.Save(ctx, items); err != nil {
		return 0, err
	}
	publish(impl.Events, model.NewEvent(model.EventQueueUpdated))
	return len(items), nil
}

// readMessageText returns the text of the item's message, empty when sync has not stored it.
func readMessageText(ctx context.Context, messageRepo repo.MessageRepo, item *model.DecisionItem) (string, error) {
	message, err := messageRepo.GetSessionMessage(ctx, item.SessionID, item.MessageID)
	if errors.Is(err, model.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return message.Text, nil
}

func readSessionTitle(ctx context.Context, messageRepo repo.MessageRepo, sessionID string) (string, error) {
	cursor, err := messageRepo.GetCursor(ctx, sessionID)
	if errors.Is(err, model.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return cursor.Title, nil
}
