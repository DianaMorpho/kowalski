package model

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

func newTestOpenIDs() *model.KnownOpenIDs {
	return &model.KnownOpenIDs{UserOpenIDs: []string{"ou_user_in_app1", "ou_user_in_app2"}, BotOpenIDs: []string{"ou_bot1", "ou_bot2"}}
}

func newMentionCandidate(mentionBack bool, previousSender string, mentionOpenIDs ...string) *model.GradeCandidate {
	candidate := &model.GradeCandidate{
		Message: &model.SessionMessage{MentionBack: mentionBack, MentionOpenIDs: mentionOpenIDs},
		OpenIDs: newTestOpenIDs(),
	}
	if previousSender != "" {
		candidate.PreviousReceived = &model.Message{Sender: previousSender}
	}
	return candidate
}

// TestGradeCandidateMentionsUser covers:
// - when the message mentions back a human or mentions the user, returns true
// - when the message mentions the user by the open id another bot app gives the user, returns true
// - when the message mentions back with no received message before it, returns true
// - when the message mentions back a bot, returns false
// - when the message mentions someone else, returns false
func TestGradeCandidateMentionsUser(t *testing.T) {
	t.Run("when the message mentions back a human or mentions the user, returns true", func(t *testing.T) {
		assert.True(t, newMentionCandidate(true, model.SenderHuman).MentionsUser())
		assert.True(t, newMentionCandidate(false, "", "ou_user_in_app1").MentionsUser())
	})
	t.Run("when the message mentions the user by the open id another bot app gives the user, returns true", func(t *testing.T) {
		assert.True(t, newMentionCandidate(false, "", "ou_user_in_app2").MentionsUser())
	})
	t.Run("when the message mentions back with no received message before it, returns true", func(t *testing.T) {
		assert.True(t, newMentionCandidate(true, "").MentionsUser())
	})
	t.Run("when the message mentions back a bot, returns false", func(t *testing.T) {
		assert.False(t, newMentionCandidate(true, model.SenderBot).MentionsUser())
	})
	t.Run("when the message mentions someone else, returns false", func(t *testing.T) {
		assert.False(t, newMentionCandidate(false, "", "ou_other").MentionsUser())
	})
}

// TestGradeCandidateMentionsOnlyBots covers:
// - when the message mentions only known bots, returns true
// - when the message mentions back and the session last received a bot's message, returns true
// - when the message mentions a bot and the user, returns false
// - when the message mentions a bot and an open id that is not a known bot, returns false
// - when the message mentions back and the session last received a human's message, returns false
// - when the message mentions back with no received message before it, returns false
// - when the message mentions back a bot and also mentions the user, returns false
// - when the message mentions nobody, returns false
func TestGradeCandidateMentionsOnlyBots(t *testing.T) {
	t.Run("when the message mentions only known bots, returns true", func(t *testing.T) {
		assert.True(t, newMentionCandidate(false, model.SenderHuman, "ou_bot1", "ou_bot2").MentionsOnlyBots())
	})
	t.Run("when the message mentions back and the session last received a bot's message, returns true", func(t *testing.T) {
		assert.True(t, newMentionCandidate(true, model.SenderBot).MentionsOnlyBots())
	})
	t.Run("when the message mentions a bot and the user, returns false", func(t *testing.T) {
		assert.False(t, newMentionCandidate(false, "", "ou_bot1", "ou_user_in_app2").MentionsOnlyBots())
	})
	t.Run("when the message mentions a bot and an open id that is not a known bot, returns false", func(t *testing.T) {
		assert.False(t, newMentionCandidate(false, "", "ou_bot1", "ou_other").MentionsOnlyBots())
	})
	t.Run("when the message mentions back and the session last received a human's message, returns false", func(t *testing.T) {
		assert.False(t, newMentionCandidate(true, model.SenderHuman).MentionsOnlyBots())
	})
	t.Run("when the message mentions back with no received message before it, returns false", func(t *testing.T) {
		assert.False(t, newMentionCandidate(true, "").MentionsOnlyBots())
	})
	t.Run("when the message mentions back a bot and also mentions the user, returns false", func(t *testing.T) {
		assert.False(t, newMentionCandidate(true, model.SenderBot, "ou_user_in_app1").MentionsOnlyBots())
	})
	t.Run("when the message mentions nobody, returns false", func(t *testing.T) {
		assert.False(t, newMentionCandidate(false, model.SenderBot).MentionsOnlyBots())
	})
}

// TestGradeCandidateFacts covers:
// - when built, carries the declared needs, the response kind, both mention facts, the raised hand and whether the session works for another bot
func TestGradeCandidateFacts(t *testing.T) {
	t.Run("when built, carries the declared needs, the response kind, both mention facts, the raised hand and whether the session works for another bot", func(t *testing.T) {
		candidate := newMentionCandidate(false, model.SenderBot, "ou_bot1")
		candidate.Message.Needs, candidate.Message.ResponseKind, candidate.Message.RaisedHand = model.NeedsOperate, "final", true

		assert.Equal(t, model.GradeFacts{
			Needs: "operate", ResponseKind: "final", MentionsUser: false, MentionsOnlyBots: true, AgentCollaboration: true, RaisedHand: true,
		}, candidate.Facts())
	})
}

// TestGradeCandidateInAgentCollaboration covers:
// - when the session received only bot messages before the message, returns true
// - when the user wrote in the session before the message, returns false
// - when the session received nothing before the message, returns false
func TestGradeCandidateInAgentCollaboration(t *testing.T) {
	human := &model.HumanMessage{Message: model.Message{Sender: model.SenderHuman}}

	t.Run("when the session received only bot messages before the message, returns true", func(t *testing.T) {
		candidate := newMentionCandidate(false, model.SenderBot)

		assert.True(t, candidate.InAgentCollaboration())
	})
	t.Run("when the user wrote in the session before the message, returns false", func(t *testing.T) {
		afterBot, afterHuman := newMentionCandidate(false, model.SenderBot), newMentionCandidate(false, model.SenderHuman)
		afterBot.PreviousHuman, afterHuman.PreviousHuman = human, human

		assert.False(t, afterBot.InAgentCollaboration())
		assert.False(t, afterHuman.InAgentCollaboration())
	})
	t.Run("when the session received nothing before the message, returns false", func(t *testing.T) {
		assert.False(t, newMentionCandidate(false, "").InAgentCollaboration())
	})
}

// TestGradeCandidateText covers:
// - when the text is longer than 1500 characters, truncates it
func TestGradeCandidateText(t *testing.T) {
	t.Run("when the text is longer than 1500 characters, truncates it", func(t *testing.T) {
		candidate := &model.GradeCandidate{Message: &model.SessionMessage{Message: model.Message{Text: strings.Repeat("字", 2000)}}}

		assert.Len(t, []rune(candidate.Text()), 1500)
	})
}

// TestGradeCandidatePreviousHumanText covers:
// - when the previous human message is longer than 300 characters, truncates it
// - when there is no previous human message, returns an empty text
func TestGradeCandidatePreviousHumanText(t *testing.T) {
	t.Run("when the previous human message is longer than 300 characters, truncates it", func(t *testing.T) {
		previous := &model.HumanMessage{Message: model.Message{Text: strings.Repeat("a", 400)}}
		candidate := &model.GradeCandidate{Message: &model.SessionMessage{}, PreviousHuman: previous}

		assert.Len(t, candidate.PreviousHumanText(), 300)
	})
	t.Run("when there is no previous human message, returns an empty text", func(t *testing.T) {
		candidate := &model.GradeCandidate{Message: &model.SessionMessage{}}

		assert.Empty(t, candidate.PreviousHumanText())
	})
}

// TestGradeCandidateGrade covers:
// - when the needs are valid, returns a grade with rule llm, the reason and the message ids
// - when the needs are unknown, returns ErrUnknownNeeds
func TestGradeCandidateGrade(t *testing.T) {
	t.Run("when the needs are valid, returns a grade with rule llm, the reason and the message ids", func(t *testing.T) {
		candidate := &model.GradeCandidate{Message: &model.SessionMessage{Message: model.Message{SessionID: "s1", ID: "m1"}}}

		grade, err := candidate.Grade("operate", "needs a login")

		require.NoError(t, err)
		assert.Equal(t, "s1", grade.SessionID)
		assert.Equal(t, "m1", grade.MessageID)
		assert.Equal(t, "operate", grade.Needs)
		assert.Equal(t, "llm", grade.Rule)
		assert.Equal(t, "needs a login", grade.Reason)
		assert.False(t, grade.GradedAt.IsZero())
	})
	t.Run("when the needs are unknown, returns ErrUnknownNeeds", func(t *testing.T) {
		candidate := &model.GradeCandidate{Message: &model.SessionMessage{}}

		_, err := candidate.Grade("P0", "x")

		assert.ErrorIs(t, err, model.ErrUnknownNeeds)
	})
}
