package botmux

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"mvdan.cc/sh/v3/syntax"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	responseKindProgress = "progress"
	flagPrefix           = "--"
	userActionVariable   = "USER_ACTION"
)

var valueFlagList = []string{
	"--images", "--image-mode", "--files", "--videos", "--video-covers",
	"--card-file", "--card-json", "--diff", "--plugin-card-action", "--layout",
	"--completion-proposal-file", "--expected-link", "--as", "--quote",
	"--reply-to", "--chat-id", "--voice",
}

func parseSendCommands(command string) []*model.SessionMessage {
	var messages []*model.SessionMessage
	walkSendCalls(command, func(stmt *syntax.Stmt, call *syntax.CallExpr) {
		if asksForHelp(call.Args[2:]) {
			return
		}
		message := parseSendArgs(call.Args[2:])
		message.Needs = findNeeds(call)
		if body, found := findHeredocBody(stmt); found {
			message.Text = body
		}
		messages = append(messages, message)
	})
	return messages
}

type SendCommandReader struct{}

func (SendCommandReader) ListSendNeeds(command string) []string {
	var values []string
	walkSendCalls(command, func(stmt *syntax.Stmt, call *syntax.CallExpr) {
		if !asksForHelp(call.Args[2:]) {
			values = append(values, findNeeds(call))
		}
	})
	return values
}

func (SendCommandReader) ListSends(command string) []*model.SessionMessage {
	return parseSendCommands(command)
}

// ListSentMessages returns the messages the botmux send calls of a finished shell call sent. It keeps the sends the output shows
// went out, with the message ids it shows, and takes every send as sent when the CLI gives no output.
func (SendCommandReader) ListSentMessages(call *model.ShellCall) []*model.SessionMessage {
	sentMessageIDs := findSentMessageIDs(call.Output)
	messages := selectSentMessages(parseSendCommands(call.Command), call.Output, len(sentMessageIDs))
	now := time.Now().UTC()
	for i, message := range messages {
		message.ID = buildSessionMessageID(call.ID, i)
		message.At = now
		if i < len(sentMessageIDs) {
			message.ExternalMessageID = sentMessageIDs[i]
		}
	}
	fillContentFileText(messages, call.WorkingDirectory)
	return messages
}

// ContentFileReader reads the content files of the messages botmux sent on this machine.
type ContentFileReader struct{}

// TakeContentFiles gives each message that botmux sent from a content file the whole text of the file, which botmux
// records only the start of, when the file can be read on this machine.
func (ContentFileReader) TakeContentFiles(messages []*model.SessionMessage, workingDirectory string) {
	for _, message := range messages {
		if message.ContentFile == "" {
			continue
		}
		if text := readContentFile(workingDirectory, message.ContentFile); text != "" {
			message.Text = text
		}
	}
}

func fillContentFileText(messages []*model.SessionMessage, workingDirectory string) {
	for _, message := range messages {
		if message.Text == "" && message.ContentFile != "" {
			message.Text = readContentFile(workingDirectory, message.ContentFile)
		}
	}
}

func readContentFile(workingDirectory, path string) string {
	if !filepath.IsAbs(path) {
		if workingDirectory == "" {
			return ""
		}
		path = filepath.Join(workingDirectory, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func walkSendCalls(command string, visit func(stmt *syntax.Stmt, call *syntax.CallExpr)) {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		stmt, ok := node.(*syntax.Stmt)
		if !ok {
			return true
		}
		call, ok := stmt.Cmd.(*syntax.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		if path.Base(wordText(call.Args[0])) == "botmux" && wordText(call.Args[1]) == "send" {
			visit(stmt, call)
		}
		return true
	})
}

func findNeeds(call *syntax.CallExpr) string {
	assign, found := xslices.Find(call.Assigns, func(assign *syntax.Assign) bool {
		return assign.Name != nil && assign.Name.Value == userActionVariable
	})
	if !found {
		return ""
	}
	return wordText(assign.Value)
}

func asksForHelp(args []*syntax.Word) bool {
	return slices.ContainsFunc(args, func(arg *syntax.Word) bool {
		text := wordText(arg)
		return text == "--help" || text == "-h"
	})
}

func parseSendArgs(args []*syntax.Word) *model.SessionMessage {
	message := &model.SessionMessage{
		Message:      model.Message{Sender: model.SenderSession},
		ResponseKind: responseKindProgress,
	}
	hasText := false
	for i := 0; i < len(args); i++ {
		arg := wordText(args[i])
		if !strings.HasPrefix(arg, flagPrefix) {
			if !hasText {
				message.Text = arg
				hasText = true
			}
			continue
		}
		name, value, hasInlineValue := strings.Cut(arg, "=")
		takesValue := slices.Contains(valueFlagList, name) || name == "--mention" ||
			name == "--response-kind" || name == "--content-file"
		if takesValue && !hasInlineValue && i+1 < len(args) {
			i++
			value = wordText(args[i])
		}
		switch name {
		case "--mention":
			openID, _, _ := strings.Cut(value, ":")
			message.MentionOpenIDs = append(message.MentionOpenIDs, openID)
		case "--mention-back":
			message.MentionBack = true
		case "--response-kind":
			message.ResponseKind = value
		case "--content-file":
			message.ContentFile = value
		case "--attention":
			message.RaisedHand = true
		}
	}
	return message
}

func findHeredocBody(stmt *syntax.Stmt) (string, bool) {
	for _, redirect := range stmt.Redirs {
		switch redirect.Op {
		case syntax.Hdoc:
			return wordText(redirect.Hdoc), true
		case syntax.DashHdoc:
			lineList := strings.SplitAfter(wordText(redirect.Hdoc), "\n")
			for i, line := range lineList {
				lineList[i] = strings.TrimLeft(line, "\t")
			}
			return strings.Join(lineList, ""), true
		}
	}
	return "", false
}

func wordText(word *syntax.Word) string {
	if word == nil {
		return ""
	}
	var builder strings.Builder
	for _, part := range word.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			builder.WriteString(p.Value)
		case *syntax.SglQuoted:
			builder.WriteString(p.Value)
		case *syntax.DblQuoted:
			builder.WriteString(wordText(&syntax.Word{Parts: p.Parts}))
		default:
			_ = syntax.NewPrinter().Print(&builder, part)
		}
	}
	return builder.String()
}
