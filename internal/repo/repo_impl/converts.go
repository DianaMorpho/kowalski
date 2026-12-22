package repo_impl

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

func DirectionDO(direction *model.Direction) *dal.Direction {
	return &dal.Direction{
		ID:                    direction.ID,
		Name:                  direction.Name,
		Description:           direction.Description,
		NotesFile:             direction.NotesFile,
		NotesCoveredUntil:     direction.NotesCoveredUntil.At,
		NotesCoveredSessionID: direction.NotesCoveredUntil.SessionID,
		NotesCoveredMessageID: direction.NotesCoveredUntil.MessageID,
		ExternalRef:           string(direction.ExternalRef),
		GmtCreated:            direction.CreatedAt,
		GmtModified:           direction.UpdatedAt,
	}
}

func Direction(data *dal.Direction, sessions []*dal.DirectionSession) *model.Direction {
	sessionIDs := xslices.Map(sessions, func(session *dal.DirectionSession) string { return session.SessionID })
	return &model.Direction{
		ID:          data.ID,
		Name:        data.Name,
		Description: data.Description,
		SessionIDs:  sessionIDs,
		NotesFile:   data.NotesFile,
		NotesCoveredUntil: model.MessagePosition{
			At:        data.NotesCoveredUntil,
			SessionID: data.NotesCoveredSessionID,
			MessageID: data.NotesCoveredMessageID,
		},
		ExternalRef: model.ExternalRef(data.ExternalRef),
		CreatedAt:   data.GmtCreated,
		UpdatedAt:   data.GmtModified,
	}
}

func DirectionSessionDOs(direction *model.Direction) []*dal.DirectionSession {
	return xslices.Map(direction.SessionIDs, func(id string) *dal.DirectionSession {
		return &dal.DirectionSession{DirectionID: direction.ID, SessionID: id}
	})
}

func Directions(list []*dal.Direction, sessions []*dal.DirectionSession) []*model.Direction {
	sessionMap := xslices.GroupBy(sessions, func(session *dal.DirectionSession) int64 { return session.DirectionID })
	return xslices.Map(list, func(data *dal.Direction) *model.Direction { return Direction(data, sessionMap[data.ID]) })
}

func TranscriptCursorDO(cursor *model.TranscriptCursor) *dal.TranscriptCursor {
	return &dal.TranscriptCursor{
		SessionID:   cursor.SessionID,
		Offset:      cursor.Offset,
		InboxOffset: cursor.InboxOffset,
		Title:       cursor.Title,
		FinalSynced: cursor.FinalSynced,
		GmtModified: cursor.UpdatedAt,
	}
}

func KnownSession(data *dal.TranscriptCursor) *model.KnownSession {
	return &model.KnownSession{ID: data.SessionID, Title: data.Title, SyncedAt: data.GmtModified}
}

func TranscriptCursor(data *dal.TranscriptCursor) *model.TranscriptCursor {
	return &model.TranscriptCursor{
		SessionID:   data.SessionID,
		Offset:      data.Offset,
		InboxOffset: data.InboxOffset,
		Title:       data.Title,
		FinalSynced: data.FinalSynced,
		UpdatedAt:   data.GmtModified,
	}
}

func ReceivedMessageDO(message *model.ReceivedMessage) *dal.InboxMessage {
	return &dal.InboxMessage{
		Kind:         dal.InboxReceived,
		MessageID:    message.ID,
		SessionID:    message.SessionID,
		OpensSession: message.OpensSession,
		Sender:       message.Sender,
		SenderOpenID: message.SenderOpenID,
		SenderType:   message.SenderType,
		SentAt:       message.At.UTC(),
		Text:         message.Text,
	}
}

func SentMessageDO(sessionID string, message *model.SessionMessage) *dal.InboxMessage {
	return &dal.InboxMessage{
		Kind:              dal.InboxSent,
		MessageID:         message.ID,
		SessionID:         sessionID,
		Sender:            model.SenderSession,
		SentAt:            message.At.UTC(),
		Text:              message.Text,
		ExternalMessageID: message.ExternalMessageID,
		MentionOpenIDs:    message.MentionOpenIDs,
		MentionBack:       message.MentionBack,
		ResponseKind:      message.ResponseKind,
		ContentFile:       message.ContentFile,
		Needs:             message.Needs,
		RaisedHand:        message.RaisedHand,
	}
}

// ReceivedTranscript turns the received lines of an inbox into the messages of the session and leaves out recorded sends;
// a received line with no sender predates senders and came from a person.
func ReceivedTranscript(list []*dal.InboxMessage, sessionID string) *model.Transcript {
	transcript := &model.Transcript{
		HumanMessages:        []*model.HumanMessage{},
		BotMessages:          []*model.BotMessage{},
		SessionMessages:      []*model.SessionMessage{},
		SystemMessages:       []*model.Message{},
		ExternalMessageIDMap: map[string]string{},
	}
	for _, data := range xslices.Reject(list, (*dal.InboxMessage).IsSent) {
		message := model.Message{SessionID: sessionID, ID: data.MessageID, At: data.SentAt.UTC(), Text: data.Text, ExternalMessageID: data.MessageID}
		if data.Sender == model.SenderBot {
			message.Sender = model.SenderBot
			transcript.BotMessages = append(transcript.BotMessages, &model.BotMessage{Message: message, SenderOpenID: data.SenderOpenID})
			continue
		}
		message.Sender = model.SenderHuman
		transcript.HumanMessages = append(transcript.HumanMessages, &model.HumanMessage{Message: message, SenderOpenID: data.SenderOpenID})
	}
	return transcript
}

func RecordedSend(data *dal.InboxMessage, sessionID string) *model.SessionMessage {
	return &model.SessionMessage{
		Message:        model.Message{SessionID: sessionID, ID: data.MessageID, Sender: model.SenderSession, At: data.SentAt.UTC(), Text: data.Text, ExternalMessageID: data.ExternalMessageID},
		MentionOpenIDs: data.MentionOpenIDs,
		MentionBack:    data.MentionBack,
		ResponseKind:   data.ResponseKind,
		ContentFile:    data.ContentFile,
		Needs:          data.Needs,
		RaisedHand:     data.RaisedHand,
	}
}

func HumanMessageDO(message *model.HumanMessage) *dal.Message {
	return &dal.Message{
		SessionID:         message.SessionID,
		MessageID:         message.ID,
		Sender:            model.SenderHuman,
		SentAt:            message.At.UTC(),
		Text:              message.Text,
		SenderOpenID:      message.SenderOpenID,
		MentionOpenIDs:    []string{},
		ExternalMessageID: message.ExternalMessageID,
	}
}

func BotMessageDO(message *model.BotMessage) *dal.Message {
	return &dal.Message{
		SessionID:         message.SessionID,
		MessageID:         message.ID,
		Sender:            model.SenderBot,
		SentAt:            message.At.UTC(),
		Text:              message.Text,
		SenderOpenID:      message.SenderOpenID,
		MentionOpenIDs:    []string{},
		ExternalMessageID: message.ExternalMessageID,
	}
}

func SystemMessageDO(message *model.Message) *dal.Message {
	return &dal.Message{
		SessionID:      message.SessionID,
		MessageID:      message.ID,
		Sender:         dal.SystemSender,
		SentAt:         message.At.UTC(),
		Text:           message.Text,
		MentionOpenIDs: []string{},
	}
}

func SessionMessageDO(message *model.SessionMessage) *dal.Message {
	return &dal.Message{
		SessionID:         message.SessionID,
		MessageID:         message.ID,
		Sender:            model.SenderSession,
		SentAt:            message.At.UTC(),
		Text:              message.Text,
		MentionOpenIDs:    append([]string{}, message.MentionOpenIDs...),
		MentionBack:       message.MentionBack,
		ResponseKind:      message.ResponseKind,
		ContentFile:       message.ContentFile,
		ExternalMessageID: message.ExternalMessageID,
		Needs:             message.Needs,
		RaisedHand:        message.RaisedHand,
	}
}

func Message(data *dal.Message) *model.Message {
	return &model.Message{
		SessionID:         data.SessionID,
		ID:                data.MessageID,
		Sender:            data.Sender,
		At:                data.SentAt,
		Text:              data.Text,
		ExternalMessageID: data.ExternalMessageID,
	}
}

func HumanMessage(data *dal.Message) *model.HumanMessage {
	return &model.HumanMessage{Message: *Message(data), SenderOpenID: data.SenderOpenID}
}

func SessionMessage(data *dal.Message) *model.SessionMessage {
	return &model.SessionMessage{
		Message:        *Message(data),
		MentionOpenIDs: data.MentionOpenIDs,
		MentionBack:    data.MentionBack,
		ResponseKind:   data.ResponseKind,
		ContentFile:    data.ContentFile,
		Needs:          data.Needs,
		RaisedHand:     data.RaisedHand,
	}
}

func GradeDO(grade *model.Grade) *dal.Grade {
	return &dal.Grade{
		SessionID:  grade.SessionID,
		MessageID:  grade.MessageID,
		Needs:      grade.Needs,
		Rule:       grade.Rule,
		Reason:     grade.Reason,
		GmtCreated: grade.GradedAt,
	}
}

func DecisionItemDO(item *model.DecisionItem) *dal.DecisionItem {
	return &dal.DecisionItem{
		SessionID:           item.SessionID,
		MessageID:           item.MessageID,
		Needs:               item.Needs,
		MessageAt:           item.MessageAt,
		Status:              item.Status,
		MessageLink:         item.MessageLink,
		SessionLink:         item.SessionLink,
		Urgent:              item.Urgent,
		UrgentMessageSentAt: item.UrgentMessageSentAt,
		ReopenedAt:          item.ReopenedAt,
		GmtModified:         item.UpdatedAt,
	}
}

func DecisionItem(data *dal.DecisionItem, summary *dal.DecisionSummary) *model.DecisionItem {
	item := &model.DecisionItem{
		SessionID:           data.SessionID,
		MessageID:           data.MessageID,
		Needs:               data.Needs,
		MessageAt:           data.MessageAt,
		Status:              data.Status,
		MessageLink:         data.MessageLink,
		SessionLink:         data.SessionLink,
		Urgent:              data.Urgent,
		UrgentMessageSentAt: data.UrgentMessageSentAt,
		ReopenedAt:          data.ReopenedAt,
		UpdatedAt:           data.GmtModified,
	}
	if summary != nil {
		item.Summary = DecisionSummary(summary)
	}
	return item
}

func GradedMessage(data *dal.GradedMessage) *model.GradedMessage {
	return &model.GradedMessage{Message: SessionMessage(&data.Message), Needs: data.GradeNeeds}
}

func DecisionSummaryDO(summary *model.DecisionSummary) *dal.DecisionSummary {
	options := xslices.Map(summary.Options, func(option model.DecisionOption) dal.DecisionOption {
		return dal.DecisionOption{Key: option.Key, Text: option.Text}
	})
	return &dal.DecisionSummary{
		SessionID:            summary.SessionID,
		MessageID:            summary.MessageID,
		AwayMs:               summary.Away.Milliseconds(),
		Title:                summary.Title,
		Background:           summary.Background,
		Stuck:                summary.Stuck,
		Ask:                  summary.Ask,
		Options:              options,
		Recommendation:       summary.Recommendation,
		RecommendationReason: summary.RecommendationReason,
		GmtCreated:           summary.CreatedAt,
	}
}

func DecisionSummary(data *dal.DecisionSummary) *model.DecisionSummary {
	return &model.DecisionSummary{
		SessionID: data.SessionID,
		MessageID: data.MessageID,
		Away:      time.Duration(data.AwayMs) * time.Millisecond,
		DecisionSummaryContent: model.DecisionSummaryContent{
			Title:      data.Title,
			Background: data.Background,
			Stuck:      data.Stuck,
			Ask:        data.Ask,
			Options: xslices.Map(data.Options, func(option dal.DecisionOption) model.DecisionOption {
				return model.DecisionOption{Key: option.Key, Text: option.Text}
			}),
			Recommendation:       data.Recommendation,
			RecommendationReason: data.RecommendationReason,
		},
		CreatedAt: data.GmtCreated,
	}
}

func ClassifyCursorDO(cursor *model.ClassifyCursor) *dal.ClassifyCursor {
	return &dal.ClassifyCursor{
		SessionID:          cursor.SessionID,
		SeenUntilAt:        cursor.SeenUntil.At.UTC(),
		SeenUntilMessageID: cursor.SeenUntil.MessageID,
		GmtModified:        cursor.TriedAt.UTC(),
	}
}

func ClassifyCursor(data *dal.ClassifyCursor) *model.ClassifyCursor {
	return &model.ClassifyCursor{
		SessionID: data.SessionID,
		SeenUntil: model.MessagePosition{At: data.SeenUntilAt.UTC(), SessionID: data.SessionID, MessageID: data.SeenUntilMessageID},
		TriedAt:   data.GmtModified.UTC(),
	}
}

func Config(data *dal.Config) (*model.Config, error) {
	config := &model.Config{
		UserOpenID:          data.UserOpenID,
		UrgentBotAppID:      data.UrgentBotAppID,
		UrgentBotmuxNotify:  data.UrgentBotmuxNotify,
		LLMCLI:              data.LLMCLI,
		LLMBin:              data.LLMBin,
		LLMModel:            data.LLMModel,
		LLMBaseURL:          data.LLMBaseURL,
		LLMAPIKeyEnv:        data.LLMAPIKeyEnv,
		NotesDir:            data.NotesDir,
		ObsidianVault:       data.ObsidianVault,
		DashboardPort:       data.DashboardPort,
		KowalskiBotAppID:    data.KowalskiBotAppID,
		WorkChatID:          data.WorkChatID,
		BotProfiles:         mapOrNil(data.BotProfiles, BotProfile),
		KowalskiUserOpenID:  data.KowalskiUserOpenID,
		TriageMaxAutoRounds: data.TriageMaxAutoRounds,
		MessageLinkCmd:      data.MessageLinkCmd,
		MonthlyBudgetUSD:    data.MonthlyBudgetUSD,
		NodeListen:          data.NodeListen,
		WorklogSourceCmd:    data.WorklogSourceCmd,
		WorklogSyncCmd:      data.WorklogSyncCmd,
		BackendSwitchCmd:    data.BackendSwitchCmd,
	}
	if data.NotesInterval != "" {
		interval, err := time.ParseDuration(data.NotesInterval)
		if err != nil {
			return nil, fmt.Errorf("notes_interval: %w", err)
		}
		config.NotesInterval = interval
	}
	if data.RecycleDelay != "" {
		delay, err := time.ParseDuration(data.RecycleDelay)
		if err != nil {
			return nil, fmt.Errorf("recycle_delay: %w", err)
		}
		config.RecycleDelay = delay
	}
	if data.TriageHumanQuietWindow != "" {
		window, err := time.ParseDuration(data.TriageHumanQuietWindow)
		if err != nil {
			return nil, fmt.Errorf("triage_human_quiet_window: %w", err)
		}
		config.TriageHumanQuietWindow = window
	}
	return config, nil
}

func ConfigDO(config *model.Config) *dal.Config {
	data := &dal.Config{
		UserOpenID:          config.UserOpenID,
		UrgentBotAppID:      config.UrgentBotAppID,
		UrgentBotmuxNotify:  config.UrgentBotmuxNotify,
		LLMCLI:              config.LLMCLI,
		LLMBin:              config.LLMBin,
		LLMModel:            config.LLMModel,
		LLMBaseURL:          config.LLMBaseURL,
		LLMAPIKeyEnv:        config.LLMAPIKeyEnv,
		NotesDir:            config.NotesDir,
		ObsidianVault:       config.ObsidianVault,
		DashboardPort:       config.DashboardPort,
		KowalskiBotAppID:    config.KowalskiBotAppID,
		WorkChatID:          config.WorkChatID,
		BotProfiles:         mapOrNil(config.BotProfiles, BotProfileDO),
		KowalskiUserOpenID:  config.KowalskiUserOpenID,
		TriageMaxAutoRounds: config.TriageMaxAutoRounds,
		MessageLinkCmd:      config.MessageLinkCmd,
		MonthlyBudgetUSD:    config.MonthlyBudgetUSD,
		NodeListen:          config.NodeListen,
		WorklogSourceCmd:    config.WorklogSourceCmd,
		WorklogSyncCmd:      config.WorklogSyncCmd,
		BackendSwitchCmd:    config.BackendSwitchCmd,
	}
	if config.NotesInterval != 0 {
		data.NotesInterval = config.NotesInterval.String()
	}
	if config.RecycleDelay != 0 {
		data.RecycleDelay = config.RecycleDelay.String()
	}
	if config.TriageHumanQuietWindow != 0 {
		data.TriageHumanQuietWindow = config.TriageHumanQuietWindow.String()
	}
	return data
}

// mapOrNil keeps a config without bot profiles equal to one an older kow read.
func mapOrNil[F, T any](list []F, convert func(F) T) []T {
	if len(list) == 0 {
		return nil
	}
	return xslices.Map(list, convert)
}

func BotProfile(data *dal.BotProfile) *model.BotProfile {
	return &model.BotProfile{
		BotAppID:          strings.TrimSpace(data.BotAppID),
		Name:              strings.TrimSpace(data.Name),
		OpenID:            strings.TrimSpace(data.OpenID),
		Harness:           strings.TrimSpace(data.Harness),
		Provider:          strings.TrimSpace(data.Provider),
		Strengths:         slices.Clone(data.Strengths),
		Description:       strings.TrimSpace(data.Description),
		DefaultWorkingDir: strings.TrimSpace(data.DefaultWorkingDir),
		SkipGrant:         data.SkipGrant,
	}
}

func BotProfileDO(profile *model.BotProfile) *dal.BotProfile {
	return &dal.BotProfile{
		BotAppID:          profile.BotAppID,
		Name:              profile.Name,
		OpenID:            profile.OpenID,
		Harness:           profile.Harness,
		Provider:          profile.Provider,
		Strengths:         slices.Clone(profile.Strengths),
		Description:       profile.Description,
		DefaultWorkingDir: profile.DefaultWorkingDir,
		SkipGrant:         profile.SkipGrant,
	}
}

func ManagedThread(data *dal.ManagedThread) *model.ManagedThread {
	return &model.ManagedThread{
		ID:                  data.ID,
		DirectionID:         data.DirectionID,
		ChatID:              data.ChatID,
		ThreadRootID:        data.ThreadRootID,
		ThreadID:            data.ThreadID,
		ThreadLink:          data.ThreadLink,
		SessionID:           data.SessionID,
		WorkerBotAppID:      data.WorkerBotAppID,
		WorkerBotName:       data.WorkerBotName,
		TaskTitle:           data.TaskTitle,
		TaskGoal:            data.TaskGoal,
		ExternalRef:         model.ExternalRef(data.ExternalRef),
		Status:              model.ManagedThreadStatus(data.Status),
		AutoRoundCount:      data.AutoRoundCount,
		LastTriageMessageID: data.LastTriageMessageID,
		CompletedAt:         fromNullableTime(data.CompletedAt),
		ClosedAt:            fromNullableTime(data.ClosedAt),
		CloseReason:         data.CloseReason,
		CreatedAt:           data.GmtCreated,
		UpdatedAt:           data.GmtModified,
	}
}

func ManagedThreadDO(thread *model.ManagedThread) *dal.ManagedThread {
	return &dal.ManagedThread{
		ID:                  thread.ID,
		DirectionID:         thread.DirectionID,
		ChatID:              thread.ChatID,
		ThreadRootID:        thread.ThreadRootID,
		ThreadID:            thread.ThreadID,
		ThreadLink:          thread.ThreadLink,
		SessionID:           thread.SessionID,
		WorkerBotAppID:      thread.WorkerBotAppID,
		WorkerBotName:       thread.WorkerBotName,
		TaskTitle:           thread.TaskTitle,
		TaskGoal:            thread.TaskGoal,
		ExternalRef:         string(thread.ExternalRef),
		Status:              string(thread.Status),
		AutoRoundCount:      thread.AutoRoundCount,
		LastTriageMessageID: thread.LastTriageMessageID,
		CompletedAt:         toNullableTime(thread.CompletedAt),
		ClosedAt:            toNullableTime(thread.ClosedAt),
		CloseReason:         thread.CloseReason,
		GmtCreated:          thread.CreatedAt.UTC(),
		GmtModified:         thread.UpdatedAt.UTC(),
	}
}

func fromNullableTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func toNullableTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	utc := t.UTC()
	return &utc
}

func HomeCounts(data *dal.HomeCounts) *model.HomeCounts {
	return &model.HomeCounts{
		Directions:             data.Directions,
		DirectionsWithoutNotes: data.DirectionsWithoutNotes,
		Sessions:               data.Sessions,
		Messages:               data.Messages,
		PendingItems:           data.PendingItems,
		DoneItems:              data.DoneItems,
	}
}
