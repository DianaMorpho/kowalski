package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

var baseTime = time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)

func humanAt(offset time.Duration) *model.HumanMessage {
	return &model.HumanMessage{Message: model.Message{At: baseTime.Add(offset)}}
}

func finalAt(offset time.Duration) *model.SessionMessage {
	return &model.SessionMessage{Message: model.Message{At: baseTime.Add(offset)}, ResponseKind: "final"}
}

// TestTranscriptFindHandovers covers:
// - when the human replies after a final message, returns the reply delay and the away time
// - when the human never replies, marks the handover as unanswered
// - when several final messages come before one reply, gives each the same reply time
// - when no human message comes before a final message, skips it
// - when a message is not final, ignores it
func TestTranscriptFindHandovers(t *testing.T) {
	t.Run("when the human replies after a final message, returns the reply delay and the away time", func(t *testing.T) {
		transcript := &model.Transcript{
			HumanMessages:   []*model.HumanMessage{humanAt(0), humanAt(70 * time.Minute)},
			SessionMessages: []*model.SessionMessage{finalAt(10 * time.Minute)},
		}

		got := transcript.FindHandovers()

		assert.Equal(t, []model.Handover{{At: baseTime.Add(10 * time.Minute), Away: 10 * time.Minute, Delay: 60 * time.Minute, Answered: true}}, got)
	})
	t.Run("when the human never replies, marks the handover as unanswered", func(t *testing.T) {
		transcript := &model.Transcript{
			HumanMessages:   []*model.HumanMessage{humanAt(0)},
			SessionMessages: []*model.SessionMessage{finalAt(10 * time.Minute)},
		}

		got := transcript.FindHandovers()

		assert.Len(t, got, 1)
		assert.False(t, got[0].Answered)
	})
	t.Run("when several final messages come before one reply, gives each the same reply time", func(t *testing.T) {
		transcript := &model.Transcript{
			HumanMessages:   []*model.HumanMessage{humanAt(0), humanAt(60 * time.Minute)},
			SessionMessages: []*model.SessionMessage{finalAt(10 * time.Minute), finalAt(20 * time.Minute)},
		}

		got := transcript.FindHandovers()

		assert.Len(t, got, 2)
		assert.Equal(t, 50*time.Minute, got[0].Delay)
		assert.Equal(t, 40*time.Minute, got[1].Delay)
	})
	t.Run("when no human message comes before a final message, skips it", func(t *testing.T) {
		transcript := &model.Transcript{
			HumanMessages:   []*model.HumanMessage{humanAt(30 * time.Minute)},
			SessionMessages: []*model.SessionMessage{finalAt(10 * time.Minute)},
		}

		assert.Empty(t, transcript.FindHandovers())
	})
	t.Run("when a message is not final, ignores it", func(t *testing.T) {
		transcript := &model.Transcript{
			HumanMessages: []*model.HumanMessage{humanAt(0)},
			SessionMessages: []*model.SessionMessage{
				{Message: model.Message{At: baseTime.Add(time.Minute)}, ResponseKind: "progress"},
				{Message: model.Message{At: baseTime.Add(2 * time.Minute)}, ResponseKind: "auxiliary"},
			},
		}

		assert.Empty(t, transcript.FindHandovers())
	})
}
