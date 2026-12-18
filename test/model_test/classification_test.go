package model

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

func newClassification() *model.Classification {
	return &model.Classification{
		Directions: []*model.ClassifiedDirection{
			{Name: "billing", SessionIDs: []string{"s1", "s2", "s1", "ghost"}},
			{Name: "infra", SessionIDs: []string{"ghost"}},
		},
		Unassigned: []string{"s3", "ghost", "s3"},
	}
}

// TestClassificationKeepKnownSessions covers:
// - when a session id is not known, removes it from the directions and from unassigned
// - when a session id repeats in one list, keeps it once
// - when every id is known, changes nothing
func TestClassificationKeepKnownSessions(t *testing.T) {
	t.Run("when a session id is not known, removes it from the directions and from unassigned", func(t *testing.T) {
		c := newClassification()

		c.KeepKnownSessions([]string{"s1", "s2", "s3"})

		assert.Equal(t, []string{"s1", "s2"}, c.Directions[0].SessionIDs)
		assert.Empty(t, c.Directions[1].SessionIDs)
		assert.Equal(t, []string{"s3"}, c.Unassigned)
	})
	t.Run("when a session id repeats in one list, keeps it once", func(t *testing.T) {
		c := newClassification()

		c.KeepKnownSessions([]string{"s1", "s2", "s3"})

		assert.Equal(t, []string{"s1", "s2"}, c.Directions[0].SessionIDs)
	})
	t.Run("when every id is known, changes nothing", func(t *testing.T) {
		c := &model.Classification{
			Directions: []*model.ClassifiedDirection{{Name: "billing", SessionIDs: []string{"s2", "s1"}}},
			Unassigned: []string{"s3"},
		}

		c.KeepKnownSessions([]string{"s1", "s2", "s3"})

		assert.Equal(t, []string{"s2", "s1"}, c.Directions[0].SessionIDs)
		assert.Equal(t, []string{"s3"}, c.Unassigned)
	})
}

// TestClassificationDropEmptyDirections covers:
// - when a direction has no sessions, drops it
// - when a direction has no name, drops it
// - when a direction has a name and sessions, keeps it
func TestClassificationDropEmptyDirections(t *testing.T) {
	t.Run("when a direction has no sessions, drops it", func(t *testing.T) {
		c := &model.Classification{Directions: []*model.ClassifiedDirection{{Name: "billing"}}}

		c.DropEmptyDirections()

		assert.Empty(t, c.Directions)
	})
	t.Run("when a direction has no name, drops it", func(t *testing.T) {
		c := &model.Classification{Directions: []*model.ClassifiedDirection{{SessionIDs: []string{"s1"}}}}

		c.DropEmptyDirections()

		assert.Empty(t, c.Directions)
	})
	t.Run("when a direction has a name and sessions, keeps it", func(t *testing.T) {
		c := &model.Classification{Directions: []*model.ClassifiedDirection{{Name: "billing", SessionIDs: []string{"s1"}}}}

		c.DropEmptyDirections()

		assert.Len(t, c.Directions, 1)
	})
}

// TestClassificationValidate covers:
// - when a session is listed under two directions, returns ErrSessionInTwoDirections naming the session and both directions
// - when every session is listed under one direction, returns nil
func TestClassificationValidate(t *testing.T) {
	t.Run("when a session is listed under two directions, returns ErrSessionInTwoDirections naming the session and both directions", func(t *testing.T) {
		c := &model.Classification{Directions: []*model.ClassifiedDirection{
			{Name: "billing", SessionIDs: []string{"s1", "s2"}},
			{Name: "infra", SessionIDs: []string{"s3"}},
			{Name: "audit", SessionIDs: []string{"s2"}},
		}}

		err := c.Validate()

		assert.ErrorIs(t, err, model.ErrSessionInTwoDirections)
		assert.ErrorContains(t, err, `session "s2" is listed under "billing" and "audit"`)
	})
	t.Run("when every session is listed under one direction, returns nil", func(t *testing.T) {
		c := &model.Classification{
			Directions: []*model.ClassifiedDirection{
				{Name: "billing", SessionIDs: []string{"s1"}},
				{Name: "infra", SessionIDs: []string{"s2"}},
			},
			Unassigned: []string{"s3"},
		}

		assert.NoError(t, c.Validate())
	})
}

func humanMessages(texts ...string) []*model.HumanMessage {
	messages := make([]*model.HumanMessage, 0, len(texts))
	for _, text := range texts {
		messages = append(messages, &model.HumanMessage{Message: model.Message{Text: text}})
	}
	return messages
}

// TestNewSessionSummary covers:
// - when called, takes the id and last activity from the session and the title from the transcript
// - when the transcript has more than 3 human messages, keeps the last 3 in order
// - when the transcript has fewer than 3 human messages, keeps all of them
// - when a message is longer than 200 characters, cuts it at 200 characters
func TestNewSessionSummary(t *testing.T) {
	at := time.Unix(1000, 0)
	session := &model.Session{ID: "s1", LastActivityAt: at}

	t.Run("when called, takes the id and last activity from the session and the title from the transcript", func(t *testing.T) {
		got := model.NewSessionSummary(session, &model.Transcript{Title: "fix login"})

		assert.Equal(t, "s1", got.ID)
		assert.Equal(t, at, got.LastActivityAt)
		assert.Equal(t, "fix login", got.Title)
	})
	t.Run("when the transcript has more than 3 human messages, keeps the last 3 in order", func(t *testing.T) {
		got := model.NewSessionSummary(session, &model.Transcript{HumanMessages: humanMessages("a", "b", "c", "d")})

		assert.Equal(t, []string{"b", "c", "d"}, got.LastMessages)
	})
	t.Run("when the transcript has fewer than 3 human messages, keeps all of them", func(t *testing.T) {
		got := model.NewSessionSummary(session, &model.Transcript{HumanMessages: humanMessages("a")})

		assert.Equal(t, []string{"a"}, got.LastMessages)
	})
	t.Run("when a message is longer than 200 characters, cuts it at 200 characters", func(t *testing.T) {
		got := model.NewSessionSummary(session, &model.Transcript{HumanMessages: humanMessages(strings.Repeat("好", 250))})

		assert.Equal(t, strings.Repeat("好", 200), got.LastMessages[0])
	})
}
