package repo_impl

import (
	"slices"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

func TriageEventDO(event *model.TriageEvent) *dal.TriageEvent {
	return &dal.TriageEvent{
		ThreadID:    event.ThreadID,
		SessionID:   event.SessionID,
		DirectionID: event.DirectionID,
		MessageID:   event.MessageID,
		Decision:    string(event.Decision),
		UserAction:  event.UserAction,
		Urgent:      event.Urgent,
		Forced:      event.Forced,
		CreatedAt:   event.CreatedAt.UTC(),
	}
}

func TriageEvent(data *dal.TriageEvent) *model.TriageEvent {
	return &model.TriageEvent{
		ThreadID:    data.ThreadID,
		SessionID:   data.SessionID,
		DirectionID: data.DirectionID,
		MessageID:   data.MessageID,
		Decision:    model.TriageDecision(data.Decision),
		UserAction:  data.UserAction,
		Urgent:      data.Urgent,
		Forced:      data.Forced,
		CreatedAt:   data.CreatedAt.UTC(),
	}
}

func RouteEventDO(event *model.RouteEvent) *dal.RouteEvent {
	return &dal.RouteEvent{
		DirectionID: event.DirectionID,
		Action:      string(event.Action),
		TaskID:      event.TaskID,
		BotName:     event.BotName,
		CacheWarm:   event.CacheWarm,
		CreatedAt:   event.CreatedAt.UTC(),
	}
}

func RouteEvent(data *dal.RouteEvent) *model.RouteEvent {
	return &model.RouteEvent{
		DirectionID: data.DirectionID,
		Action:      model.RouteAction(data.Action),
		TaskID:      data.TaskID,
		BotName:     data.BotName,
		CacheWarm:   data.CacheWarm,
		CreatedAt:   data.CreatedAt.UTC(),
	}
}

func WorkMessage(data *dal.WorkMessage) *model.WorkMessage {
	sender := data.Sender
	if sender == dal.SystemSender {
		sender = model.SenderSystem
	}
	return &model.WorkMessage{
		ID:     data.MessageID,
		Sender: sender,
		At:     data.SentAt.UTC(),
		Final:  sender == model.SenderSession && slices.Contains(model.FinalResponseKinds(), data.ResponseKind),
		Text:   data.Text,
	}
}

func DecisionItemDigest(data *dal.DecisionDigest) *model.DecisionItemDigest {
	return &model.DecisionItemDigest{
		Status:     data.Status,
		Urgent:     data.Urgent,
		UrgentSent: data.UrgentMessageSentAt != nil && !data.UrgentMessageSentAt.IsZero(),
		Summarized: data.Summarized,
	}
}
