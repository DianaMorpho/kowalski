package model

import (
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	recordedSendWait  = 30 * time.Second
	recordedSendRange = 2 * time.Minute
	recordedSendSkew  = 2 * time.Second
	cutPreviewMark    = "…"
)

// TurnSend is one line of botmux's own record of what a session sent: the external message id and the first 4000 characters of a message,
// without the USER_ACTION, mentions or --attention of the botmux send that sent it.
type TurnSend struct {
	Message   *SessionMessage
	EndOffset int64
}

type TurnSendBatch struct {
	StartOffset int64
	EndOffset   int64
	Sends       []*TurnSend
}

func (b *TurnSendBatch) BytesTaken(taken int) int64 {
	switch taken {
	case len(b.Sends):
		return b.EndOffset - b.StartOffset
	case 0:
		return 0
	default:
		return b.Sends[taken-1].EndOffset - b.StartOffset
	}
}

// TakeTurnSends adds botmux's record of each send as a session message, with the USER_ACTION, mentions, --attention and full text
// of the send the session's hook recorded for it. Botmux records only the sends that went out, so a recorded send with no record
// here never went out. A send younger than recordedSendWait with no recorded send stops the batch, because the hook writes after
// botmux, unless the session is closed and its hooks have all run. It returns how many sends of the batch it took.
func (t *Transcript) TakeTurnSends(batch *TurnSendBatch, recordedSends []*SessionMessage, now time.Time, sessionClosed bool) int {
	usedIDs := map[string]bool{}
	for i, send := range batch.Sends {
		message := send.Message
		recorded := findRecordedSend(recordedSends, message, usedIDs)
		if recorded == nil && !sessionClosed && now.Sub(message.At) < recordedSendWait {
			return i
		}
		if recorded != nil {
			usedIDs[recorded.ID] = true
			message.TakeRecordedSend(recorded)
		}
		t.SessionMessages = append(t.SessionMessages, message)
	}
	return len(batch.Sends)
}

// findRecordedSend matches by external message id when the hook saw one, and otherwise by text among the recorded sends without one that the
// hook recorded after the send, since the hook runs when the command that sent it ends.
func findRecordedSend(recordedSends []*SessionMessage, send *SessionMessage, usedIDs map[string]bool) *SessionMessage {
	if send.ExternalMessageID != "" {
		if match, found := xslices.Find(recordedSends, func(r *SessionMessage) bool { return r.ExternalMessageID == send.ExternalMessageID }); found {
			return match
		}
	}
	candidates := xslices.Filter(recordedSends, func(r *SessionMessage) bool {
		after := r.At.Sub(send.At)
		return !usedIDs[r.ID] && r.ExternalMessageID == "" && after >= -recordedSendSkew && after <= recordedSendRange && startsWithPreview(r.Text, send.Text)
	})
	closest, _ := xslices.MinBy(candidates, func(a, b *SessionMessage) bool { return a.At.Sub(send.At).Abs() < b.At.Sub(send.At).Abs() })
	return closest
}

func startsWithPreview(text, preview string) bool {
	preview = strings.TrimSuffix(strings.TrimSpace(preview), cutPreviewMark)
	return preview != "" && strings.HasPrefix(strings.TrimSpace(text), preview)
}
