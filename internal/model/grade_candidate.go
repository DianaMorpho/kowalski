package model

import (
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	GradeRuleLLM = "llm"

	LLMGradeBatchSize            = 20
	gradeTextMaxLetters          = 1500
	gradePreviousHumanMaxLetters = 300
)

type GradeCandidate struct {
	Message          *SessionMessage
	SessionTitle     string
	PreviousHuman    *HumanMessage
	PreviousReceived *Message
	OpenIDs          *KnownOpenIDs
}

func (c *GradeCandidate) Facts() GradeFacts {
	return GradeFacts{
		Needs:              c.Message.Needs,
		ResponseKind:       c.Message.ResponseKind,
		MentionsUser:       c.MentionsUser(),
		MentionsOnlyBots:   c.MentionsOnlyBots(),
		AgentCollaboration: c.InAgentCollaboration(),
		RaisedHand:         c.Message.RaisedHand,
	}
}

// InAgentCollaboration says whether every message the session received before this one came from a bot: another bot
// started the session for its own work, and the user has not written in it. A private chat receives no bot messages.
func (c *GradeCandidate) InAgentCollaboration() bool {
	return c.PreviousHuman == nil && c.PreviousReceived != nil
}

// MentionsUser counts a mention back as the user's unless a bot sent the message the session received last.
func (c *GradeCandidate) MentionsUser() bool {
	return (c.Message.MentionBack && !c.repliesToBot()) || slices.ContainsFunc(c.Message.MentionOpenIDs, c.OpenIDs.IsUser)
}

func (c *GradeCandidate) MentionsOnlyBots() bool {
	if c.Message.MentionBack && !c.repliesToBot() {
		return false
	}
	return (c.Message.MentionBack || len(c.Message.MentionOpenIDs) > 0) && xslices.All(c.Message.MentionOpenIDs, c.OpenIDs.IsBot)
}

func (c *GradeCandidate) repliesToBot() bool {
	return c.PreviousReceived != nil && c.PreviousReceived.Sender == SenderBot
}

func (c *GradeCandidate) Text() string {
	return TruncateText(c.Message.Text, gradeTextMaxLetters)
}

func (c *GradeCandidate) PreviousHumanText() string {
	if c.PreviousHuman == nil {
		return ""
	}
	return TruncateText(c.PreviousHuman.Text, gradePreviousHumanMaxLetters)
}

func (c *GradeCandidate) Grade(needs, reason string) (*Grade, error) {
	if !IsNeeds(needs) {
		return nil, ErrUnknownNeeds
	}
	return &Grade{
		SessionID: c.Message.SessionID,
		MessageID: c.Message.ID,
		Needs:     needs,
		Rule:      GradeRuleLLM,
		Reason:    reason,
		GradedAt:  time.Now(),
	}, nil
}
