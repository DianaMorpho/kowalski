package model

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

// AskWithoutFinalGrace is how long Kowalski leaves a message of a task's bot that asks the user to act but was not sent
// as final before it takes the message up, so a bot that goes on and ends its turn with a final answer is taken up by
// that answer.
const AskWithoutFinalGrace = time.Minute

// WorkerMessageToTake picks the message of a task's bot Kowalski takes up: the newest final answer, or the newest message
// that asks the user to act when the bot sent it after that answer, not as final, before settledBefore. So a bot that
// asks the user without ending its turn as final, as when the hook that holds it to final was bypassed, is still heard.
// Either message may be nil; nil when both are.
func WorkerMessageToTake(final, asking *SessionMessage, settledBefore time.Time) *SessionMessage {
	if asking == nil || IsFinalResponseKind(asking.ResponseKind) || asking.At.After(settledBefore) {
		return final
	}
	if final != nil && asking.Position().Compare(final.Position()) <= 0 {
		return final
	}
	return asking
}

// TriageDecision is what Kowalski does with the newest final message the bot of a task sent.
type TriageDecision string

const (
	// TriageIgnore leaves a message that needs nothing, such as a progress note.
	TriageIgnore TriageDecision = "ignore"
	// TriageAutoAnswer answers the bot's question in the user's place, from what the notes or earlier decisions say.
	TriageAutoAnswer TriageDecision = "auto_answer"
	// TriagePushBack sends work back that is not ready for the user, saying what is missing.
	TriagePushBack TriageDecision = "push_back"
	// TriageEscalate puts the message on the user's queue and tells the user.
	TriageEscalate TriageDecision = "escalate_to_user"
	// TriageComplete marks the task delivered.
	TriageComplete TriageDecision = "complete"

	triageHeadlineMaxLetters = 80
	triageRequestIDPrefix    = "kow-escalate-"
	takeOverHint             = "可以在 Kowalski 看板上一键经 Kowalski 回复，或点链接进话题直接接管。"
)

func TriageDecisions() []TriageDecision {
	return []TriageDecision{TriageIgnore, TriageAutoAnswer, TriagePushBack, TriageEscalate, TriageComplete}
}

var userActionLabelMap = map[string]string{
	NeedsDecide:  "需要你决策",
	NeedsReview:  "需要你审阅",
	NeedsOperate: "需要你操作",
	NeedsTrack:   "需要你跟踪",
}

// TriageVerdict is what Kowalski decided about a message of the bot.
type TriageVerdict struct {
	Decision TriageDecision
	// ReplyToWorker is what Kowalski answers or sends back to the bot.
	ReplyToWorker string
	// Basis is where an answer comes from, such as a rule of the notes.
	Basis string
	// UserAction, Headline, Summary and Urgent say what an escalation asks of the user.
	UserAction string
	Headline   string
	Summary    string
	Urgent     bool
	// Forced says that Kowalski asks the user since it answered or pushed back alone too many rounds in a row.
	Forced bool
}

// NewTriageVerdict reads what the LLM decided, and returns ErrBadTriageVerdict for a decision it does not know or an
// answer or push back with nothing to send. Only an escalation asks the user to act: it asks the user to decide when the
// LLM named no action, and any other decision drops the action, such as the "none" the schema offers for it.
func NewTriageVerdict(decision, replyToWorker, basis, userAction, headline, summary string, urgent bool) (*TriageVerdict, error) {
	verdict := &TriageVerdict{
		Decision:      TriageDecision(strings.TrimSpace(decision)),
		ReplyToWorker: strings.TrimSpace(replyToWorker),
		Basis:         strings.TrimSpace(basis),
		UserAction:    strings.TrimSpace(userAction),
		Headline:      strings.TrimSpace(headline),
		Summary:       strings.TrimSpace(summary),
		Urgent:        urgent,
	}
	switch {
	case !slices.Contains(TriageDecisions(), verdict.Decision):
		return nil, fmt.Errorf("%w: unknown decision %q", ErrBadTriageVerdict, decision)
	case verdict.SendsToWorker() && verdict.ReplyToWorker == "":
		return nil, fmt.Errorf("%w: %s without a reply to the bot", ErrBadTriageVerdict, verdict.Decision)
	}
	switch {
	case verdict.Decision != TriageEscalate:
		verdict.UserAction = ""
	case !slices.Contains(DecisionItemNeeds(), verdict.UserAction):
		verdict.UserAction = NeedsDecide
	}
	return verdict, nil
}

// SendsToWorker says whether Kowalski answers the bot or sends its work back.
func (v *TriageVerdict) SendsToWorker() bool {
	return v.Decision == TriageAutoAnswer || v.Decision == TriagePushBack
}

// Enforce asks the user instead of answering or pushing back once Kowalski did that alone maxRounds rounds in a row,
// whatever the LLM decided, so that the bot and Kowalski can not talk in circles without the user.
func (v *TriageVerdict) Enforce(thread *ManagedThread, maxRounds int) *TriageVerdict {
	if !v.SendsToWorker() || thread.AutoRoundCount < maxRounds {
		return v
	}
	headline := cmp.Or(v.Headline, fmt.Sprintf("托管任务「%s」需要你介入", thread.TaskTitle))
	summary := fmt.Sprintf("Kowalski 已连续自动沟通 %d 轮仍未收敛，转请人工介入。", thread.AutoRoundCount)
	if detail := cmp.Or(v.Summary, v.ReplyToWorker); detail != "" {
		summary += "本想回复干活 AI：" + AbbreviateText(detail, headlineMaxLetters*3)
	}
	return &TriageVerdict{
		Decision:   TriageEscalate,
		UserAction: NeedsDecide,
		Headline:   headline,
		Summary:    summary,
		Urgent:     v.Urgent,
		Forced:     true,
	}
}

// SendKind is how the message to the bot is labeled.
func (v *TriageVerdict) SendKind() SendKind {
	if v.Decision == TriagePushBack {
		return SendPushback
	}
	return SendAnswer
}

// WorkerMessage is what Kowalski posts to the bot: the reply, then where an answer comes from.
func (v *TriageVerdict) WorkerMessage() string {
	if v.Basis == "" || v.Decision != TriageAutoAnswer {
		return v.ReplyToWorker
	}
	return v.ReplyToWorker + "\n\n依据：" + v.Basis
}

// DecisionItem is the item an escalation puts on the user's queue for the bot's message, with the summary Kowalski
// wrote, so the queue needs no other summary.
func (v *TriageVerdict) DecisionItem(message *SessionMessage, thread *ManagedThread, now time.Time) *DecisionItem {
	item := &DecisionItem{
		SessionID:   message.SessionID,
		MessageID:   message.ID,
		Needs:       v.UserAction,
		MessageAt:   message.At,
		Status:      DecisionItemPending,
		SessionLink: thread.ThreadLink,
		Urgent:      v.Urgent,
		UpdatedAt:   now,
	}
	item.Summary = &DecisionSummary{
		SessionID: message.SessionID,
		MessageID: message.ID,
		DecisionSummaryContent: DecisionSummaryContent{
			Title:   AbbreviateText(cmp.Or(v.Headline, thread.TaskTitle), triageHeadlineMaxLetters),
			Ask:     v.Summary,
			Options: []DecisionOption{},
		},
		CreatedAt: now,
	}
	return item
}

// UserNotice is the private message that tells the user what the task needs: what to do and why, the task, its
// direction and bot, Kowalski's summary, and the link, with how to answer. The link opens the message itself when the
// message link command found messageLink, else the thread.
func (v *TriageVerdict) UserNotice(thread *ManagedThread, directionName string, message *SessionMessage, messageLink string) *UrgentNotice {
	task := fmt.Sprintf("托管任务「%s」（方向 %s，%s 在做）", thread.TaskTitle, directionName, thread.WorkerBotName)
	sum := sha256.Sum256([]byte(message.SessionID + "/" + message.ID))
	return &UrgentNotice{
		Headline:     fmt.Sprintf("【%s】%s", userActionLabelMap[v.UserAction], cmp.Or(v.Headline, thread.TaskTitle)),
		SessionTitle: task,
		Description:  strings.TrimSpace(v.Summary + "\n\n" + takeOverHint),
		Link:         cmp.Or(messageLink, thread.ThreadLink),
		RequestID:    triageRequestIDPrefix + hex.EncodeToString(sum[:12]),
	}
}

// TriageReport is what one pass over the open tasks did.
type TriageReport struct {
	// DecisionCounts counts the messages of the bots Kowalski took up by what it did.
	DecisionCounts map[TriageDecision]int
	// Forced counts the answers and push backs Kowalski turned into asking the user.
	Forced int
	// HumanReplied counts the messages the user answered in the thread before Kowalski took them up.
	HumanReplied int
	// Deferred counts the messages Kowalski leaves for now since the user writes in the thread.
	Deferred int
	// UserNotified counts the urgent escalations Kowalski told the user about in private; the rest wait on the queue.
	UserNotified int
	// Remaining counts the messages left for the next pass beyond the limit.
	Remaining int
	// Superseded counts the messages Kowalski left to the next pass since the task changed, or its bot wrote again,
	// while the LLM decided.
	Superseded int
}

// BotWentOn says whether the task's bot wrote again after since, the newest message of the thread when Kowalski took
// the bot's message up; newest are the newest messages of the thread read again, and since is nil for an empty thread.
func BotWentOn(newest []*Message, since *Message) bool {
	return slices.ContainsFunc(newest, func(m *Message) bool {
		return m.Sender == SenderSession && (since == nil || m.Position().Compare(since.Position()) > 0)
	})
}

func NewTriageReport() *TriageReport {
	return &TriageReport{DecisionCounts: map[TriageDecision]int{}}
}

// Triaged counts the messages Kowalski decided about.
func (r *TriageReport) Triaged() int {
	total := 0
	for _, count := range r.DecisionCounts {
		total += count
	}
	return total
}

// TriageInput is what the LLM decides from.
type TriageInput struct {
	Thread *ManagedThread
	// Status is the task's status before Kowalski took the message up: completed for a task delivered before.
	Status    ManagedThreadStatus
	Direction *Direction
	// Notes is the start of the direction's notes and its rules, empty while the direction has none.
	Notes   string
	History []*Message
	Latest  *SessionMessage
	// MaxAutoRounds is how many rounds in a row Kowalski answers or pushes back alone.
	MaxAutoRounds int
}
