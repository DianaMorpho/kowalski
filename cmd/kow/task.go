package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/component/wakesignal"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	taskDirectionFlag    = "direction"
	taskTitleFlag        = "title"
	taskGoalFlag         = "goal"
	taskBotFlag          = "bot"
	taskWorkingDirFlag   = "working-dir"
	taskExtraContextFlag = "extra-context"
	taskTextFlag         = "text"
	taskKindFlag         = "kind"
	taskReasonFlag       = "reason"
	taskStatusFlag       = "status"
	taskReopenFlag       = "reopen"
	taskExternalRefFlag  = "external-ref"
	taskFromSessionFlag  = "from-session"
	taskCloseSourceFlag  = "close-source"
	taskDryRunFlag       = "dry-run"
)

var taskCmd = &cobra.Command{
	Use:   "task",
	Short: "Hand tasks to the bots botmux runs, each in its own thread of the work chat, where only Kowalski mentions you",
}

var taskRouteCmd = &cobra.Command{
	Use:   "route <task>",
	Short: "Say where the task goes: to an earlier task of --direction whose session takes it on, or to a new thread with the bot of bot_profiles that fits it best, and why",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		direction := stringFlag(cmd, taskDirectionFlag)
		route, err := a.TaskFacade.Route(cmd.Context(), args[0], direction)
		if err != nil {
			return err
		}
		return printTaskOutput(cmd, route, func(out io.Writer) { printRoute(out, route, direction) })
	},
}

// printRoute says where the task goes and the command that sends it there, then the earlier tasks Kowalski weighed.
func printRoute(out io.Writer, route *facade.BotRouteView, direction string) {
	fmt.Fprintf(out, "action: %s\n", route.Action)
	switch route.Action {
	case string(model.RouteReuseActive), string(model.RouteReopenClosed):
		fmt.Fprintf(out, "task %d: %s (%s, %s)\n", route.TaskID, route.TaskTitle, route.TaskStatus, route.Bot.Name)
		if route.ThreadLink != "" {
			fmt.Fprintf(out, "thread: %s\n", route.ThreadLink)
		}
		reopen := ""
		if route.Action == string(model.RouteReopenClosed) {
			reopen = " --reopen"
		}
		fmt.Fprintf(out, "next: kow task send %d%s --kind user_reply --text \"<the new goal and its context>\"\n", route.TaskID, reopen)
	default:
		fmt.Fprintf(out, "bot: %s (%s)\n", route.Bot.Name, route.Bot.AppID)
		fmt.Fprintf(out, "next: kow task start --direction %s --bot %q --goal \"<what to deliver>\"\n", cmp.Or(direction, "<direction>"), route.Bot.Name)
	}
	fmt.Fprintf(out, "reason: %s\n", route.Reason)
	if len(route.Candidates) == 0 {
		return
	}
	fmt.Fprintln(out, "weighed:")
	for _, candidate := range route.Candidates {
		cache := "cache cold"
		if candidate.CacheWarm {
			cache = "cache warm"
		}
		fmt.Fprintf(out, "  task %d\t%s\t%s\tidle %dm, %s, %d turns, %d tokens\t%s\n", candidate.TaskID, candidate.Status, candidate.Bot,
			candidate.IdleMinutes, cache, candidate.Turns, candidate.TotalTokens, candidate.Title)
	}
}

var taskStartCmd = &cobra.Command{
	Use:   "start",
	Short: "Open a thread in the work chat that gives the task to a bot, the one --bot names or the one kow task route picks",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		view, err := a.TaskFacade.Start(cmd.Context(), &facade.TaskStartInput{
			Direction:    stringFlag(cmd, taskDirectionFlag),
			Title:        stringFlag(cmd, taskTitleFlag),
			Goal:         stringFlag(cmd, taskGoalFlag),
			Bot:          stringFlag(cmd, taskBotFlag),
			WorkingDir:   stringFlag(cmd, taskWorkingDirFlag),
			ExtraContext: stringFlag(cmd, taskExtraContextFlag),
			ExternalRef:  stringFlag(cmd, taskExternalRefFlag),
		})
		if err != nil {
			return err
		}
		wakeRun(cmd)
		return printTaskOutput(cmd, view, func(out io.Writer) {
			fmt.Fprintf(out, "task %d: %s gives %q to %s\n", view.TaskID, view.Direction, view.Title, view.WorkerBot.Name)
			if view.Route != nil {
				fmt.Fprintf(out, "picked %s: %s\n", view.Route.Bot.Name, view.Route.Reason)
			}
			printTaskPlace(out, view.TaskView)
		})
	},
}

var taskSendCmd = &cobra.Command{
	Use:   "send <task>",
	Short: "Post a message to the bot in the task's thread; <task> is the task's id, the root message id of its thread or its session id",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		reopen, _ := cmd.Flags().GetBool(taskReopenFlag)
		view, err := a.TaskFacade.Send(cmd.Context(), args[0], &facade.TaskSendInput{
			Kind:   stringFlag(cmd, taskKindFlag),
			Text:   stringFlag(cmd, taskTextFlag),
			Reopen: reopen,
		})
		if err != nil {
			return err
		}
		wakeRun(cmd)
		return printTaskOutput(cmd, view, func(out io.Writer) {
			if view.Reopened {
				fmt.Fprintf(out, "task %d: reopened%s\n", view.TaskID, resumedNote(view.SessionResumed))
			}
			fmt.Fprintf(out, "task %d: posted %s %s to %s, task is %s\n", view.TaskID, view.Kind, view.MessageID, view.WorkerBot.Name, view.Status)
			if view.HandledItems > 0 {
				fmt.Fprintf(out, "task %d: %d pending decision items of its session marked handled\n", view.TaskID, view.HandledItems)
			}
		})
	},
}

var taskReopenCmd = &cobra.Command{
	Use:   "reopen <task>",
	Short: "Take a delivered or closed task back to work, resuming a closed task's botmux session, so the next kow task send wakes its bot with its context",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		view, err := a.TaskFacade.Reopen(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		wakeRun(cmd)
		return printTaskOutput(cmd, view, func(out io.Writer) {
			if !view.Reopened {
				fmt.Fprintf(out, "task %d is %s; nothing to reopen\n", view.TaskID, view.Status)
				return
			}
			note := resumedNote(view.SessionResumed)
			if view.From == string(model.ManagedThreadClosed) && !view.SessionResumed && view.SessionID != "" {
				note = ", but botmux had no closed session to resume: it runs the session or no longer has it"
			}
			fmt.Fprintf(out, "task %d reopened from %s%s\n", view.TaskID, view.From, note)
			printTaskPlace(out, view.TaskView)
		})
	},
}

func resumedNote(sessionResumed bool) string {
	if sessionResumed {
		return ", botmux resumed its session"
	}
	return ""
}

var taskSetRefCmd = &cobra.Command{
	Use:   "set-ref <task> <ref>",
	Short: "Tie a task to an item outside Kowalski, such as PROJ-123 or a link to it; \"\" clears it",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		view, err := a.TaskFacade.Refer(cmd.Context(), args[0], args[1])
		if err != nil {
			return err
		}
		return printTaskOutput(cmd, view, func(out io.Writer) {
			if view.ExternalRef == "" {
				fmt.Fprintf(out, "task %d is tied to nothing outside Kowalski\n", view.TaskID)
				return
			}
			fmt.Fprintf(out, "task %d is tied to %s\n", view.TaskID, view.ExternalRef)
		})
	},
}

var taskCloseCmd = &cobra.Command{
	Use:   "close <task>",
	Short: "Close the bot's botmux session, the task and the pending decision items of the session",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		view, err := a.TaskFacade.Close(cmd.Context(), args[0], stringFlag(cmd, taskReasonFlag))
		if view == nil {
			return err
		}
		wakeRun(cmd)
		if printErr := printTaskOutput(cmd, view, func(out io.Writer) {
			switch {
			case view.AlreadyClosed:
				fmt.Fprintf(out, "task %d was already closed\n", view.TaskID)
			case view.SessionClosed:
				fmt.Fprintf(out, "task %d closed with session %s, %d pending decision items closed\n", view.TaskID, view.SessionID, view.ClosedItems)
			default:
				fmt.Fprintf(out, "task %d closed; botmux ran no session of it, %d pending decision items closed\n", view.TaskID, view.ClosedItems)
			}
		}); printErr != nil {
			return printErr
		}
		return err
	},
}

var taskLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "List the tasks handed to bots, the ones not closed unless --status says otherwise",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		views, err := a.TaskFacade.List(cmd.Context(), stringFlag(cmd, taskDirectionFlag), stringFlag(cmd, taskStatusFlag))
		if err != nil {
			return err
		}
		return printTaskOutput(cmd, views, func(out io.Writer) {
			if len(views) == 0 {
				fmt.Fprintln(out, "no tasks")
			}
			for _, view := range views {
				fmt.Fprintf(out, "%d\t%s\t%s\t%s\t%s\t%s\n", view.TaskID, view.Status, view.Direction, view.WorkerBot.Name, view.Title,
					cmp.Or(view.ThreadLink, view.ThreadRootID))
			}
		})
	},
}

var taskInspectSessionCmd = &cobra.Command{
	Use:   "inspect-session <session-or-task>",
	Short: "Say whether a session's work should go on in the session or in a new task: whether a task runs it, how long its context grew, how long it idled and whether it may hang; <session-or-task> is a session id, also of a session no task runs, a task's id or the root message id of its thread",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		view, err := a.TaskFacade.InspectSession(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		return printTaskOutput(cmd, view, func(out io.Writer) {
			printSessionHealth(out, view)
			if view.HandoffRecommended {
				fmt.Fprintf(out, "next: kow task handoff --from-session %s --direction %s --goal \"<what to get done next>\"\n", args[0], cmp.Or(view.DirectionName, "<direction>"))
			}
		})
	},
}

func printSessionHealth(out io.Writer, view *facade.SessionHealthView) {
	fmt.Fprintf(out, "session: %s\n", cmp.Or(view.SessionID, "not seen yet"))
	if view.Title != "" || view.BotName != "" {
		fmt.Fprintf(out, "title: %s (%s)\n", view.Title, cmp.Or(view.BotName, "unknown bot"))
	}
	fmt.Fprintf(out, "direction: %s\n", cmp.Or(view.DirectionName, "none"))
	if view.IsManaged {
		fmt.Fprintf(out, "task: %d, %s%s\n", view.ManagedTaskID, view.ManagedStatus, linkNote(view.ThreadLink))
	} else {
		fmt.Fprintln(out, "task: none; Kowalski can not post to this session")
	}
	cache := "cache cold"
	if view.CacheWarm {
		cache = "cache warm"
	}
	working := ""
	if view.ReadWhileWorking {
		working = ", at work when last read"
	}
	fmt.Fprintf(out, "usage: %d turns, %d tokens, %d cache read; idle %dm, %s%s\n", view.Turns, view.TotalTokens, view.CacheReadTokens, view.IdleMinutes, cache, working)
	if view.HandoffRecommended {
		fmt.Fprintf(out, "handoff: recommended (%s): %s\n", strings.Join(view.HandoffReasons, ", "), view.HandoffReason)
	} else {
		fmt.Fprintln(out, "handoff: not needed; kow task send can go on in the session")
	}
}

func linkNote(link string) string {
	if link == "" {
		return ""
	}
	return ", " + link
}

var taskHandoffCmd = &cobra.Command{
	Use:   "handoff",
	Short: "Hand the work of a session, also one no task runs, to a new task that starts with a brief the LLM distills from the direction's notes and the session's newest messages, instead of waking a long, cold or stuck session",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		closeSource, _ := cmd.Flags().GetBool(taskCloseSourceFlag)
		dryRun, _ := cmd.Flags().GetBool(taskDryRunFlag)
		view, err := a.TaskFacade.Handoff(cmd.Context(), &facade.TaskHandoffInput{
			From:         stringFlag(cmd, taskFromSessionFlag),
			Goal:         stringFlag(cmd, taskGoalFlag),
			Direction:    stringFlag(cmd, taskDirectionFlag),
			Title:        stringFlag(cmd, taskTitleFlag),
			Bot:          stringFlag(cmd, taskBotFlag),
			WorkingDir:   stringFlag(cmd, taskWorkingDirFlag),
			ExtraContext: stringFlag(cmd, taskExtraContextFlag),
			ExternalRef:  stringFlag(cmd, taskExternalRefFlag),
			CloseSource:  closeSource,
			DryRun:       dryRun,
		})
		if err != nil {
			return err
		}
		if !view.DryRun {
			wakeRun(cmd)
		}
		return printTaskOutput(cmd, view, func(out io.Writer) { printHandoff(out, view) })
	},
}

func printHandoff(out io.Writer, view *facade.TaskHandoffView) {
	fmt.Fprintln(out, "source:")
	printSessionHealth(out, view.Source)
	fmt.Fprintf(out, "\ndirection: %s\nbot: %s (%s)\n", view.Direction, view.Bot.Name, view.Bot.AppID)
	if view.Route != nil {
		fmt.Fprintf(out, "picked %s: %s\n", view.Route.Bot.Name, view.Route.Reason)
	}
	brief := "distilled by the LLM"
	if !view.BriefByLLM {
		brief = "built from the source's newest final answers"
	}
	fmt.Fprintf(out, "\nhandoff brief (%s):\n%s\n", brief, view.Brief)
	for _, warning := range view.Warnings {
		fmt.Fprintf(out, "warning: %s\n", warning)
	}
	if view.Task == nil {
		fmt.Fprintln(out, "dry run: no thread opened, nothing closed")
		return
	}
	fmt.Fprintf(out, "task %d: %s hands %q to %s\n", view.Task.TaskID, view.Direction, view.Task.Title, view.Bot.Name)
	printTaskPlace(out, view.Task)
	if view.SourceClosed {
		fmt.Fprintf(out, "source task %d closed\n", view.Source.ManagedTaskID)
	}
}

func printTaskPlace(out io.Writer, view *facade.TaskView) {
	fmt.Fprintf(out, "thread: %s\n", cmp.Or(view.ThreadLink, view.ThreadRootID))
	if view.SessionID != "" {
		fmt.Fprintf(out, "session: %s\n", view.SessionID)
	} else {
		fmt.Fprintln(out, "session: not seen yet; kow run binds it once botmux lists it")
	}
}

func printTaskOutput(cmd *cobra.Command, value any, printText func(out io.Writer)) error {
	if asJSON, _ := cmd.Flags().GetBool(jsonFlag); asJSON {
		return printJSON(cmd, value)
	}
	printText(cmd.OutOrStdout())
	return nil
}

func stringFlag(cmd *cobra.Command, name string) string {
	value, _ := cmd.Flags().GetString(name)
	return value
}

// wakeRun tells kow run to start a round, so the dashboard shows the change soon; kow run not running is fine.
func wakeRun(cmd *cobra.Command) {
	home, err := app.Home()
	if err != nil {
		return
	}
	if err := wakesignal.Notify(app.WakeSocketPath(home)); err != nil && !errors.Is(err, wakesignal.ErrNotListening) {
		fmt.Fprintf(cmd.ErrOrStderr(), "kow run not told: %v\n", err)
	}
}

func init() {
	for _, cmd := range []*cobra.Command{taskRouteCmd, taskStartCmd, taskSendCmd, taskReopenCmd, taskSetRefCmd, taskCloseCmd, taskLsCmd, taskInspectSessionCmd, taskHandoffCmd} {
		cmd.Flags().Bool(jsonFlag, false, "print the answer as JSON")
	}
	taskRouteCmd.Flags().String(taskDirectionFlag, "", "direction the task belongs to, whose earlier tasks may take it on; it also helps pick the bot")
	taskStartCmd.Flags().String(taskDirectionFlag, "", "direction the task belongs to (required)")
	taskStartCmd.Flags().String(taskTitleFlag, "", "title of the task (default: the first line of --goal)")
	taskStartCmd.Flags().String(taskGoalFlag, "", "what the bot should get done (required)")
	taskStartCmd.Flags().String(taskBotFlag, "", "app id or name of the bot in bot_profiles (default: the one kow task route picks)")
	taskStartCmd.Flags().String(taskWorkingDirFlag, "", "absolute directory the bot should work in (default: the bot's default_working_dir)")
	taskStartCmd.Flags().String(taskExtraContextFlag, "", "more background for the bot")
	taskStartCmd.Flags().String(taskExternalRefFlag, "", "item outside Kowalski the task is for, such as PROJ-123 or a link to it")
	_ = taskStartCmd.MarkFlagRequired(taskDirectionFlag)
	_ = taskStartCmd.MarkFlagRequired(taskGoalFlag)
	taskSendCmd.Flags().String(taskTextFlag, "", "message to the bot (required)")
	taskSendCmd.Flags().String(taskKindFlag, "context", "what the message is: context, answer, pushback or user_reply; user_reply takes a task waiting for you back to active")
	taskSendCmd.Flags().Bool(taskReopenFlag, false, "take a delivered or closed task back to work first, resuming a closed task's botmux session; without it a closed task takes no message")
	_ = taskSendCmd.MarkFlagRequired(taskTextFlag)
	taskCloseCmd.Flags().String(taskReasonFlag, "", "why the task is closed")
	taskLsCmd.Flags().String(taskDirectionFlag, "", "list only the tasks of this direction")
	taskLsCmd.Flags().String(taskStatusFlag, "", "active, waiting_user, completed, closed, or all (default: every status but closed)")
	taskHandoffCmd.Flags().String(taskFromSessionFlag, "", "the session whose work goes on: a session id, also of a session no task runs, a task's id or the root message id of its thread (required)")
	taskHandoffCmd.Flags().String(taskGoalFlag, "", "what the new task should get done next (required)")
	taskHandoffCmd.Flags().String(taskDirectionFlag, "", "direction of the new task (default: the source's)")
	taskHandoffCmd.Flags().String(taskTitleFlag, "", "title of the new task (default: the first line of --goal)")
	taskHandoffCmd.Flags().String(taskBotFlag, "", "app id or name of the bot in bot_profiles (default: the one kow task route picks for a new task)")
	taskHandoffCmd.Flags().String(taskWorkingDirFlag, "", "absolute directory the bot should work in (default: the bot's default_working_dir)")
	taskHandoffCmd.Flags().String(taskExternalRefFlag, "", "item outside Kowalski the new task is for (default: the source task's)")
	taskHandoffCmd.Flags().String(taskExtraContextFlag, "", "more background for the brief and the bot")
	taskHandoffCmd.Flags().Bool(taskCloseSourceFlag, false, "close the source task once the new task is open")
	taskHandoffCmd.Flags().Bool(taskDryRunFlag, false, "print the source's health, the brief and the bot, but open no thread and close nothing")
	_ = taskHandoffCmd.MarkFlagRequired(taskFromSessionFlag)
	_ = taskHandoffCmd.MarkFlagRequired(taskGoalFlag)
	taskCmd.AddCommand(taskRouteCmd, taskStartCmd, taskSendCmd, taskReopenCmd, taskSetRefCmd, taskCloseCmd, taskLsCmd, taskInspectSessionCmd, taskHandoffCmd)
	rootCmd.AddCommand(taskCmd)
}
