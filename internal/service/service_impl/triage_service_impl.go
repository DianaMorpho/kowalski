package service_impl

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/repo"
	"github.com/DianaMorpho/kowalski/internal/service"
)

//go:embed triage_prompt.md
var triagePrompt string

const (
	triageSchema = `{
  "type": "object",
  "properties": {
    "decision": {"type": "string", "enum": ["ignore", "auto_answer", "push_back", "escalate_to_user", "complete"]},
    "reply_to_worker": {"type": "string"},
    "basis": {"type": "string"},
    "user_action": {"type": "string", "enum": ["decide", "review", "operate", "track", "none"]},
    "headline": {"type": "string"},
    "summary": {"type": "string"},
    "urgent": {"type": "boolean"}
  },
  "additionalProperties": false,
  "required": ["decision", "reply_to_worker", "basis", "user_action", "headline", "summary", "urgent"]
}`
	triageHistoryLimit       = 12
	triageMessageMaxLetters  = 1500
	triageLatestMaxLetters   = 6000
	triageNotesMaxLetters    = 6000
	triageRulesMaxLetters    = 2000
	triageSenderUser         = "user"
	triageSenderWorker       = "worker"
	notesRulesHeading        = "\n\n笔记规则：\n"
	triageTimeLayout         = "2006-01-02 15:04"
	triageSenderSystemString = "system"
	// triageRecheckLimit is how many of the thread's newest messages Kowalski reads again before it acts.
	triageRecheckLimit = 20
)

// errUserNotNotified says that an escalation is on the queue but its private message did not go out.
var errUserNotNotified = errors.New("the item is on the queue, but telling the user failed")

type TriageServiceImpl struct {
	ManagedThreadRepo repo.ManagedThreadRepo
	MessageRepo       repo.MessageRepo
	// InboxRepo has the user's messages as botmux's hook recorded them, before the CLI's transcript has them; nil
	// reads the stored messages only.
	InboxRepo repo.InboxRepo
	// MessageSyncService syncs the task's session just before Kowalski acts; nil reads what the round synced.
	MessageSyncService  service.MessageSyncService
	DirectionRepo       repo.DirectionRepo
	NotesStore          NotesStore
	TaskService         service.TaskService
	DecisionItemService service.DecisionItemService
	// UserMessenger sends the user the escalations in private, as the Kowalski bot.
	UserMessenger UserMessenger
	// UserOpenIDReader finds the user's open id in the Kowalski bot's app when the config does not give it.
	UserOpenIDReader AppUserOpenIDReader
	Asker            llm.Asker
	Events           EventPublisher
	// ImpactRecorder records what Kowalski did with each message for the worklog; nil records nothing.
	ImpactRecorder *ImpactRecorder
	Config         *model.Config
	Now            func() time.Time
}

type triageInput struct {
	Task      triageTask       `json:"task"`
	Direction *triageDirection `json:"direction,omitempty"`
	Thread    []*triageMessage `json:"thread"`
	Latest    *triageLatest    `json:"latest"`
}

type triageTask struct {
	Title  string `json:"title"`
	Goal   string `json:"goal"`
	Status string `json:"status"`
	// DeliveredAt is when the bot last delivered the task, empty when it never did.
	DeliveredAt    string `json:"deliveredAt"`
	AutoRoundCount int    `json:"autoRoundCount"`
	MaxAutoRounds  int    `json:"maxAutoRounds"`
}

type triageDirection struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Notes       string `json:"notes"`
}

type triageMessage struct {
	Sender string `json:"sender"`
	At     string `json:"at"`
	Text   string `json:"text"`
}

type triageLatest struct {
	At         string `json:"at"`
	UserAction string `json:"userAction"`
	Text       string `json:"text"`
}

type triageAnswer struct {
	Decision      string `json:"decision"`
	ReplyToWorker string `json:"reply_to_worker"`
	Basis         string `json:"basis"`
	UserAction    string `json:"user_action"`
	Headline      string `json:"headline"`
	Summary       string `json:"summary"`
	Urgent        bool   `json:"urgent"`
}

// triageCase is one task whose bot sent a final message Kowalski has not taken up.
type triageCase struct {
	thread *model.ManagedThread
	latest *model.SessionMessage
	// direction is nil when the task's direction is gone.
	direction   *model.Direction
	lastHumanAt time.Time
	// status is the task's status before Kowalski took the message up.
	status model.ManagedThreadStatus
	// newest is the newest message of the thread when Kowalski took the message up, nil for none.
	newest *model.Message
}

func (impl *TriageServiceImpl) Triage(ctx context.Context, limit int) (*model.TriageReport, error) {
	report := model.NewTriageReport()
	if limit <= 0 {
		return report, nil
	}
	threads, err := impl.ManagedThreadRepo.List(ctx, &model.ManagedThreadQuery{Statuses: model.OpenManagedThreadStatuses()})
	if err != nil {
		return nil, err
	}
	lastHumanAtMap, err := impl.MessageRepo.LatestHumanMessageTimes(ctx)
	if err != nil {
		return nil, err
	}
	directions, err := impl.DirectionRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	directionMap := xslices.ToMap(directions, func(d *model.Direction) (int64, *model.Direction) { return d.ID, d })
	var errs []error
	asked := 0
	settledBefore := impl.Now().Add(-model.AskWithoutFinalGrace)
	for _, thread := range threads {
		if thread.SessionID == "" {
			continue
		}
		latest, err := workerMessageToTake(ctx, impl.MessageRepo, thread.SessionID, settledBefore)
		if errors.Is(err, model.ErrNotFound) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if latest.ID == thread.LastTriageMessageID {
			continue
		}
		lastHumanAt, err := impl.lastHumanAt(ctx, thread.SessionID, lastHumanAtMap[thread.SessionID])
		if err != nil {
			errs = append(errs, err)
			continue
		}
		taken, err := impl.leaveToUser(ctx, report, thread, latest, lastHumanAt)
		if err != nil {
			errs = append(errs, err)
		}
		if taken {
			continue
		}
		if asked >= limit {
			report.Remaining++
			continue
		}
		asked++
		c := &triageCase{thread: thread, latest: latest, direction: directionMap[thread.DirectionID], lastHumanAt: lastHumanAt}
		if err := impl.triage(ctx, report, c); err != nil {
			errs = append(errs, fmt.Errorf("triage task %d: %w", thread.ID, err))
		}
	}
	return report, errors.Join(errs...)
}

// workerMessageToTake is the message of the task's bot Kowalski takes up, as model.WorkerMessageToTake picks it from the
// session's newest final answer and its newest message that asks the user to act, or model.ErrNotFound for neither.
func workerMessageToTake(ctx context.Context, messages repo.MessageRepo, sessionID string, settledBefore time.Time) (*model.SessionMessage, error) {
	final, err := messages.LastFinalSessionMessage(ctx, sessionID)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, err
	}
	asking, err := messages.LastUserActionSessionMessage(ctx, sessionID)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, err
	}
	if message := model.WorkerMessageToTake(final, asking, settledBefore); message != nil {
		return message, nil
	}
	return nil, fmt.Errorf("message of session %s to take up: %w", sessionID, model.ErrNotFound)
}

// lastHumanAt is when the user last wrote in the session: as stored, or as botmux's hook recorded it in the inbox,
// which has the user's message before the CLI's transcript does.
func (impl *TriageServiceImpl) lastHumanAt(ctx context.Context, sessionID string, stored time.Time) (time.Time, error) {
	if impl.InboxRepo == nil {
		return stored, nil
	}
	recorded, err := impl.InboxRepo.LastHumanMessageAt(ctx, sessionID)
	if err != nil {
		return time.Time{}, err
	}
	if recorded.After(stored) {
		return recorded, nil
	}
	return stored, nil
}

// leaveToUser leaves the bot's message to the user when the user answered it in the thread, which ends the rounds
// Kowalski answered alone, or when the user wrote in the thread within the quiet window and may still answer it.
func (impl *TriageServiceImpl) leaveToUser(ctx context.Context, report *model.TriageReport, thread *model.ManagedThread, latest *model.SessionMessage, lastHumanAt time.Time) (bool, error) {
	if lastHumanAt.After(latest.At) {
		report.HumanReplied++
		if err := thread.TakeHumanReply(latest.ID); err != nil {
			return true, err
		}
		if err := impl.ManagedThreadRepo.SaveState(ctx, thread); err != nil {
			return true, err
		}
		publish(impl.Events, model.NewEvent(model.EventTasksUpdated))
		return true, nil
	}
	if !lastHumanAt.IsZero() && impl.Now().Before(lastHumanAt.Add(impl.Config.EffectiveHumanQuietWindow())) {
		report.Deferred++
		return true, nil
	}
	return false, nil
}

func (impl *TriageServiceImpl) triage(ctx context.Context, report *model.TriageReport, c *triageCase) error {
	if err := impl.prepare(ctx, c); err != nil {
		return err
	}
	verdict, err := impl.decide(ctx, c)
	if err != nil {
		return err
	}
	if outdated, err := impl.recheck(ctx, report, c); err != nil || outdated {
		return err
	}
	verdict = verdict.Enforce(c.thread, impl.Config.EffectiveTriageMaxAutoRounds())
	if verdict.Forced {
		report.Forced++
	}
	err = impl.act(ctx, report, c, verdict)
	if err == nil || errors.Is(err, errUserNotNotified) {
		report.DecisionCounts[verdict.Decision]++
		impl.ImpactRecorder.RecordTriage(ctx, c.thread, c.latest, verdict)
	}
	return err
}

// recheck syncs the task's session again and reads the task and its thread again after the LLM decided, since the LLM
// takes long enough for the user to answer in the thread, for someone to send to or close the task, or for the bot to go
// on. Kowalski then drops the decision, so it never posts an answer or a push back, or tells the user about a message,
// that the thread has moved past: the user's message ends the rounds Kowalski answered alone, and the rest waits for the
// next round.
func (impl *TriageServiceImpl) recheck(ctx context.Context, report *model.TriageReport, c *triageCase) (bool, error) {
	if impl.MessageSyncService != nil {
		if err := impl.MessageSyncService.SyncSession(ctx, c.thread.SessionID); err != nil {
			return true, fmt.Errorf("sync the session before acting: %w", err)
		}
	}
	current, err := impl.ManagedThreadRepo.Get(ctx, c.thread.ID)
	if err != nil {
		return true, err
	}
	if !current.SameState(c.thread) {
		report.Superseded++
		return true, nil
	}
	lastHumanAtMap, err := impl.MessageRepo.LatestHumanMessageTimes(ctx)
	if err != nil {
		return true, err
	}
	lastHumanAt, err := impl.lastHumanAt(ctx, c.thread.SessionID, lastHumanAtMap[c.thread.SessionID])
	if err != nil {
		return true, err
	}
	if left, err := impl.leaveToUser(ctx, report, c.thread, c.latest, lastHumanAt); err != nil || left {
		return true, err
	}
	newest, err := impl.MessageRepo.ListNewestMessages(ctx, c.thread.SessionID, triageRecheckLimit)
	if err != nil {
		return true, err
	}
	if model.BotWentOn(newest, c.newest) {
		report.Superseded++
		return true, nil
	}
	return false, nil
}

// prepare takes a delivered task back to work, since its bot wrote again, and, when the user wrote in the thread since
// Kowalski last took a message up, ends the rounds Kowalski answered alone and stops waiting for the user; the task is
// stored before Kowalski posts.
func (impl *TriageServiceImpl) prepare(ctx context.Context, c *triageCase) error {
	c.status = c.thread.Status
	newest, err := impl.MessageRepo.ListNewestMessages(ctx, c.thread.SessionID, 1)
	if err != nil {
		return err
	}
	if len(newest) > 0 {
		c.newest = newest[len(newest)-1]
	}
	resumed, err := c.thread.Resume()
	if err != nil {
		return err
	}
	reset := false
	if c.thread.LastTriageMessageID != "" && (c.thread.AutoRoundCount > 0 || c.thread.Status == model.ManagedThreadWaitingUser) {
		last, err := impl.MessageRepo.GetSessionMessage(ctx, c.thread.SessionID, c.thread.LastTriageMessageID)
		if err != nil && !errors.Is(err, model.ErrNotFound) {
			return err
		}
		if last != nil && c.lastHumanAt.After(last.At) {
			reset = c.thread.TakeUserWrote()
		}
	}
	if !resumed && !reset {
		return nil
	}
	return impl.ManagedThreadRepo.SaveState(ctx, c.thread)
}

func (impl *TriageServiceImpl) decide(ctx context.Context, c *triageCase) (*model.TriageVerdict, error) {
	history, err := impl.MessageRepo.ListMessagesUpTo(ctx, c.latest, triageHistoryLimit)
	if err != nil {
		return nil, err
	}
	input := impl.buildInput(ctx, &model.TriageInput{
		Thread:        c.thread,
		Status:        c.status,
		Direction:     c.direction,
		History:       history,
		Latest:        c.latest,
		MaxAutoRounds: impl.Config.EffectiveTriageMaxAutoRounds(),
	})
	data, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("encode the task to triage: %w", err)
	}
	var answer triageAnswer
	scope := llm.CallScope{DirectionID: c.thread.DirectionID, SessionID: c.thread.SessionID}
	if err := impl.Asker.Ask(llm.WithCallScope(ctx, scope), triagePrompt+"\n\nInput:\n"+string(data), json.RawMessage(triageSchema), &answer); err != nil {
		return nil, fmt.Errorf("ask what the bot's message needs: %w", err)
	}
	return model.NewTriageVerdict(answer.Decision, answer.ReplyToWorker, answer.Basis, answer.UserAction, answer.Headline, answer.Summary, answer.Urgent)
}

func (impl *TriageServiceImpl) buildInput(ctx context.Context, in *model.TriageInput) *triageInput {
	input := &triageInput{
		Task: triageTask{
			Title:          in.Thread.TaskTitle,
			Goal:           in.Thread.TaskGoal,
			Status:         string(cmp.Or(in.Status, in.Thread.Status)),
			DeliveredAt:    formatOptionalTime(in.Thread.CompletedAt),
			AutoRoundCount: in.Thread.AutoRoundCount,
			MaxAutoRounds:  in.MaxAutoRounds,
		},
		Thread: make([]*triageMessage, 0, len(in.History)),
		Latest: &triageLatest{
			At:         in.Latest.At.Local().Format(triageTimeLayout),
			UserAction: in.Latest.Needs,
			Text:       model.TruncateText(in.Latest.Text, triageLatestMaxLetters),
		},
	}
	if in.Direction != nil {
		input.Direction = &triageDirection{Name: in.Direction.Name, Description: in.Direction.Description, Notes: impl.readNotes(ctx, in.Direction)}
	}
	for _, message := range in.History {
		if message.ID == in.Latest.ID {
			continue
		}
		input.Thread = append(input.Thread, &triageMessage{
			Sender: triageSender(message.Sender),
			At:     message.At.Local().Format(triageTimeLayout),
			Text:   model.TruncateText(message.Text, triageMessageMaxLetters),
		})
	}
	return input
}

// readNotes gives the start of the notes and the notes rules; notes it can not read are left out, since the thread may be
// enough.
func (impl *TriageServiceImpl) readNotes(ctx context.Context, direction *model.Direction) string {
	return notesForLLM(ctx, impl.NotesStore, direction, triageNotesMaxLetters, triageRulesMaxLetters)
}

// notesForLLM gives the start of the direction's notes, where the status is, then the notes rules, each cut to its
// letters; notes that can not be read give an empty text.
func notesForLLM(ctx context.Context, store NotesStore, direction *model.Direction, bodyLetters, rulesLetters int) string {
	if direction.NotesFile == "" || store == nil {
		return ""
	}
	file, err := store.Read(ctx, direction.NotesFile)
	if err != nil {
		return ""
	}
	notes := model.ParseDirectionNotes(file.Body)
	text := model.AbbreviateText(notes.Body, bodyLetters)
	if notes.Rules != "" {
		text += notesRulesHeading + model.AbbreviateText(notes.Rules, rulesLetters)
	}
	return text
}

func formatOptionalTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.Local().Format(triageTimeLayout)
}

func triageSender(sender string) string {
	switch sender {
	case model.SenderHuman:
		return triageSenderUser
	case model.SenderSession:
		return triageSenderWorker
	case model.SenderBot:
		return model.SenderBot
	}
	return triageSenderSystemString
}

func (impl *TriageServiceImpl) act(ctx context.Context, report *model.TriageReport, c *triageCase, verdict *model.TriageVerdict) error {
	switch verdict.Decision {
	case model.TriageAutoAnswer, model.TriagePushBack:
		return impl.sendToWorker(ctx, c, verdict)
	case model.TriageEscalate:
		return impl.escalate(ctx, report, c, verdict)
	case model.TriageComplete:
		if err := c.thread.Complete(c.latest.ID, impl.Now()); err != nil {
			return err
		}
	default:
		if err := c.thread.MarkTriaged(c.latest.ID); err != nil {
			return err
		}
	}
	if err := impl.ManagedThreadRepo.SaveState(ctx, c.thread); err != nil {
		return err
	}
	publish(impl.Events, model.NewEvent(model.EventTasksUpdated))
	return impl.DecisionItemService.SettleByKowalski(ctx, c.latest.SessionID, c.latest.ID)
}

// sendToWorker posts the answer or the push back in the thread, then counts the round, so a post that fails is tried
// again next round.
func (impl *TriageServiceImpl) sendToWorker(ctx context.Context, c *triageCase, verdict *model.TriageVerdict) error {
	sent, err := impl.TaskService.Send(ctx, strconv.FormatInt(c.thread.ID, 10), &model.TaskSend{Kind: verdict.SendKind(), Text: verdict.WorkerMessage()})
	if err != nil {
		return err
	}
	if _, err := sent.Thread.RecordAutoRound(c.latest.ID); err != nil {
		return err
	}
	if err := impl.ManagedThreadRepo.SaveState(ctx, sent.Thread); err != nil {
		return fmt.Errorf("message %s is posted to task %d, but counting the round failed: %w", sent.MessageID, c.thread.ID, err)
	}
	*c.thread = *sent.Thread
	return impl.DecisionItemService.SettleByKowalski(ctx, c.latest.SessionID, c.latest.ID)
}

// escalate puts the message on the user's queue, where the user takes it up on the dashboard. Only an urgent item also
// reaches the user in private as the Kowalski bot, so that the private chat holds only what can not wait; an urgent
// notice that does not go out leaves the item to the urgent notices.
func (impl *TriageServiceImpl) escalate(ctx context.Context, report *model.TriageReport, c *triageCase, verdict *model.TriageVerdict) error {
	item, err := impl.DecisionItemService.Escalate(ctx, verdict.DecisionItem(c.latest, c.thread, impl.Now()))
	if err != nil {
		return err
	}
	if err := c.thread.WaitForUser(c.latest.ID); err != nil {
		return err
	}
	if err := impl.ManagedThreadRepo.SaveState(ctx, c.thread); err != nil {
		return err
	}
	publish(impl.Events, model.NewEvent(model.EventTasksUpdated))
	if !item.Urgent {
		return nil
	}
	notified, err := impl.notifyUser(ctx, c, verdict, item.MessageLink)
	if err != nil {
		err = fmt.Errorf("%w: %w", errUserNotNotified, err)
	}
	if notified {
		report.UserNotified++
		err = impl.DecisionItemService.RecordUrgentSent(ctx, item.SessionID, item.MessageID)
	}
	publish(impl.Events, model.NewUrgentRaisedEvent(1))
	return err
}

func (impl *TriageServiceImpl) notifyUser(ctx context.Context, c *triageCase, verdict *model.TriageVerdict, messageLink string) (bool, error) {
	if impl.Config.KowalskiBotAppID == "" || impl.UserMessenger == nil {
		return false, nil
	}
	userOpenID := impl.kowalskiUserOpenID()
	if userOpenID == "" {
		return false, fmt.Errorf("%w: task %d waits for you, but kow can not tell your open id in the Kowalski bot's app", model.ErrNoKowalskiUser, c.thread.ID)
	}
	directionName := ""
	if c.direction != nil {
		directionName = c.direction.Name
	}
	notice := verdict.UserNotice(c.thread, directionName, c.latest, messageLink)
	if err := impl.UserMessenger.SendToUser(ctx, impl.Config.KowalskiBotAppID, userOpenID, notice); err != nil {
		return false, err
	}
	return true, nil
}

// kowalskiUserOpenID is the user's open id in the Kowalski bot's app: the one the config gives, else the one botmux
// recorded for that app, else user_open_id, which is right when the Kowalski bot is the bot of user_open_id's app.
func (impl *TriageServiceImpl) kowalskiUserOpenID() string {
	if impl.Config.KowalskiUserOpenID != "" {
		return impl.Config.KowalskiUserOpenID
	}
	var recorded string
	if impl.UserOpenIDReader != nil {
		recorded, _ = impl.UserOpenIDReader.ReadAppUserOpenID(impl.Config.KowalskiBotAppID, impl.Config.UserOpenID)
	}
	return cmp.Or(recorded, impl.Config.UserOpenID)
}
