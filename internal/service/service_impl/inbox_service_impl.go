package service_impl

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

type InboxServiceImpl struct {
	InboxRepo         repo.InboxRepo
	HookSessionReader HookSessionReader
	SendCommandReader SendCommandReader
}

func (impl *InboxServiceImpl) RecordReceived(ctx context.Context, message *model.ReceivedMessage) error {
	return impl.InboxRepo.AddReceived(ctx, message)
}

func (impl *InboxServiceImpl) RecordSent(ctx context.Context, call *model.ShellCall) (int, error) {
	session := impl.HookSessionReader.Read()
	if !session.ManagedByKowalski() {
		return 0, nil
	}
	messages := impl.SendCommandReader.ListSentMessages(call)
	if err := impl.InboxRepo.AddSent(ctx, session.BotmuxSessionID, messages); err != nil {
		return 0, err
	}
	return len(messages), nil
}
