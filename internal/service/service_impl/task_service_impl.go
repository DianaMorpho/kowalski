package service_impl

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/repo"
	"github.com/DianaMorpho/kowalski/internal/service"
)

//go:embed task_route_prompt.md
var taskRoutePrompt string

const (
	taskRouteSchema = `{
  "type": "object",
  "properties": {
    "action": {"type": "string", "enum": ["reuse_active", "reopen_closed", "new_task"]},
    "task_number": {"type": "integer"},
    "bot": {"type": "integer"},
    "reason": {"type": "string"}
  },
  "additionalProperties": false,
  "required": ["action", "task_number", "bot", "reason"]
}`
	singleBotReason     = "只配置了这一个干活 Bot"
	routeGoalMaxLetters = 400
	routeTimeLayout     = "2006-01-02 15:04"
	routeNewestMessages = 1
)

type TaskServiceImpl struct {
	ManagedThreadRepo repo.ManagedThreadRepo
	// MessageRepo tells whether someone wrote in a delivered task's session, and when a session last worked.
	MessageRepo repo.MessageRepo
	// TokenUsageRepo tells how long the sessions' contexts grew; nil weighs the earlier tasks without it.
	TokenUsageRepo repo.TokenUsageRepo
	DirectionRepo  repo.DirectionRepo
	// BotProfileRepo lists the bots from bot_profiles.json when config.json lists none.
	BotProfileRepo repo.BotProfileRepo
	// DirectionService puts the bot's session in the task's direction.
	DirectionService    service.DirectionService
	DecisionItemService service.DecisionItemService
	NotesStore          NotesStore
	Messenger           ThreadMessenger
	Recycler            SessionRecycler
	SessionLister       SessionLister
	OpenIDReader        BotOpenIDReader
	Asker               llm.Asker
	// HandoffAsker distills the brief of a session's work that a handoff gives a new task; nil hands the work off with
	// the brief Kowalski builds from the session's newest final answers.
	HandoffAsker llm.Asker
	Events       EventPublisher
	// ImpactRecorder records where Route and Handoff sent each task for the worklog; nil records nothing.
	ImpactRecorder *ImpactRecorder
	Config         *model.Config
	Now            func() time.Time
}

type routeInput struct {
	Task       string            `json:"task"`
	Direction  *routeDirection   `json:"direction,omitempty"`
	Candidates []*routeCandidate `json:"candidates,omitempty"`
	Bots       []*routeBot       `json:"bots"`
}

type routeDirection struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// routeCandidate is an earlier task the LLM weighs, by its number: the task's work, its session's prompt cache and how
// long its context grew.
type routeCandidate struct {
	Number            int    `json:"number"`
	Title             string `json:"title"`
	Goal              string `json:"goal"`
	Status            string `json:"status"`
	Bot               string `json:"bot"`
	LastActivityAt    string `json:"lastActivityAt"`
	IdleMinutes       int    `json:"idleMinutes"`
	CacheWarm         bool   `json:"cacheWarm"`
	Turns             int64  `json:"turns"`
	TotalTokens       int64  `json:"totalTokens"`
	InputTokens       int64  `json:"inputTokens"`
	CacheReadTokens   int64  `json:"cacheReadTokens"`
	CacheCreateTokens int64  `json:"cacheCreateTokens"`
	OutputTokens      int64  `json:"outputTokens"`
	Model             string `json:"model"`
}

type routeBot struct {
	Number      int      `json:"number"`
	Name        string   `json:"name"`
	Harness     string   `json:"harness"`
	Provider    string   `json:"provider"`
	Strengths   []string `json:"strengths"`
	Description string   `json:"description"`
}

type routeAnswer struct {
	Action     string `json:"action"`
	TaskNumber int    `json:"task_number"`
	Bot        int    `json:"bot"`
	Reason     string `json:"reason"`
}

func (impl *TaskServiceImpl) Route(ctx context.Context, task, directionName string) (*model.BotRoute, error) {
	if strings.TrimSpace(task) == "" {
		return nil, model.ErrEmptyTaskGoal
	}
	profiles, err := impl.botProfiles(ctx)
	if err != nil {
		return nil, err
	}
	var direction *model.Direction
	var candidates []*model.RouteCandidate
	if directionName != "" {
		if direction, err = impl.DirectionRepo.GetByName(ctx, directionName); err != nil {
			return nil, err
		}
		if candidates, err = impl.routeCandidates(ctx, direction); err != nil {
			return nil, err
		}
	}
	route, err := impl.route(ctx, profiles, task, direction, candidates)
	if err != nil {
		return nil, err
	}
	impl.ImpactRecorder.RecordRoute(ctx, route, direction)
	return route, nil
}

// routeCandidates are the earlier tasks of the direction that may take a new task on, weighed by what Kowalski stored:
// the newest message of each session and the usage it counted, so routing calls no botmux.
func (impl *TaskServiceImpl) routeCandidates(ctx context.Context, direction *model.Direction) ([]*model.RouteCandidate, error) {
	threads, err := impl.ManagedThreadRepo.List(ctx, &model.ManagedThreadQuery{DirectionID: direction.ID, Statuses: model.AllManagedThreadStatuses()})
	if err != nil {
		return nil, err
	}
	now := impl.Now()
	threads = xslices.Filter(threads, func(thread *model.ManagedThread) bool { return model.IsRouteCandidate(thread, now) })
	if len(threads) == 0 {
		return nil, nil
	}
	snapshotsMap, err := impl.sessionSnapshots(ctx, threads)
	if err != nil {
		return nil, err
	}
	candidates := make([]*model.RouteCandidate, 0, len(threads))
	for _, thread := range threads {
		newest, err := impl.newestMessage(ctx, thread)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, model.NewRouteCandidate(thread, newest, snapshotsMap[thread.SessionID], now))
	}
	return model.RankRouteCandidates(candidates), nil
}

func (impl *TaskServiceImpl) sessionSnapshots(ctx context.Context, threads []*model.ManagedThread) (map[string][]*model.SessionTokenSnapshot, error) {
	sessionIDs := xslices.Filter(xslices.Map(threads, func(thread *model.ManagedThread) string { return thread.SessionID }), func(id string) bool { return id != "" })
	if impl.TokenUsageRepo == nil || len(sessionIDs) == 0 {
		return nil, nil
	}
	return impl.TokenUsageRepo.ListSessionSnapshots(ctx, sessionIDs)
}

// newestMessage is the newest message of the task's session, nil when it has none or Kowalski reads no messages.
func (impl *TaskServiceImpl) newestMessage(ctx context.Context, thread *model.ManagedThread) (*model.Message, error) {
	if thread.SessionID == "" || impl.MessageRepo == nil {
		return nil, nil
	}
	newest, err := impl.MessageRepo.ListNewestMessages(ctx, thread.SessionID, routeNewestMessages)
	if err != nil || len(newest) == 0 {
		return nil, err
	}
	return newest[len(newest)-1], nil
}

// route asks the LLM only when it has a choice; the candidates and the bots go in and come back as numbers, so the
// answer can not name a task or a bot that is not there.
func (impl *TaskServiceImpl) route(ctx context.Context, profiles []*model.BotProfile, task string, direction *model.Direction, candidates []*model.RouteCandidate) (*model.BotRoute, error) {
	if len(profiles) == 1 && len(candidates) == 0 {
		return model.SingleBotRoute(profiles[0], singleBotReason), nil
	}
	input := &routeInput{Task: task, Bots: make([]*routeBot, 0, len(profiles))}
	scope := llm.CallScope{}
	if direction != nil {
		input.Direction = &routeDirection{Name: direction.Name, Description: direction.Description}
		scope.DirectionID = direction.ID
	}
	for i, candidate := range candidates {
		input.Candidates = append(input.Candidates, toRouteCandidate(i+1, candidate))
	}
	for i, profile := range profiles {
		input.Bots = append(input.Bots, &routeBot{
			Number:      i + 1,
			Name:        profile.DisplayName(),
			Harness:     profile.Harness,
			Provider:    profile.Provider,
			Strengths:   append([]string{}, profile.Strengths...),
			Description: profile.Description,
		})
	}
	data, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("encode the tasks and bots to route to: %w", err)
	}
	var answer routeAnswer
	if err := impl.Asker.Ask(llm.WithCallScope(ctx, scope), taskRoutePrompt+"\n\nInput:\n"+string(data), json.RawMessage(taskRouteSchema), &answer); err != nil {
		return nil, fmt.Errorf("ask where the task goes: %w", err)
	}
	choice := &model.RouteChoice{Action: answer.Action, TaskNumber: answer.TaskNumber, BotNumber: answer.Bot, Reason: answer.Reason}
	return choice.Route(candidates, profiles)
}

func toRouteCandidate(number int, candidate *model.RouteCandidate) *routeCandidate {
	thread, tokens := candidate.Task, candidate.Tokens
	return &routeCandidate{
		Number:            number,
		Title:             thread.TaskTitle,
		Goal:              model.AbbreviateText(thread.TaskGoal, routeGoalMaxLetters),
		Status:            string(thread.Status),
		Bot:               thread.WorkerBotName,
		LastActivityAt:    candidate.LastActivityAt.Local().Format(routeTimeLayout),
		IdleMinutes:       candidate.IdleMinutes(),
		CacheWarm:         candidate.CacheWarm(),
		Turns:             candidate.Turns,
		TotalTokens:       tokens.Total(),
		InputTokens:       tokens.Input,
		CacheReadTokens:   tokens.CacheRead,
		CacheCreateTokens: tokens.CacheCreate,
		OutputTokens:      tokens.Output,
		Model:             candidate.Model,
	}
}

func (impl *TaskServiceImpl) Start(ctx context.Context, start *model.TaskStart) (*model.TaskStarted, error) {
	if err := impl.Config.CheckTaskDelegation(); err != nil {
		return nil, err
	}
	direction, err := impl.DirectionRepo.GetByName(ctx, start.Direction)
	if err != nil {
		return nil, err
	}
	profiles, err := impl.botProfiles(ctx)
	if err != nil {
		return nil, err
	}
	started := &model.TaskStarted{}
	var worker *model.BotProfile
	if start.BotRef != "" {
		worker, err = model.FindBotProfile(profiles, start.BotRef)
	} else if started.Route, err = impl.route(ctx, profiles, start.RouteText(), direction, nil); err == nil {
		worker = started.Route.Bot
	}
	if err != nil {
		return nil, err
	}
	if err := impl.takeOpenID(worker); err != nil {
		return nil, err
	}
	brief := start.Brief(direction, impl.notesRef(ctx, direction), cmp.Or(start.WorkingDir, worker.DefaultWorkingDir))
	opened, err := impl.Messenger.StartThread(ctx, &model.ThreadPost{
		SenderBotAppID: impl.Config.KowalskiBotAppID,
		ChatID:         impl.Config.WorkChatID,
		Worker:         worker,
		Text:           brief,
	})
	if err != nil {
		return nil, err
	}
	started.Thread = model.NewManagedThread(direction, start, worker, impl.Config.WorkChatID, opened)
	if err := impl.ManagedThreadRepo.Create(ctx, started.Thread); err != nil {
		return nil, fmt.Errorf("the thread with root message %s is open in the chat, but storing its task failed: %w", opened.RootMessageID, err)
	}
	impl.claimNow(ctx, started.Thread)
	publish(impl.Events, model.NewEvent(model.EventTasksUpdated))
	return started, nil
}

// notesRef points the bot to the direction's notes and gives the start of them; the notes are read best effort, since
// the bot can read the file itself.
func (impl *TaskServiceImpl) notesRef(ctx context.Context, direction *model.Direction) model.DirectionNotesRef {
	if direction.NotesFile == "" {
		return model.DirectionNotesRef{}
	}
	ref := model.DirectionNotesRef{Path: impl.NotesStore.Path(direction.NotesFile)}
	if file, err := impl.NotesStore.Read(ctx, direction.NotesFile); err == nil {
		ref.Excerpt = file.Body
	}
	return ref
}

func (impl *TaskServiceImpl) Send(ctx context.Context, ref string, send *model.TaskSend) (*model.TaskSent, error) {
	if strings.TrimSpace(send.Text) == "" {
		return nil, model.ErrEmptyTaskMessage
	}
	if impl.Config.KowalskiBotAppID == "" {
		return nil, model.ErrNoKowalskiBot
	}
	thread, err := impl.find(ctx, ref)
	if err != nil {
		return nil, err
	}
	sent := &model.TaskSent{Thread: thread, Kind: send.Kind}
	if send.Reopen {
		if sent.Reopening, err = impl.reopen(ctx, thread); err != nil {
			return nil, err
		}
	}
	if err := thread.RecordSend(send.Kind); err != nil {
		return nil, err
	}
	if send.Kind == model.SendUserReply {
		if err := impl.takeUserReply(ctx, thread); err != nil {
			return nil, err
		}
	}
	worker, err := impl.workerOf(ctx, thread)
	if err != nil {
		return nil, err
	}
	if sent.MessageID, err = impl.Messenger.SendToThread(ctx, &model.ThreadPost{
		SenderBotAppID: impl.Config.KowalskiBotAppID,
		ChatID:         thread.ChatID,
		RootMessageID:  thread.ThreadRootID,
		Worker:         worker,
		Text:           send.Kind.Message(send.Text),
	}); err != nil {
		return nil, err
	}
	if err := impl.ManagedThreadRepo.SaveState(ctx, thread); err != nil {
		return nil, fmt.Errorf("message %s is posted to task %d, but storing the task failed: %w", sent.MessageID, thread.ID, err)
	}
	publish(impl.Events, model.NewEvent(model.EventTasksUpdated))
	if send.Kind == model.SendUserReply && thread.SessionID != "" {
		if sent.HandledItems, err = impl.DecisionItemService.HandleSessionItems(ctx, thread.SessionID); err != nil {
			return nil, fmt.Errorf("message %s is posted to task %d, but marking the pending decision items of its session handled failed: %w", sent.MessageID, thread.ID, err)
		}
	}
	return sent, nil
}

func (impl *TaskServiceImpl) Reopen(ctx context.Context, ref string) (*model.TaskReopening, error) {
	thread, err := impl.find(ctx, ref)
	if err != nil {
		return nil, err
	}
	return impl.reopen(ctx, thread)
}

// reopen resumes the session of a closed task before the task goes back to work, so the task is never at work with a
// session botmux keeps closed; a session botmux resumed for a task another kow changed meanwhile waits for the next
// message in its thread.
func (impl *TaskServiceImpl) reopen(ctx context.Context, thread *model.ManagedThread) (*model.TaskReopening, error) {
	reopening := &model.TaskReopening{Thread: thread, From: thread.Status}
	if thread.Status == model.ManagedThreadClosed && thread.SessionID != "" {
		var err error
		if reopening.SessionResumed, err = impl.Recycler.ResumeSession(ctx, thread.SessionID); err != nil {
			return nil, err
		}
	}
	if !thread.Reopen(impl.Now()) {
		return reopening, nil
	}
	if err := impl.ManagedThreadRepo.SaveReopened(ctx, thread, reopening.From); err != nil {
		return nil, fmt.Errorf("reopen task %d: %w", thread.ID, err)
	}
	publish(impl.Events, model.NewEvent(model.EventTasksUpdated))
	return reopening, nil
}

// takeUserReply takes the user's reply as the answer to the bot's message Kowalski would take up next, like a reply the
// user writes in the thread, so Kowalski does not take that message up after the user answered it.
func (impl *TaskServiceImpl) takeUserReply(ctx context.Context, thread *model.ManagedThread) error {
	if thread.SessionID == "" || impl.MessageRepo == nil {
		return nil
	}
	latest, err := workerMessageToTake(ctx, impl.MessageRepo, thread.SessionID, impl.Now())
	if errors.Is(err, model.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return thread.TakeHumanReply(latest.ID)
}

// workerOf is the profile of the task's bot, with the open id the mention needs; a bot that left the profiles keeps
// the name the task stored.
func (impl *TaskServiceImpl) workerOf(ctx context.Context, thread *model.ManagedThread) (*model.BotProfile, error) {
	profiles, _ := impl.botProfiles(ctx)
	worker := thread.WorkerOf(profiles)
	if err := impl.takeOpenID(worker); err != nil {
		return nil, err
	}
	return worker, nil
}

func (impl *TaskServiceImpl) Refer(ctx context.Context, ref string, externalRef model.ExternalRef) (*model.ManagedThread, error) {
	thread, err := impl.find(ctx, ref)
	if err != nil {
		return nil, err
	}
	thread.Refer(externalRef)
	if err := impl.ManagedThreadRepo.SaveExternalRef(ctx, thread); err != nil {
		return nil, err
	}
	publish(impl.Events, model.NewEvent(model.EventTasksUpdated))
	return thread, nil
}

func (impl *TaskServiceImpl) Close(ctx context.Context, ref, reason string) (*model.TaskClosure, error) {
	thread, err := impl.find(ctx, ref)
	if err != nil {
		return nil, err
	}
	closure := &model.TaskClosure{Thread: thread}
	if !thread.IsOpen() {
		closure.AlreadyClosed = true
		return closure, nil
	}
	if thread.SessionID == "" {
		impl.claimNow(ctx, thread)
	}
	if thread.SessionID != "" {
		if closure.SessionClosed, err = impl.Recycler.CloseSession(ctx, thread.SessionID); err != nil {
			return nil, err
		}
	}
	thread.Close(reason, impl.Now())
	if err := impl.ManagedThreadRepo.SaveState(ctx, thread); err != nil {
		return nil, fmt.Errorf("the session of task %d is closed, but storing the task failed: %w", thread.ID, err)
	}
	publish(impl.Events, model.NewEvent(model.EventTasksUpdated))
	if thread.SessionID != "" {
		if closure.ClosedItems, err = impl.DecisionItemService.CloseSessionItems(ctx, thread.SessionID); err != nil {
			return closure, fmt.Errorf("task %d is closed, but closing the decision items of its session failed: %w", thread.ID, err)
		}
	}
	return closure, nil
}

func (impl *TaskServiceImpl) RecycleDueTasks(ctx context.Context) (*model.RecycleReport, error) {
	threads, err := impl.ManagedThreadRepo.List(ctx, &model.ManagedThreadQuery{Statuses: []model.ManagedThreadStatus{model.ManagedThreadCompleted}})
	if err != nil {
		return nil, err
	}
	report := &model.RecycleReport{}
	var errs []error
	for _, thread := range threads {
		resumed, err := impl.resumeWritten(ctx, thread)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if resumed {
			report.Resumed = append(report.Resumed, thread)
			continue
		}
		if impl.Now().Before(thread.RecycleAt(impl.Config.EffectiveRecycleDelay())) {
			continue
		}
		closure, err := impl.Close(ctx, strconv.FormatInt(thread.ID, 10), model.AutoRecycleReason)
		if err != nil {
			errs = append(errs, fmt.Errorf("recycle task %d: %w", thread.ID, err))
		}
		if closure != nil && !closure.AlreadyClosed {
			report.Closed = append(report.Closed, closure)
		}
	}
	if len(report.Resumed) > 0 {
		publish(impl.Events, model.NewEvent(model.EventTasksUpdated))
	}
	return report, errors.Join(errs...)
}

// resumeWritten takes the delivered task back to work when the user asked more or the bot went on after the delivery.
func (impl *TaskServiceImpl) resumeWritten(ctx context.Context, thread *model.ManagedThread) (bool, error) {
	if thread.SessionID == "" || impl.MessageRepo == nil {
		return false, nil
	}
	newest, err := impl.MessageRepo.ListNewestMessages(ctx, thread.SessionID, 1)
	if err != nil {
		return false, fmt.Errorf("read the newest message of task %d: %w", thread.ID, err)
	}
	if len(newest) == 0 || !thread.HasMessageSince(newest[0]) {
		return false, nil
	}
	if _, err := thread.Resume(); err != nil {
		return false, err
	}
	if err := impl.ManagedThreadRepo.SaveState(ctx, thread); err != nil {
		return false, fmt.Errorf("take task %d back to work: %w", thread.ID, err)
	}
	return true, nil
}

func (impl *TaskServiceImpl) FindOpenBySession(ctx context.Context, sessionID string) (*model.ManagedThread, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("task of an empty session: %w", model.ErrNotFound)
	}
	thread, err := impl.ManagedThreadRepo.GetBySessionID(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if !thread.IsOpen() {
		return nil, fmt.Errorf("open task of session %s: %w", sessionID, model.ErrNotFound)
	}
	return thread, nil
}

func (impl *TaskServiceImpl) List(ctx context.Context, query *model.ManagedThreadQuery) ([]*model.ManagedThread, error) {
	return impl.ManagedThreadRepo.List(ctx, query)
}

func (impl *TaskServiceImpl) ClaimSessions(ctx context.Context, sessions []*model.Session) ([]*model.ManagedThread, error) {
	threads, err := impl.ManagedThreadRepo.List(ctx, &model.ManagedThreadQuery{Statuses: model.OpenManagedThreadStatuses(), Unclaimed: true})
	if err != nil || len(threads) == 0 {
		return nil, err
	}
	return impl.claim(ctx, threads, sessions)
}

// claimNow binds the task's session when botmux already runs it, which leaves the rest to the next sync when botmux can
// not be read.
func (impl *TaskServiceImpl) claimNow(ctx context.Context, thread *model.ManagedThread) {
	sessions, _, err := impl.SessionLister.List(ctx)
	if err != nil {
		return
	}
	_, _ = impl.claim(ctx, []*model.ManagedThread{thread}, sessions)
}

func (impl *TaskServiceImpl) claim(ctx context.Context, threads []*model.ManagedThread, sessions []*model.Session) ([]*model.ManagedThread, error) {
	var claimed []*model.ManagedThread
	var errs []error
	var directionNameMap map[int64]string
	for _, thread := range threads {
		session, found := thread.Claim(sessions)
		if !found {
			continue
		}
		// Another kow may have bound the task meanwhile; the stored session stays.
		if stored, err := impl.ManagedThreadRepo.SaveClaim(ctx, thread); !stored {
			errs = append(errs, err)
			continue
		}
		claimed = append(claimed, thread)
		if directionNameMap == nil {
			var err error
			if directionNameMap, err = impl.directionNames(ctx); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if name, found := directionNameMap[thread.DirectionID]; found {
			if _, err := impl.DirectionService.Assign(ctx, name, session.ID); err != nil {
				errs = append(errs, fmt.Errorf("put session %s of task %d in direction %q: %w", session.ID, thread.ID, name, err))
			}
		}
	}
	if len(claimed) > 0 {
		publish(impl.Events, model.NewEvent(model.EventTasksUpdated))
	}
	return claimed, errors.Join(errs...)
}

func (impl *TaskServiceImpl) directionNames(ctx context.Context) (map[int64]string, error) {
	directions, err := impl.DirectionRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	return xslices.ToMap(directions, func(d *model.Direction) (int64, string) { return d.ID, d.Name }), nil
}

// find takes the task's id, the root message id of its thread or its session id.
func (impl *TaskServiceImpl) find(ctx context.Context, ref string) (*model.ManagedThread, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, model.ErrEmptyTaskRef
	}
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		return impl.ManagedThreadRepo.Get(ctx, id)
	}
	thread, err := impl.ManagedThreadRepo.GetByThreadRootID(ctx, ref)
	if !errors.Is(err, model.ErrNotFound) {
		return thread, err
	}
	return impl.ManagedThreadRepo.GetBySessionID(ctx, ref)
}

// botProfiles are the profiles config.json lists, else the ones of bot_profiles.json, as copies the service may fill.
func (impl *TaskServiceImpl) botProfiles(ctx context.Context) ([]*model.BotProfile, error) {
	profiles := impl.Config.BotProfiles
	if len(profiles) == 0 && impl.BotProfileRepo != nil {
		var err error
		if profiles, err = impl.BotProfileRepo.List(ctx); err != nil {
			return nil, err
		}
		if err := model.ValidateBotProfiles(profiles); err != nil {
			return nil, err
		}
	}
	if len(profiles) == 0 {
		return nil, model.ErrNoBotProfiles
	}
	return xslices.Map(profiles, func(profile *model.BotProfile) *model.BotProfile {
		clone := *profile
		return &clone
	}), nil
}

// takeOpenID fills the open id the Kowalski bot's app gives the worker, from what botmux recorded, when the profile
// has none.
func (impl *TaskServiceImpl) takeOpenID(worker *model.BotProfile) error {
	if worker.OpenID != "" {
		return nil
	}
	openIDMap, err := impl.OpenIDReader.ReadBotOpenIDs(impl.Config.KowalskiBotAppID)
	if err != nil {
		return err
	}
	return worker.TakeOpenID(openIDMap)
}
