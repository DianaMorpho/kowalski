package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	notesSummaryLines = 30
	fullFlag          = "full"
	limitFlag         = "limit"
	quoteFlag         = "quote"
	allFlag           = "all"
	replyFlag         = "reply"
)

var (
	errSomeNotesFailed = errors.New("the notes of some directions were not updated, see their error")
	errBadCommentID    = errors.New("comment id must be a number")
)

var dirUpdateNotesCmd = &cobra.Command{
	Use:   "update-notes [name]",
	Short: "Add what the sessions reported and what you decided since the last update to a direction's notes file in the notes vault, applying your open comments and keeping your own edits (every direction if no name is given)",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		if len(args) == 1 {
			update, err := a.DirectionFacade.UpdateNotes(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return printJSON(cmd, update)
		}
		updates, err := a.DirectionFacade.UpdateAllNotes(cmd.Context())
		if printErr := printJSON(cmd, updates); printErr != nil {
			return printErr
		}
		if err != nil {
			return err
		}
		if slices.ContainsFunc(updates, func(update *facade.NotesUpdateView) bool { return update.Error != "" }) {
			return errSomeNotesFailed
		}
		return nil
	},
}

var dirCompactNotesCmd = &cobra.Command{
	Use:   "compact-notes <name>",
	Short: "Rewrite a direction's existing notes into the target character budget, applying your open comments and keeping your own edits",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		update, err := a.DirectionFacade.CompactNotes(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		return printJSON(cmd, update)
	},
}

var dirNotesCmd = &cobra.Command{
	Use:   "notes <name>",
	Short: "Print where a direction's notes file is, when Kowalski last wrote it, its open comments and the start of the notes (all of it with --full)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		full, err := cmd.Flags().GetBool(fullFlag)
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		view, err := a.DirectionFacade.Notes(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		if full {
			fmt.Fprint(cmd.OutOrStdout(), view.Markdown)
			return nil
		}
		printNotesSummary(cmd, view)
		return nil
	},
}

var dirImportNoteCmd = &cobra.Command{
	Use:   "import-note <name> <file.md>",
	Short: "Make a Markdown file the notes of a direction, such as notes exported from where you kept them before; Kowalski carries on from it and keeps how far the notes cover",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		data, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		view, err := a.DirectionFacade.ImportNotes(cmd.Context(), args[0], string(data))
		if err != nil {
			return err
		}
		printNotesSummary(cmd, view)
		return nil
	},
}

var dirNotesHistoryCmd = &cobra.Command{
	Use:   "notes-history <name> [commit]",
	Short: "List the commits that changed a direction's notes file, newest first, or print what one commit changed",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		limit, err := cmd.Flags().GetInt(limitFlag)
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		if len(args) == 2 {
			diff, err := a.DirectionFacade.NotesDiff(cmd.Context(), args[0], args[1])
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.OutOrStdout(), diff)
			return nil
		}
		commits, err := a.DirectionFacade.NotesHistory(cmd.Context(), args[0], limit)
		if err != nil {
			return err
		}
		return printJSON(cmd, commits)
	},
}

var dirCommentCmd = &cobra.Command{
	Use:   "comment",
	Short: "Leave comments on a direction's notes that the next notes update applies, list, edit or delete them, and resolve them",
}

var dirCommentAddCmd = &cobra.Command{
	Use:   "add <name> <text>",
	Short: "Leave a comment on a direction's notes, such as a correction or a rule for how to write them",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		quote, err := cmd.Flags().GetString(quoteFlag)
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		comment, err := a.DirectionFacade.AddNoteComment(cmd.Context(), args[0], string(model.NoteCommentFromCLI), facade.NoteQuoteInput{Text: quote}, args[1])
		if err != nil {
			return err
		}
		return printJSON(cmd, comment)
	},
}

var dirCommentLsCmd = &cobra.Command{
	Use:   "ls <name>",
	Short: "List the open comments on a direction's notes (every comment with --all)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		all, err := cmd.Flags().GetBool(allFlag)
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		comments, err := a.DirectionFacade.ListNoteComments(cmd.Context(), args[0], all)
		if err != nil {
			return err
		}
		return printJSON(cmd, comments)
	},
}

var dirCommentEditCmd = &cobra.Command{
	Use:   "edit <id> <text>",
	Short: "Change what an open comment asks",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return errBadCommentID
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		comment, err := a.DirectionFacade.EditNoteComment(cmd.Context(), id, args[1])
		if err != nil {
			return err
		}
		return printJSON(cmd, comment)
	},
}

var dirCommentDeleteCmd = &cobra.Command{
	Use:   "delete <id>",
	Short: "Delete an open comment, such as one left by mistake",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return errBadCommentID
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		if err := a.DirectionFacade.DeleteNoteComment(cmd.Context(), id); err != nil {
			return err
		}
		return printJSON(cmd, map[string]int64{"deleted": id})
	},
}

var dirCommentResolveCmd = &cobra.Command{
	Use:   "resolve <id>",
	Short: "Resolve a comment so the notes updates no longer apply it",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return errBadCommentID
		}
		reply, err := cmd.Flags().GetString(replyFlag)
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		comment, err := a.DirectionFacade.ResolveNoteComment(cmd.Context(), id, reply)
		if err != nil {
			return err
		}
		return printJSON(cmd, comment)
	},
}

func printNotesSummary(cmd *cobra.Command, view *facade.NotesView) {
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Direction: %s\n", view.Direction)
	if !view.Written {
		fmt.Fprintln(out, "Notes: not written yet; kow dir update-notes writes them")
	} else {
		fmt.Fprintf(out, "Notes: %s\n", view.Path)
		fmt.Fprintf(out, "Updated: %s\n", formatNotesTime(view.UpdatedAt))
		fmt.Fprintf(out, "Covers messages until: %s\n", formatNotesTime(view.CoveredUntil))
	}
	fmt.Fprintf(out, "Open comments: %d\n", len(view.OpenComments))
	for _, comment := range view.OpenComments {
		fmt.Fprintf(out, "  #%d [%s] %s\n", comment.ID, comment.Source, strings.ReplaceAll(comment.Body, "\n", " "))
	}
	if view.Markdown == "" {
		return
	}
	lines := strings.Split(strings.TrimSpace(view.Markdown), "\n")
	fmt.Fprintf(out, "\n%s\n", strings.Join(lines[:min(len(lines), notesSummaryLines)], "\n"))
	if len(lines) > notesSummaryLines {
		fmt.Fprintf(out, "\n… %d more lines; kow dir notes --full prints all\n", len(lines)-notesSummaryLines)
	}
}

func formatNotesTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}

func init() {
	addLLMFlags(dirUpdateNotesCmd)
	addLLMFlags(dirCompactNotesCmd)
	dirNotesCmd.Flags().Bool(fullFlag, false, "print the whole notes as Markdown")
	dirNotesHistoryCmd.Flags().Int(limitFlag, 20, "most commits to list")
	dirCommentAddCmd.Flags().String(quoteFlag, "", "the words or the section of the notes the comment is about")
	dirCommentLsCmd.Flags().Bool(allFlag, false, "also list the resolved comments")
	dirCommentResolveCmd.Flags().String(replyFlag, "", "why the comment is resolved")
	dirCommentCmd.AddCommand(dirCommentAddCmd, dirCommentLsCmd, dirCommentEditCmd, dirCommentDeleteCmd, dirCommentResolveCmd)
	dirCmd.AddCommand(dirUpdateNotesCmd, dirCompactNotesCmd, dirNotesCmd, dirImportNoteCmd, dirNotesHistoryCmd, dirCommentCmd)
}
