package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

var turnSendNow = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

func newBotmuxSend(externalMessageID, preview string, at time.Time) *model.TurnSend {
	return &model.TurnSend{Message: &model.SessionMessage{
		Message:      model.Message{SessionID: "a1", ID: externalMessageID, Sender: model.SenderSession, At: at, Text: preview, ExternalMessageID: externalMessageID},
		ResponseKind: "progress",
	}}
}

func newRecordedSend(id, externalMessageID, text string, at time.Time) *model.SessionMessage {
	return &model.SessionMessage{
		Message:        model.Message{SessionID: "a1", ID: id, Sender: model.SenderSession, At: at, Text: text, ExternalMessageID: externalMessageID},
		MentionOpenIDs: []string{"ou_user"},
		MentionBack:    true,
		ResponseKind:   "final",
		ContentFile:    "/w/reply.md",
		Needs:          model.NeedsDecide,
		RaisedHand:     true,
	}
}

func takeTurnSends(sends []*model.TurnSend, recordedSends []*model.SessionMessage) (*model.Transcript, int) {
	return takeTurnSendsOf(sends, recordedSends, false)
}

func takeTurnSendsOf(sends []*model.TurnSend, recordedSends []*model.SessionMessage, sessionClosed bool) (*model.Transcript, int) {
	transcript := &model.Transcript{SessionMessages: []*model.SessionMessage{}, ExternalMessageIDMap: map[string]string{}}
	taken := transcript.TakeTurnSends(&model.TurnSendBatch{Sends: sends}, recordedSends, turnSendNow, sessionClosed)
	return transcript, taken
}

func sessionMessageIDs(transcript *model.Transcript) []string {
	ids := []string{}
	for _, message := range transcript.SessionMessages {
		ids = append(ids, message.ID)
	}
	return ids
}

// TestTurnSendBatchBytesTaken covers:
// - when every send is taken, returns the bytes up to the end of the batch
// - when no send is taken, returns 0
// - when some sends are taken, returns the bytes up to the end of the last send taken
// - when the batch has no sends, returns the bytes of the whole batch
func TestTurnSendBatchBytesTaken(t *testing.T) {
	batch := &model.TurnSendBatch{StartOffset: 100, EndOffset: 200, Sends: []*model.TurnSend{{EndOffset: 140}, {EndOffset: 180}}}

	t.Run("when every send is taken, returns the bytes up to the end of the batch", func(t *testing.T) {
		assert.Equal(t, int64(100), batch.BytesTaken(2))
	})
	t.Run("when no send is taken, returns 0", func(t *testing.T) {
		assert.Zero(t, batch.BytesTaken(0))
	})
	t.Run("when some sends are taken, returns the bytes up to the end of the last send taken", func(t *testing.T) {
		assert.Equal(t, int64(40), batch.BytesTaken(1))
	})
	t.Run("when the batch has no sends, returns the bytes of the whole batch", func(t *testing.T) {
		empty := &model.TurnSendBatch{StartOffset: 100, EndOffset: 130, Sends: []*model.TurnSend{}}

		assert.Equal(t, int64(30), empty.BytesTaken(0))
	})
}

// TestTranscriptTakeTurnSends covers:
// - when a recorded send has the same external message id, adds botmux's send with the text, mentions, content file, needs and raised hand of the recorded send
// - when a recorded send has no external message id, takes the one whose text starts with the preview and was sent within two minutes
// - when the preview was cut, matches without the cut mark
// - when the texts have spaces around them, matches the trimmed texts
// - when several recorded sends start with the preview, takes the one sent closest in time
// - when one recorded send has the external message id and another starts with the preview, takes the one with the external message id
// - when the recorded send was sent exactly two minutes after botmux's send, matches it
// - when the recorded send was sent more than two minutes apart, does not match it
// - when the preview is empty, matches no recorded send by text
// - when the recorded send has no text, keeps botmux's preview
// - when a send older than 30 seconds has no recorded send, adds it as botmux recorded it
// - when a send exactly 30 seconds old has no recorded send, adds it as botmux recorded it
// - when a send younger than 30 seconds has no recorded send, stops before it and returns its index
// - when the session has no recorded sends yet, still stops before a young send, since its first hook may not have written
// - when a recorded send was taken by the send with its external message id, does not give it to a later send by text
// - when two sends have the same text, gives each its own recorded send
// - when the session is closed, takes a young send with no recorded send at once, since all its hooks have run
// - when a recorded send was made more than 2 seconds before a send, does not give it to that send
// - when the hook recorded the send up to 2 seconds before botmux's time, still matches it
// - when a recorded send matches no send, does not add it
// - when every send is taken, returns the number of sends
func TestTranscriptTakeTurnSends(t *testing.T) {
	sentAt := turnSendNow.Add(-5 * time.Minute)

	t.Run("when a recorded send has the same external message id, adds botmux's send with the text, mentions, content file, needs and raised hand of the recorded send", func(t *testing.T) {
		send := newBotmuxSend("om_1", "部署完成，请确认", sentAt)
		recorded := newRecordedSend("exec-1:0", "om_1", "部署完成，请确认是否上线", sentAt.Add(3*time.Second))

		transcript, _ := takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{recorded})

		assert.Equal(t, []*model.SessionMessage{{
			Message:        model.Message{SessionID: "a1", ID: "om_1", Sender: model.SenderSession, At: sentAt, Text: "部署完成，请确认是否上线", ExternalMessageID: "om_1"},
			MentionOpenIDs: []string{"ou_user"},
			MentionBack:    true,
			ResponseKind:   "progress",
			ContentFile:    "/w/reply.md",
			Needs:          model.NeedsDecide,
			RaisedHand:     true,
		}}, transcript.SessionMessages)
		assert.Empty(t, transcript.ExternalMessageIDMap)
	})
	t.Run("when a recorded send has no external message id, takes the one whose text starts with the preview and was sent within two minutes", func(t *testing.T) {
		send := newBotmuxSend("om_1", "部署完成", sentAt)
		other := newRecordedSend("call_1:0", "", "开始部署", sentAt.Add(-time.Minute))
		recorded := newRecordedSend("call_2:0", "", "部署完成，请确认是否上线", sentAt.Add(time.Minute))

		transcript, _ := takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{other, recorded})

		assert.Equal(t, []string{"om_1"}, sessionMessageIDs(transcript))
		assert.Equal(t, "部署完成，请确认是否上线", send.Message.Text)
		assert.Equal(t, model.NeedsDecide, send.Message.Needs)
	})
	t.Run("when the preview was cut, matches without the cut mark", func(t *testing.T) {
		send := newBotmuxSend("om_1", "部署完成，请…", sentAt)
		recorded := newRecordedSend("call_1:0", "", "部署完成，请确认是否上线", sentAt)

		takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{recorded})

		assert.Equal(t, "部署完成，请确认是否上线", send.Message.Text)
	})
	t.Run("when the texts have spaces around them, matches the trimmed texts", func(t *testing.T) {
		send := newBotmuxSend("om_1", " 部署完成\n", sentAt)
		recorded := newRecordedSend("call_1:0", "", "\n  部署完成，请确认", sentAt)

		takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{recorded})

		assert.True(t, send.Message.RaisedHand)
	})
	t.Run("when several recorded sends start with the preview, takes the one sent closest in time", func(t *testing.T) {
		send := newBotmuxSend("om_1", "好的", sentAt)
		earlier := newRecordedSend("call_1:0", "", "好的，先看日志", sentAt.Add(-90*time.Second))
		closest := newRecordedSend("call_2:0", "", "好的，开始改", sentAt.Add(10*time.Second))
		later := newRecordedSend("call_3:0", "", "好的，已经改完", sentAt.Add(80*time.Second))

		takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{earlier, closest, later})

		assert.Equal(t, "好的，开始改", send.Message.Text)
	})
	t.Run("when one recorded send has the external message id and another starts with the preview, takes the one with the external message id", func(t *testing.T) {
		send := newBotmuxSend("om_1", "好的", sentAt)
		byText := newRecordedSend("call_1:0", "", "好的，开始改", sentAt)
		byExternalID := newRecordedSend("exec-2:0", "om_1", "好的，已经改完", sentAt.Add(5*time.Minute))

		takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{byText, byExternalID})

		assert.Equal(t, "好的，已经改完", send.Message.Text)
	})
	t.Run("when the recorded send was sent exactly two minutes after botmux's send, matches it", func(t *testing.T) {
		send := newBotmuxSend("om_1", "部署完成", sentAt)
		recorded := newRecordedSend("call_1:0", "", "部署完成，请确认", sentAt.Add(2*time.Minute))

		takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{recorded})

		assert.Equal(t, model.NeedsDecide, send.Message.Needs)
	})
	t.Run("when the recorded send was sent more than two minutes apart, does not match it", func(t *testing.T) {
		before, after := newBotmuxSend("om_1", "部署完成", sentAt), newBotmuxSend("om_2", "部署完成", sentAt)
		recordedAfter := newRecordedSend("call_1:0", "", "部署完成，请确认", sentAt.Add(2*time.Minute+time.Second))
		recordedBefore := newRecordedSend("call_2:0", "", "部署完成，请确认", sentAt.Add(-2*time.Minute-time.Second))

		takeTurnSends([]*model.TurnSend{before}, []*model.SessionMessage{recordedAfter})
		takeTurnSends([]*model.TurnSend{after}, []*model.SessionMessage{recordedBefore})

		assert.Equal(t, "部署完成", before.Message.Text)
		assert.Empty(t, before.Message.Needs)
		assert.Empty(t, after.Message.Needs)
	})
	t.Run("when the preview is empty, matches no recorded send by text", func(t *testing.T) {
		empty, onlyCutMark := newBotmuxSend("om_1", "", sentAt), newBotmuxSend("om_2", " … ", sentAt)
		recorded := newRecordedSend("call_1:0", "", "部署完成", sentAt)

		transcript, _ := takeTurnSends([]*model.TurnSend{empty, onlyCutMark}, []*model.SessionMessage{recorded})

		assert.Equal(t, []string{"om_1", "om_2"}, sessionMessageIDs(transcript))
		assert.Empty(t, empty.Message.Needs)
		assert.Empty(t, onlyCutMark.Message.Needs)
	})
	t.Run("when the recorded send has no text, keeps botmux's preview", func(t *testing.T) {
		send := newBotmuxSend("om_1", "见附件", sentAt)
		recorded := newRecordedSend("exec-1:0", "om_1", "", sentAt)

		takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{recorded})

		assert.Equal(t, "见附件", send.Message.Text)
		assert.Equal(t, model.NeedsDecide, send.Message.Needs)
	})
	t.Run("when a send older than 30 seconds has no recorded send, adds it as botmux recorded it", func(t *testing.T) {
		send := newBotmuxSend("om_1", "部署完成", turnSendNow.Add(-31*time.Second))
		want := *send.Message
		other := newRecordedSend("call_1:0", "", "开始部署", sentAt)

		transcript, taken := takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{other})

		assert.Equal(t, 1, taken)
		assert.Equal(t, []*model.SessionMessage{&want}, transcript.SessionMessages)
	})
	t.Run("when a send exactly 30 seconds old has no recorded send, adds it as botmux recorded it", func(t *testing.T) {
		send := newBotmuxSend("om_1", "部署完成", turnSendNow.Add(-30*time.Second))
		other := newRecordedSend("call_1:0", "", "开始部署", sentAt)

		transcript, taken := takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{other})

		assert.Equal(t, 1, taken)
		assert.Equal(t, []string{"om_1"}, sessionMessageIDs(transcript))
	})
	t.Run("when a send younger than 30 seconds has no recorded send, stops before it and returns its index", func(t *testing.T) {
		matched := newBotmuxSend("om_1", "开始部署", turnSendNow.Add(-time.Minute))
		young := newBotmuxSend("om_2", "部署完成", turnSendNow.Add(-29*time.Second))
		youngMatched := newBotmuxSend("om_3", "请确认", turnSendNow.Add(-10*time.Second))
		recordedSends := []*model.SessionMessage{
			newRecordedSend("call_1:0", "", "开始部署", turnSendNow.Add(-time.Minute)),
			newRecordedSend("call_3:0", "", "请确认", turnSendNow.Add(-10*time.Second)),
		}

		transcript, taken := takeTurnSends([]*model.TurnSend{matched, young, youngMatched}, recordedSends)

		assert.Equal(t, 1, taken)
		assert.Equal(t, []string{"om_1"}, sessionMessageIDs(transcript))
		assert.Empty(t, youngMatched.Message.Needs)
	})
	t.Run("when the session has no recorded sends yet, still stops before a young send, since its first hook may not have written", func(t *testing.T) {
		send := newBotmuxSend("om_1", "部署完成", turnSendNow.Add(-time.Second))

		transcript, taken := takeTurnSends([]*model.TurnSend{send}, nil)

		assert.Zero(t, taken)
		assert.Empty(t, sessionMessageIDs(transcript))
	})
	t.Run("when a recorded send was taken by the send with its external message id, does not give it to a later send by text", func(t *testing.T) {
		first := newBotmuxSend("om_1", "好的，开始改", turnSendNow.Add(-41*time.Second))
		later := newBotmuxSend("om_2", "好的", turnSendNow.Add(-5*time.Second))
		recorded := newRecordedSend("exec-1:0", "om_1", "好的，开始改", turnSendNow.Add(-40*time.Second))

		transcript, taken := takeTurnSends([]*model.TurnSend{first, later}, []*model.SessionMessage{recorded})

		assert.Equal(t, 1, taken)
		assert.Equal(t, []string{"om_1"}, sessionMessageIDs(transcript))
		assert.Equal(t, "好的", later.Message.Text)
	})
	t.Run("when two sends have the same text, gives each its own recorded send", func(t *testing.T) {
		first := newBotmuxSend("om_1", "收到", sentAt)
		second := newBotmuxSend("om_2", "收到", sentAt.Add(10*time.Second))
		firstRecorded := newRecordedSend("call_1:0", "", "收到", sentAt.Add(time.Second))
		secondRecorded := newRecordedSend("call_2:0", "", "收到", sentAt.Add(11*time.Second))
		secondRecorded.Needs = model.NeedsReview

		_, taken := takeTurnSends([]*model.TurnSend{first, second}, []*model.SessionMessage{firstRecorded, secondRecorded})

		assert.Equal(t, 2, taken)
		assert.Equal(t, firstRecorded.Needs, first.Message.Needs)
		assert.Equal(t, model.NeedsReview, second.Message.Needs)
	})
	t.Run("when the session is closed, takes a young send with no recorded send at once, since all its hooks have run", func(t *testing.T) {
		send := newBotmuxSend("om_1", "部署完成", turnSendNow.Add(-time.Second))

		transcript, taken := takeTurnSendsOf([]*model.TurnSend{send}, nil, true)

		assert.Equal(t, 1, taken)
		assert.Equal(t, []string{"om_1"}, sessionMessageIDs(transcript))
	})
	t.Run("when a recorded send was made more than 2 seconds before a send, does not give it to that send", func(t *testing.T) {
		send := newBotmuxSend("om_2", "好的", turnSendNow.Add(-5*time.Second))
		earlier := newRecordedSend("call_1:0", "", "好的，开始改", turnSendNow.Add(-40*time.Second))

		transcript, taken := takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{earlier})

		assert.Zero(t, taken)
		assert.Empty(t, sessionMessageIDs(transcript))
	})
	t.Run("when the hook recorded the send up to 2 seconds before botmux's time, still matches it", func(t *testing.T) {
		send := newBotmuxSend("om_1", "部署完成", sentAt)
		recorded := newRecordedSend("call_1:0", "", "部署完成，请确认", sentAt.Add(-2*time.Second))

		_, taken := takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{recorded})

		assert.Equal(t, 1, taken)
		assert.Equal(t, "部署完成，请确认", send.Message.Text)
	})
	t.Run("when a recorded send matches no send, does not add it", func(t *testing.T) {
		send := newBotmuxSend("om_1", "部署完成", sentAt)
		notSent := newRecordedSend("call_1:0", "", "这条没有发出去", sentAt)

		transcript, _ := takeTurnSends([]*model.TurnSend{send}, []*model.SessionMessage{notSent})

		assert.Equal(t, []string{"om_1"}, sessionMessageIDs(transcript))
	})
	t.Run("when every send is taken, returns the number of sends", func(t *testing.T) {
		sends := []*model.TurnSend{newBotmuxSend("om_1", "一", sentAt), newBotmuxSend("om_2", "二", sentAt.Add(time.Second))}

		transcript, taken := takeTurnSends(sends, nil)

		assert.Equal(t, 2, taken)
		assert.Equal(t, []string{"om_1", "om_2"}, sessionMessageIDs(transcript))
	})
}
