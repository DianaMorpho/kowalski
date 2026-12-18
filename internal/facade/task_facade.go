package facade

import (
	"context"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type WorkerBotView struct {
	AppID string `json:"appId"`
	Name  string `json:"name"`
}

type TaskView struct {
	TaskID         int64          `json:"taskId"`
	Direction      string         `json:"direction"`
	Title          string         `json:"title"`
	Goal           string         `json:"goal"`
	Status         string         `json:"status"`
	WorkerBot      *WorkerBotView `json:"workerBot"`
	ChatID         string         `json:"chatId"`
	ThreadRootID   string         `json:"threadRootId"`
	ThreadID       string         `json:"threadId,omitempty"`
	ThreadLink     string         `json:"threadLink,omitempty"`
	SessionID      string         `json:"sessionId,omitempty"`
	ExternalRef    string         `json:"externalRef,omitempty"`
	AutoRoundCount int            `json:"autoRoundCount"`
	CloseReason    string         `json:"closeReason,omitempty"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
	CompletedAt    time.Time      `json:"completedAt,omitzero"`
	ClosedAt       time.Time      `json:"closedAt,omitzero"`
}

// BotRouteView is where a task goes: a new thread with Bot, or the earlier task TaskID, whose bot is Bot.
type BotRouteView struct {
	// Action is new_task, reuse_active or reopen_closed.
	Action string         `json:"action"`
	Bot    *WorkerBotView `json:"bot"`
	// TaskID, TaskTitle, TaskStatus and ThreadLink name the earlier task that takes the task on; absent for a new task.
	TaskID     int64  `json:"taskId,omitempty"`
	TaskTitle  string `json:"taskTitle,omitempty"`
	TaskStatus string `json:"taskStatus,omitempty"`
	ThreadLink string `json:"threadLink,omitempty"`
	Reason     string `json:"reason"`
	ByLLM      bool   `json:"byLlm"`
	// Candidates are the earlier tasks of the direction Kowalski weighed, most recently active first.
	Candidates []*RouteCandidateView `json:"candidates,omitempty"`
}

type RouteCandidateView struct {
	TaskID         int64     `json:"taskId"`
	Title          string    `json:"title"`
	Status         string    `json:"status"`
	Bot            string    `json:"bot"`
	ThreadLink     string    `json:"threadLink,omitempty"`
	LastActivityAt time.Time `json:"lastActivityAt"`
	IdleMinutes    int       `json:"idleMinutes"`
	CacheWarm      bool      `json:"cacheWarm"`
	Turns          int64     `json:"turns"`
	TotalTokens    int64     `json:"totalTokens"`
	Model          string    `json:"model,omitempty"`
}

type TaskStartView struct {
	*TaskView
	// Route is why Kowalski picked the bot, absent when the bot was named.
	Route *BotRouteView `json:"route,omitempty"`
}

type TaskSendView struct {
	*TaskView
	Kind      string `json:"kind"`
	MessageID string `json:"messageId"`
	// Reopened says the send took a delivered or closed task back to work first, and SessionResumed that botmux
	// resumed its closed session.
	Reopened       bool `json:"reopened,omitempty"`
	SessionResumed bool `json:"sessionResumed,omitempty"`
	// HandledItems counts the pending decision items of the session the user's reply marked handled.
	HandledItems int `json:"handledItems,omitempty"`
}

type TaskReopenView struct {
	*TaskView
	// From is the status the task had; a task at work keeps it and is not Reopened.
	From           string `json:"from"`
	Reopened       bool   `json:"reopened"`
	SessionResumed bool   `json:"sessionResumed"`
}

type TaskCloseView struct {
	*TaskView
	AlreadyClosed bool `json:"alreadyClosed"`
	SessionClosed bool `json:"sessionClosed"`
	ClosedItems   int  `json:"closedItems"`
}

// TaskStartInput is a task to hand to a bot; an empty Bot lets Kowalski pick one.
type TaskStartInput struct {
	Direction    string `json:"direction"`
	Title        string `json:"title"`
	Goal         string `json:"goal"`
	Bot          string `json:"bot"`
	WorkingDir   string `json:"workingDir"`
	ExtraContext string `json:"extraContext"`
	// ExternalRef ties the task to an item outside Kowalski; empty ties it to nothing.
	ExternalRef string `json:"externalRef"`
}

// TaskSendInput is a message to the bot of a task: Kind is context, answer, pushback or user_reply, empty for context,
// and Reopen takes a delivered or closed task back to work first.
type TaskSendInput struct {
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Reopen bool   `json:"reopen"`
}

type TaskFacade struct {
	TaskService service.TaskService
	// DirectionService names the direction of each task.
	DirectionService service.DirectionService
}

func (f *TaskFacade) Route(ctx context.Context, task, direction string) (*BotRouteView, error) {
	route, err := f.TaskService.Route(ctx, strings.TrimSpace(task), strings.TrimSpace(direction))
	if err != nil {
		return nil, err
	}
	return toBotRouteView(route), nil
}

func (f *TaskFacade) Start(ctx context.Context, input *TaskStartInput) (*TaskStartView, error) {
	start, err := model.NewTaskStart(input.Direction, input.Title, input.Goal, input.Bot, input.WorkingDir, input.ExtraContext)
	if err != nil {
		return nil, err
	}
	if start.ExternalRef, err = model.ParseExternalRef(input.ExternalRef); err != nil {
		return nil, err
	}
	started, err := f.TaskService.Start(ctx, start)
	if err != nil {
		return nil, err
	}
	view := &TaskStartView{TaskView: toTaskView(started.Thread, start.Direction)}
	if started.Route != nil {
		view.Route = toBotRouteView(started.Route)
	}
	return view, nil
}

func (f *TaskFacade) Send(ctx context.Context, ref string, input *TaskSendInput) (*TaskSendView, error) {
	sendKind, err := model.ParseSendKind(input.Kind)
	if err != nil {
		return nil, err
	}
	sent, err := f.TaskService.Send(ctx, ref, &model.TaskSend{Kind: sendKind, Text: input.Text, Reopen: input.Reopen})
	if err != nil {
		return nil, err
	}
	views, err := f.views(ctx, []*model.ManagedThread{sent.Thread})
	if err != nil {
		return nil, err
	}
	view := &TaskSendView{TaskView: views[0], Kind: string(sent.Kind), MessageID: sent.MessageID, HandledItems: sent.HandledItems}
	if sent.Reopening != nil {
		view.Reopened, view.SessionResumed = sent.Reopening.Reopened(), sent.Reopening.SessionResumed
	}
	return view, nil
}

func (f *TaskFacade) Reopen(ctx context.Context, ref string) (*TaskReopenView, error) {
	reopening, err := f.TaskService.Reopen(ctx, ref)
	if err != nil {
		return nil, err
	}
	views, err := f.views(ctx, []*model.ManagedThread{reopening.Thread})
	if err != nil {
		return nil, err
	}
	return &TaskReopenView{
		TaskView:       views[0],
		From:           string(reopening.From),
		Reopened:       reopening.Reopened(),
		SessionResumed: reopening.SessionResumed,
	}, nil
}

func (f *TaskFacade) Close(ctx context.Context, ref, reason string) (*TaskCloseView, error) {
	closure, err := f.TaskService.Close(ctx, ref, reason)
	if closure == nil {
		return nil, err
	}
	views, viewErr := f.views(ctx, []*model.ManagedThread{closure.Thread})
	if viewErr != nil {
		return nil, viewErr
	}
	return &TaskCloseView{
		TaskView:      views[0],
		AlreadyClosed: closure.AlreadyClosed,
		SessionClosed: closure.SessionClosed,
		ClosedItems:   closure.ClosedItems,
	}, err
}

// Refer ties the task to an item outside Kowalski, such as PROJ-123 or a link to it; an empty ref clears it. ref finds
// the task by its id, the root message id of its thread or its session id.
func (f *TaskFacade) Refer(ctx context.Context, ref, externalRef string) (*TaskView, error) {
	parsed, err := model.ParseExternalRef(externalRef)
	if err != nil {
		return nil, err
	}
	thread, err := f.TaskService.Refer(ctx, ref, parsed)
	if err != nil {
		return nil, err
	}
	views, err := f.views(ctx, []*model.ManagedThread{thread})
	if err != nil {
		return nil, err
	}
	return views[0], nil
}

// List returns the tasks of the direction, or of every direction when it is empty, with the status: empty for the
// open ones, all for every one.
func (f *TaskFacade) List(ctx context.Context, direction, status string) ([]*TaskView, error) {
	statuses, err := model.ParseManagedThreadStatuses(status)
	if err != nil {
		return nil, err
	}
	query := &model.ManagedThreadQuery{Statuses: statuses}
	if direction = strings.TrimSpace(direction); direction != "" {
		found, err := f.DirectionService.Get(ctx, direction)
		if err != nil {
			return nil, err
		}
		query.DirectionID = found.ID
	}
	threads, err := f.TaskService.List(ctx, query)
	if err != nil {
		return nil, err
	}
	return f.views(ctx, threads)
}

func (f *TaskFacade) views(ctx context.Context, threads []*model.ManagedThread) ([]*TaskView, error) {
	directions, err := f.DirectionService.List(ctx)
	if err != nil {
		return nil, err
	}
	nameMap := xslices.ToMap(directions, func(d *model.Direction) (int64, string) { return d.ID, d.Name })
	return xslices.Map(threads, func(thread *model.ManagedThread) *TaskView {
		return toTaskView(thread, nameMap[thread.DirectionID])
	}), nil
}

func toTaskView(thread *model.ManagedThread, direction string) *TaskView {
	return &TaskView{
		TaskID:         thread.ID,
		Direction:      direction,
		Title:          thread.TaskTitle,
		Goal:           thread.TaskGoal,
		Status:         string(thread.Status),
		WorkerBot:      &WorkerBotView{AppID: thread.WorkerBotAppID, Name: thread.WorkerBotName},
		ChatID:         thread.ChatID,
		ThreadRootID:   thread.ThreadRootID,
		ThreadID:       thread.ThreadID,
		ThreadLink:     thread.ThreadLink,
		SessionID:      thread.SessionID,
		ExternalRef:    string(thread.ExternalRef),
		AutoRoundCount: thread.AutoRoundCount,
		CloseReason:    thread.CloseReason,
		CreatedAt:      thread.CreatedAt,
		UpdatedAt:      thread.UpdatedAt,
		CompletedAt:    thread.CompletedAt,
		ClosedAt:       thread.ClosedAt,
	}
}

func toBotRouteView(route *model.BotRoute) *BotRouteView {
	view := &BotRouteView{
		Action:     string(route.Action),
		Bot:        &WorkerBotView{AppID: route.Bot.BotAppID, Name: route.Bot.DisplayName()},
		Reason:     route.Reason,
		ByLLM:      route.ByLLM,
		Candidates: xslices.Map(route.Candidates, toRouteCandidateView),
	}
	if task := route.Task; task != nil {
		view.TaskID, view.TaskTitle, view.TaskStatus, view.ThreadLink = task.ID, task.TaskTitle, string(task.Status), task.ThreadLink
	}
	return view
}

func toRouteCandidateView(candidate *model.RouteCandidate) *RouteCandidateView {
	return &RouteCandidateView{
		TaskID:         candidate.Task.ID,
		Title:          candidate.Task.TaskTitle,
		Status:         string(candidate.Task.Status),
		Bot:            candidate.Task.WorkerBotName,
		ThreadLink:     candidate.Task.ThreadLink,
		LastActivityAt: candidate.LastActivityAt,
		IdleMinutes:    candidate.IdleMinutes(),
		CacheWarm:      candidate.CacheWarm(),
		Turns:          candidate.Turns,
		TotalTokens:    candidate.Tokens.Total(),
		Model:          candidate.Model,
	}
}

// SessionHealthView is what Kowalski stored of a session, and whether its work should go on in a new task.
type SessionHealthView struct {
	SessionID     string `json:"sessionId"`
	DirectionName string `json:"directionName,omitempty"`
	BotName       string `json:"botName,omitempty"`
	Title         string `json:"title,omitempty"`
	// IsManaged says a task of Kowalski runs the session; ManagedTaskID is 0 and ManagedStatus empty when none does.
	IsManaged        bool      `json:"isManaged"`
	ManagedTaskID    int64     `json:"managedTaskId"`
	ManagedStatus    string    `json:"managedStatus,omitempty"`
	ThreadLink       string    `json:"threadLink,omitempty"`
	Turns            int64     `json:"turns"`
	TotalTokens      int64     `json:"totalTokens"`
	CacheReadTokens  int64     `json:"cacheReadTokens"`
	LastActivityAt   time.Time `json:"lastActivityAt,omitzero"`
	IdleMinutes      int       `json:"idleMinutes"`
	CacheWarm        bool      `json:"cacheWarm"`
	ReadWhileWorking bool      `json:"readWhileWorking"`
	// HandoffReasons are unmanaged, bloated, cold or stuck; HandoffReason says them for the user.
	HandoffRecommended bool     `json:"handoffRecommended"`
	HandoffReasons     []string `json:"handoffReasons,omitempty"`
	HandoffReason      string   `json:"handoffReason,omitempty"`
}

// TaskHandoffInput hands a session's work to a new task: From is a task's id, the root message id of its thread or a
// session id; an empty Direction takes the source's, an empty Bot lets Kowalski pick one, and an empty ExternalRef takes
// the source task's.
type TaskHandoffInput struct {
	From         string `json:"from"`
	Goal         string `json:"goal"`
	Direction    string `json:"direction"`
	Title        string `json:"title"`
	Bot          string `json:"bot"`
	WorkingDir   string `json:"workingDir"`
	ExtraContext string `json:"extraContext"`
	ExternalRef  string `json:"externalRef"`
	CloseSource  bool   `json:"closeSource"`
	DryRun       bool   `json:"dryRun"`
}

type TaskHandoffView struct {
	DryRun    bool               `json:"dryRun"`
	Source    *SessionHealthView `json:"source"`
	Direction string             `json:"direction"`
	Bot       *WorkerBotView     `json:"bot"`
	// Route is why Kowalski picked the bot, absent when the bot was named.
	Route *BotRouteView `json:"route,omitempty"`
	Brief string        `json:"brief"`
	// BriefByLLM is false for the brief Kowalski built from the source's newest final answers.
	BriefByLLM bool `json:"briefByLlm"`
	// Task is the new task, absent on a dry run.
	Task *TaskView `json:"task,omitempty"`
	// SourceClosed says the handoff closed the source task.
	SourceClosed bool     `json:"sourceClosed,omitempty"`
	Warnings     []string `json:"warnings,omitempty"`
}

// InspectSession says what Kowalski stored of a session, by a task's id, the root message id of its thread or a
// session id, and whether its work should go on in a new task.
func (f *TaskFacade) InspectSession(ctx context.Context, ref string) (*SessionHealthView, error) {
	health, err := f.TaskService.InspectSession(ctx, ref)
	if err != nil {
		return nil, err
	}
	return toSessionHealthView(health), nil
}

func (f *TaskFacade) Handoff(ctx context.Context, input *TaskHandoffInput) (*TaskHandoffView, error) {
	handoff, err := model.NewTaskHandoff(input.From, input.Goal, input.Direction, input.Title, input.Bot, input.WorkingDir, input.ExtraContext)
	if err != nil {
		return nil, err
	}
	if handoff.ExternalRef, err = model.ParseExternalRef(input.ExternalRef); err != nil {
		return nil, err
	}
	handoff.CloseSource, handoff.DryRun = input.CloseSource, input.DryRun
	handedOff, err := f.TaskService.Handoff(ctx, handoff)
	if err != nil {
		return nil, err
	}
	view := &TaskHandoffView{
		DryRun:     handoff.DryRun,
		Source:     toSessionHealthView(handedOff.Source),
		Direction:  handedOff.Direction.Name,
		Bot:        &WorkerBotView{AppID: handedOff.Bot.BotAppID, Name: handedOff.Bot.DisplayName()},
		Brief:      handedOff.Brief.Text(),
		BriefByLLM: handedOff.Brief.ByLLM,
		Warnings:   handedOff.Warnings,
	}
	if handedOff.Route != nil {
		view.Route = toBotRouteView(handedOff.Route)
	}
	if handedOff.Started != nil {
		view.Task = toTaskView(handedOff.Started.Thread, handedOff.Direction.Name)
	}
	if closure := handedOff.SourceClosure; closure != nil {
		view.SourceClosed = !closure.AlreadyClosed
		view.Source.ManagedStatus = string(closure.Thread.Status)
	}
	return view, nil
}

func toSessionHealthView(health *model.SessionHealth) *SessionHealthView {
	view := &SessionHealthView{
		SessionID:          health.SessionID,
		BotName:            health.BotName,
		Title:              health.Title,
		IsManaged:          health.IsManaged(),
		Turns:              health.Turns,
		TotalTokens:        health.Tokens.Total(),
		CacheReadTokens:    health.Tokens.CacheRead,
		LastActivityAt:     health.LastActivityAt,
		IdleMinutes:        health.IdleMinutes(),
		CacheWarm:          health.CacheWarm(),
		ReadWhileWorking:   health.ReadWhileWorking,
		HandoffRecommended: health.HandoffRecommended(),
		HandoffReasons:     xslices.Map(health.HandoffReasons(), func(reason model.HandoffReason) string { return string(reason) }),
		HandoffReason:      health.HandoffReasonText(),
	}
	if health.Direction != nil {
		view.DirectionName = health.Direction.Name
	}
	if task := health.Task; task != nil {
		view.ManagedTaskID, view.ManagedStatus, view.ThreadLink = task.ID, string(task.Status), task.ThreadLink
	}
	return view
}
