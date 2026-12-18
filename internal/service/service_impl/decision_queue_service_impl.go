package service_impl

import (
	"context"
	"slices"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

type DecisionQueueServiceImpl struct {
	DecisionItemRepo repo.DecisionItemRepo
	MessageRepo      repo.MessageRepo
	DirectionRepo    repo.DirectionRepo
	SessionLister    SessionLister
	// ManagedThreadRepo tells the sessions that run an open task, which the dashboard answers through Kowalski; nil
	// treats every session as one the user runs.
	ManagedThreadRepo repo.ManagedThreadRepo
	// ObsidianVault is the name Obsidian knows the notes vault by.
	ObsidianVault string
}

func (impl *DecisionQueueServiceImpl) List(ctx context.Context, query *model.QueueQuery) (*model.DecisionQueue, error) {
	var items []*model.DecisionItem
	for _, status := range query.Statuses {
		list, err := impl.DecisionItemRepo.ListByStatus(ctx, status)
		if err != nil {
			return nil, err
		}
		items = append(items, list...)
	}
	slices.SortStableFunc(items, func(a, b *model.DecisionItem) int { return b.MessageAt.Compare(a.MessageAt) })
	directions, err := impl.DirectionRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	directionMap := map[string]*model.Direction{}
	for _, direction := range directions {
		for _, id := range direction.SessionIDs {
			directionMap[id] = direction
		}
	}
	taskMap, err := impl.openTasksBySession(ctx)
	if err != nil {
		return nil, err
	}
	sessions, _, sessionsErr := impl.SessionLister.List(ctx)
	sessionMap := xslices.ToMap(sessions, func(session *model.Session) (string, *model.Session) { return session.ID, session })
	titleMap := map[string]string{}
	entries := make([]*model.QueueEntry, 0, len(items))
	for _, item := range items {
		text, err := readMessageText(ctx, impl.MessageRepo, item)
		if err != nil {
			return nil, err
		}
		title, found := titleMap[item.SessionID]
		if !found {
			if title, err = readSessionTitle(ctx, impl.MessageRepo, item.SessionID); err != nil {
				return nil, err
			}
			titleMap[item.SessionID] = title
		}
		entry := &model.QueueEntry{
			Item:         item,
			MessageText:  text,
			SessionTitle: title,
			Session:      sessionMap[item.SessionID],
			Direction:    directionMap[item.SessionID],
			Task:         taskMap[item.SessionID],
		}
		if entry.Direction != nil {
			entry.ObsidianURL = model.ObsidianNoteURL(impl.ObsidianVault, entry.Direction.NotesFile)
		}
		entries = append(entries, entry)
	}
	queue := model.NewDecisionQueue(entries, query)
	queue.SessionsErr = sessionsErr
	return queue, nil
}

func (impl *DecisionQueueServiceImpl) openTasksBySession(ctx context.Context) (map[string]*model.ManagedThread, error) {
	if impl.ManagedThreadRepo == nil {
		return map[string]*model.ManagedThread{}, nil
	}
	threads, err := impl.ManagedThreadRepo.List(ctx, &model.ManagedThreadQuery{Statuses: model.OpenManagedThreadStatuses()})
	if err != nil {
		return nil, err
	}
	claimed := xslices.Filter(threads, func(thread *model.ManagedThread) bool { return thread.SessionID != "" })
	return xslices.ToMap(claimed, func(thread *model.ManagedThread) (string, *model.ManagedThread) { return thread.SessionID, thread }), nil
}
