package service_impl

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

//go:embed task_handoff_prompt.md
var taskHandoffPrompt string

const (
	taskHandoffSchema = `{
  "type": "object",
  "properties": {
    "current_state": {"type": "string"},
    "resources": {"type": "string"},
    "boundaries": {"type": "string"},
    "collision_guard": {"type": "string"},
    "next_steps": {"type": "string"}
  },
  "additionalProperties": false,
  "required": ["current_state", "resources", "boundaries", "collision_guard", "next_steps"]
}`
	handoffNotesMaxLetters     = 8000
	handoffRulesMaxLetters     = 2000
	handoffDirectionMaxLetters = 600
	handoffGoalMaxLetters      = 2000
	handoffExtraMaxLetters     = 2000
	handoffTimeLayout          = "2006-01-02 15:04"
	handoffNoAskerWarning      = "没有配置提炼交接的 LLM，交接改用源会话最近的交付摘录"
	handoffAskFailedWarning    = "LLM 提炼交接失败，交接改用源会话最近的交付摘录："
	handoffNoSourceTaskWarning = "源会话不是开着的托管任务，--close-source 没有关闭任何任务"
)

type handoffInput struct {
	Goal         string            `json:"goal"`
	ExtraContext string            `json:"extraContext,omitempty"`
	Direction    *handoffDirection `json:"direction"`
	Source       *handoffSource    `json:"source"`
	Messages     []*handoffMessage `json:"messages"`
}

type handoffDirection struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Notes       string `json:"notes"`
}

type handoffSource struct {
	SessionID        string `json:"sessionId"`
	BotName          string `json:"botName"`
	Title            string `json:"title"`
	Turns            int64  `json:"turns"`
	IdleMinutes      int    `json:"idleMinutes"`
	IsManaged        bool   `json:"isManaged"`
	TaskGoal         string `json:"taskGoal,omitempty"`
	TaskStatus       string `json:"taskStatus,omitempty"`
	ReadWhileWorking bool   `json:"readWhileWorking"`
}

type handoffMessage struct {
	Sender string `json:"sender"`
	At     string `json:"at"`
	Final  bool   `json:"final"`
	Text   string `json:"text"`
}

type handoffAnswer struct {
	CurrentState   string `json:"current_state"`
	Resources      string `json:"resources"`
	Boundaries     string `json:"boundaries"`
	CollisionGuard string `json:"collision_guard"`
	NextSteps      string `json:"next_steps"`
}

func (impl *TaskServiceImpl) InspectSession(ctx context.Context, ref string) (*model.SessionHealth, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, model.ErrEmptyTaskRef
	}
	// A ref that finds no task is the id of a session no task runs, unless it is a task's id.
	sessionID := ref
	task, err := impl.find(ctx, ref)
	switch {
	case err == nil:
		sessionID = task.SessionID
	case !errors.Is(err, model.ErrNotFound) || isTaskID(ref):
		return nil, err
	}
	var newest *model.Message
	var snapshots []*model.SessionTokenSnapshot
	if sessionID != "" {
		if newest, err = impl.newestSessionMessage(ctx, sessionID); err != nil {
			return nil, err
		}
		if snapshots, err = impl.sessionSnapshotsOf(ctx, sessionID); err != nil {
			return nil, err
		}
	}
	if task == nil && newest == nil && len(snapshots) == 0 {
		return nil, fmt.Errorf("no task, message or usage stored of session %s: %w", sessionID, model.ErrNotFound)
	}
	health := model.NewSessionHealth(sessionID, task, newest, snapshots, impl.Now())
	if health.Direction, err = impl.sessionDirection(ctx, task, sessionID); err != nil {
		return nil, err
	}
	return health, nil
}

func isTaskID(ref string) bool {
	_, err := strconv.ParseInt(ref, 10, 64)
	return err == nil
}

// newestSessionMessage is the newest message of the session, nil when it has none or Kowalski reads no messages.
func (impl *TaskServiceImpl) newestSessionMessage(ctx context.Context, sessionID string) (*model.Message, error) {
	if impl.MessageRepo == nil {
		return nil, nil
	}
	newest, err := impl.MessageRepo.ListNewestMessages(ctx, sessionID, 1)
	if err != nil || len(newest) == 0 {
		return nil, err
	}
	return newest[len(newest)-1], nil
}

func (impl *TaskServiceImpl) sessionSnapshotsOf(ctx context.Context, sessionID string) ([]*model.SessionTokenSnapshot, error) {
	if impl.TokenUsageRepo == nil {
		return nil, nil
	}
	snapshotsMap, err := impl.TokenUsageRepo.ListSessionSnapshots(ctx, []string{sessionID})
	if err != nil {
		return nil, err
	}
	return snapshotsMap[sessionID], nil
}

// sessionDirection is the direction of the session's task, else the one the session is in, nil for none.
func (impl *TaskServiceImpl) sessionDirection(ctx context.Context, task *model.ManagedThread, sessionID string) (*model.Direction, error) {
	if task != nil {
		directions, err := impl.DirectionRepo.List(ctx)
		if err != nil {
			return nil, err
		}
		if direction, found := xslices.Find(directions, func(d *model.Direction) bool { return d.ID == task.DirectionID }); found {
			return direction, nil
		}
	}
	if sessionID == "" {
		return nil, nil
	}
	directions, err := impl.DirectionRepo.ListBySessions(ctx, sessionID)
	if err != nil || len(directions) == 0 {
		return nil, err
	}
	return directions[0], nil
}

func (impl *TaskServiceImpl) Handoff(ctx context.Context, handoff *model.TaskHandoff) (*model.TaskHandedOff, error) {
	if !handoff.DryRun {
		if err := impl.Config.CheckTaskDelegation(); err != nil {
			return nil, err
		}
	}
	source, err := impl.InspectSession(ctx, handoff.From)
	if err != nil {
		return nil, err
	}
	direction, err := impl.handoffDirection(ctx, handoff, source)
	if err != nil {
		return nil, err
	}
	profiles, err := impl.botProfiles(ctx)
	if err != nil {
		return nil, err
	}
	handedOff := &model.TaskHandedOff{Source: source, Direction: direction}
	// A handoff always opens a new task, so the route weighs no earlier task of the direction.
	if handoff.BotRef != "" {
		handedOff.Bot, err = model.FindBotProfile(profiles, handoff.BotRef)
	} else if handedOff.Route, err = impl.route(ctx, profiles, handoff.RouteText(), direction, nil); err == nil {
		handedOff.Bot = handedOff.Route.Bot
	}
	if err != nil {
		return nil, err
	}
	if handedOff.Brief, handedOff.Warnings, err = impl.distillHandoff(ctx, handoff, source, direction); err != nil {
		return nil, err
	}
	if handoff.DryRun {
		return handedOff, nil
	}
	start, err := handoff.TaskStart(direction, source, handedOff.Brief, handedOff.Bot.BotAppID)
	if err != nil {
		return nil, err
	}
	if handedOff.Started, err = impl.Start(ctx, start); err != nil {
		return nil, err
	}
	route := handedOff.Route
	if route == nil {
		route = &model.BotRoute{Action: model.RouteNewTask, Bot: handedOff.Bot}
	}
	impl.ImpactRecorder.RecordRoute(ctx, route, direction)
	if handoff.CloseSource {
		impl.closeHandoffSource(ctx, handedOff)
	}
	return handedOff, nil
}

// handoffDirection is the direction the handoff names, else the source's.
func (impl *TaskServiceImpl) handoffDirection(ctx context.Context, handoff *model.TaskHandoff, source *model.SessionHealth) (*model.Direction, error) {
	if handoff.Direction != "" {
		return impl.DirectionRepo.GetByName(ctx, handoff.Direction)
	}
	if source.Direction == nil {
		return nil, model.ErrHandoffNoDirection
	}
	return source.Direction, nil
}

// closeHandoffSource closes the open source task after its work went to the new task; a source it can not close stays
// open with a warning, since the new task already runs.
func (impl *TaskServiceImpl) closeHandoffSource(ctx context.Context, handedOff *model.TaskHandedOff) {
	task := handedOff.Source.Task
	if task == nil || !task.IsOpen() {
		handedOff.Warnings = append(handedOff.Warnings, handoffNoSourceTaskWarning)
		return
	}
	closure, err := impl.Close(ctx, strconv.FormatInt(task.ID, 10), model.HandoffCloseReason(handedOff.Started.Thread.ID))
	handedOff.SourceClosure = closure
	if err != nil {
		handedOff.Warnings = append(handedOff.Warnings, fmt.Sprintf("新任务已开，但关闭源任务 #%d 失败：%v", task.ID, err))
	}
}

// distillHandoff asks the LLM for the brief of the source's work from the direction's notes and the source's newest
// messages; without the LLM, or when it fails, the brief is built from the source's newest final answers with a warning.
func (impl *TaskServiceImpl) distillHandoff(ctx context.Context, handoff *model.TaskHandoff, source *model.SessionHealth, direction *model.Direction) (*model.HandoffBrief, []string, error) {
	var finals []*model.SessionMessage
	var newest []*model.Message
	if source.SessionID != "" && impl.MessageRepo != nil {
		var err error
		if finals, err = impl.MessageRepo.ListLastFinalSessionMessages(ctx, source.SessionID, model.HandoffFinalReadLimit); err != nil {
			return nil, nil, err
		}
		if newest, err = impl.MessageRepo.ListNewestMessages(ctx, source.SessionID, model.HandoffTailReadLimit); err != nil {
			return nil, nil, err
		}
	}
	if impl.HandoffAsker == nil {
		return model.FallbackHandoffBrief(source, finals, handoff.Goal), []string{handoffNoAskerWarning}, nil
	}
	finalIDs := xslices.Map(finals, func(final *model.SessionMessage) string { return final.ID })
	input := &handoffInput{
		Goal:         model.TruncateText(handoff.Goal, handoffGoalMaxLetters),
		ExtraContext: model.TruncateText(handoff.ExtraContext, handoffExtraMaxLetters),
		Direction: &handoffDirection{
			Name:        direction.Name,
			Description: model.TruncateText(direction.Description, handoffDirectionMaxLetters),
			Notes:       notesForLLM(ctx, impl.NotesStore, direction, handoffNotesMaxLetters, handoffRulesMaxLetters),
		},
		Source:   toHandoffSource(source),
		Messages: xslices.Map(model.SelectHandoffTail(newest, finalIDs), toHandoffMessage),
	}
	data, err := json.Marshal(input)
	if err != nil {
		return nil, nil, fmt.Errorf("encode the session to hand off: %w", err)
	}
	var answer handoffAnswer
	scope := llm.CallScope{DirectionID: direction.ID, SessionID: source.SessionID}
	if err := impl.HandoffAsker.Ask(llm.WithCallScope(ctx, scope), taskHandoffPrompt+"\n\nInput:\n"+string(data), json.RawMessage(taskHandoffSchema), &answer); err != nil {
		return model.FallbackHandoffBrief(source, finals, handoff.Goal), []string{handoffAskFailedWarning + err.Error()}, nil
	}
	return model.NewHandoffBrief(answer.CurrentState, answer.Resources, answer.Boundaries, answer.CollisionGuard, answer.NextSteps), nil, nil
}

func toHandoffSource(source *model.SessionHealth) *handoffSource {
	input := &handoffSource{
		SessionID:        source.SessionID,
		BotName:          source.BotName,
		Title:            source.Title,
		Turns:            source.Turns,
		IdleMinutes:      source.IdleMinutes(),
		IsManaged:        source.IsManaged(),
		ReadWhileWorking: source.ReadWhileWorking,
	}
	if task := source.Task; task != nil {
		input.TaskGoal, input.TaskStatus = model.TruncateText(task.TaskGoal, handoffGoalMaxLetters), string(task.Status)
	}
	return input
}

func toHandoffMessage(message *model.HandoffMessage) *handoffMessage {
	return &handoffMessage{Sender: message.Sender, At: message.At.Local().Format(handoffTimeLayout), Final: message.Final, Text: message.Text}
}
