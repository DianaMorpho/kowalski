package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TaskService hands tasks to the bots botmux runs, each in its own thread of the work chat, where only Kowalski
// mentions the user.
type TaskService interface {
	// Route says where the task goes. With a direction, an earlier task of the direction may take it on: an open one, or
	// one closed within a day whose session botmux can resume, which the LLM weighs by how close its work is, how warm
	// its session's prompt cache is and how long its context has grown. Otherwise, or when none fits, the task goes to a
	// new thread with the bot of the bot profiles that fits it, which only the LLM picks when there is a choice.
	Route(ctx context.Context, task, direction string) (*model.BotRoute, error)

	// Start opens the task's thread with a first message to the bot, the one named or the one Route picks, stores the
	// task, and binds the bot's session to it when botmux already runs that session.
	Start(ctx context.Context, start *model.TaskStart) (*model.TaskStarted, error)

	// Send posts the message to the bot in the task's thread; ref is the task's id, the root message id of its thread or
	// its session id. A message that asks to reopen the task reopens it first, as Reopen does; otherwise Send returns
	// model.ErrTaskClosed for a closed task.
	Send(ctx context.Context, ref string, send *model.TaskSend) (*model.TaskSent, error)

	// Reopen takes a delivered or closed task back to work, after botmux resumed the session of a closed one, so the
	// next message to the task wakes its bot with its context; a task at work stays as it is.
	Reopen(ctx context.Context, ref string) (*model.TaskReopening, error)

	// Close closes the bot's session, the task and the pending decision items of the session; a closed task stays as
	// it is.
	Close(ctx context.Context, ref, reason string) (*model.TaskClosure, error)

	List(ctx context.Context, query *model.ManagedThreadQuery) ([]*model.ManagedThread, error)

	// Refer ties the task to an item outside Kowalski, or to none with an empty ref; ref finds the task as Send does,
	// and a closed task takes a ref as well.
	Refer(ctx context.Context, ref string, externalRef model.ExternalRef) (*model.ManagedThread, error)

	// RecycleDueTasks closes each delivered task no one wrote in for the recycle delay after the delivery, and takes a
	// delivered task back to work when its session wrote or received a message after the delivery.
	RecycleDueTasks(ctx context.Context) (*model.RecycleReport, error)

	// FindOpenBySession returns the open task the session runs, or model.ErrNotFound.
	FindOpenBySession(ctx context.Context, sessionID string) (*model.ManagedThread, error)

	// InspectSession reads what Kowalski stored of a session, by a task's id, the root message id of its thread or a
	// session id, also of a session no task runs: whether a task runs it, how long its context grew and how long it
	// idled, and why its work should go on in a new task, if it should. It returns model.ErrNotFound when Kowalski stored
	// nothing of it.
	InspectSession(ctx context.Context, ref string) (*model.SessionHealth, error)

	// Handoff hands the work of a session, found as InspectSession finds it, to a new task in the source's direction or
	// the one named: the LLM distills a brief of the work from the direction's notes and the session's newest messages,
	// or Kowalski builds one from its newest final answers when the LLM fails, and the new task starts with it, with the
	// bot named or the one the route picks. The handoff can close the source task once the new task is open; a dry run
	// opens and closes nothing.
	Handoff(ctx context.Context, handoff *model.TaskHandoff) (*model.TaskHandedOff, error)

	// ClaimSessions binds each open task without a session to the bot's session in its thread among the sessions, and
	// puts the session in the task's direction.
	ClaimSessions(ctx context.Context, sessions []*model.Session) ([]*model.ManagedThread, error)
}

// TriageService takes up what the bots of the open tasks say, in the user's place: it answers what the notes answer,
// sends back work that is not ready, asks the user only what the user must decide, review, operate or track, and marks
// delivered tasks.
type TriageService interface {
	// Triage takes up the newest final message of the bot of each open task Kowalski has not taken up, or a newer
	// message that asks the user to act though the bot did not send it as final, asking the LLM about at most limit
	// messages; the user's own reply in the thread goes before Kowalski.
	Triage(ctx context.Context, limit int) (*model.TriageReport, error)
}
