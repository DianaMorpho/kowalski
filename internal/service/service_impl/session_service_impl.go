package service_impl

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

type SessionServiceImpl struct {
	SessionLister    SessionLister
	MessageRepo      repo.MessageRepo
	DirectionRepo    repo.DirectionRepo
	DecisionItemRepo repo.DecisionItemRepo
}

func (impl *SessionServiceImpl) Bots(ctx context.Context) ([]*model.Bot, error) {
	sessions, _, err := impl.SessionLister.List(ctx)
	if err != nil {
		return nil, err
	}
	return model.ListBots(sessions), nil
}

func (impl *SessionServiceImpl) Board(ctx context.Context) (*model.SessionBoard, error) {
	known, err := impl.MessageRepo.ListKnownSessions(ctx)
	if err != nil {
		return nil, err
	}
	directions, err := impl.DirectionRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	pendingItems, err := impl.DecisionItemRepo.ListByStatus(ctx, model.DecisionItemPending)
	if err != nil {
		return nil, err
	}
	sessions, unreachableBotAppIDs, sessionsErr := impl.SessionLister.List(ctx)
	return model.NewSessionBoard(&model.SessionBoardSources{
		Sessions:             sessions,
		UnreachableBotAppIDs: unreachableBotAppIDs,
		SessionsErr:          sessionsErr,
		Known:                known,
		Directions:           directions,
		PendingItems:         pendingItems,
	}), nil
}

func (impl *SessionServiceImpl) Messages(ctx context.Context, window *model.MessageWindow) (*model.SessionMessages, error) {
	messages, err := impl.MessageRepo.ListMessageWindow(ctx, window)
	if err != nil {
		return nil, err
	}
	title, err := readSessionTitle(ctx, impl.MessageRepo, window.SessionID)
	if err != nil {
		return nil, err
	}
	return &model.SessionMessages{SessionID: window.SessionID, Title: title, TargetID: window.AroundMessageID, Messages: messages}, nil
}
