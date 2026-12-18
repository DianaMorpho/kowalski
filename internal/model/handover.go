package model

import (
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const responseKindFinal = "final"

// FinalResponseKinds are the response kinds of a message that ends the session's turn: final, or none said.
func FinalResponseKinds() []string {
	return []string{responseKindFinal, ""}
}

// IsFinalResponseKind says whether a stored message of the kind ends the session's turn.
func IsFinalResponseKind(kind string) bool {
	return slices.Contains(FinalResponseKinds(), kind)
}

type Handover struct {
	At       time.Time
	Away     time.Duration
	Delay    time.Duration
	Answered bool
}

func (t *Transcript) FindHandovers() []Handover {
	humanTimes := xslices.Map(t.HumanMessages, func(m *HumanMessage) time.Time { return m.At })
	finalMessages := xslices.Filter(t.SessionMessages, func(m *SessionMessage) bool { return m.ResponseKind == responseKindFinal })
	var handovers []Handover
	for _, message := range finalMessages {
		before, after := xslices.Partition(humanTimes, func(at time.Time) bool { return !at.After(message.At) })
		lastHumanAt, found := xslices.MaxBy(before, time.Time.Before)
		if !found {
			continue
		}
		handover := Handover{At: message.At, Away: message.At.Sub(lastHumanAt)}
		if nextHumanAt, answered := xslices.MinBy(after, time.Time.Before); answered {
			handover.Answered = true
			handover.Delay = nextHumanAt.Sub(message.At)
		}
		handovers = append(handovers, handover)
	}
	return handovers
}
