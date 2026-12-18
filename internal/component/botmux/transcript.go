package botmux

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type entry struct {
	Type      string    `json:"type"`
	UUID      string    `json:"uuid"`
	Timestamp time.Time `json:"timestamp"`
	Cwd       string    `json:"cwd"`
	AITitle   string    `json:"aiTitle"`
	Origin    struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Message struct {
		ID         string          `json:"id"`
		Content    json.RawMessage `json:"content"`
		StopReason string          `json:"stop_reason"`
	} `json:"message"`
	Attachment struct {
		Type   string `json:"type"`
		Prompt string `json:"prompt"`
		Origin struct {
			Kind string `json:"kind"`
		} `json:"origin"`
	} `json:"attachment"`
}

type contentBlock struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Input struct {
		Command string `json:"command"`
	} `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

const (
	botmuxNoticePrefix       = "[BOTMUX_"
	hookBlockedPrefix        = "PreToolUse:Bash hook error"
	humanOrigin              = "human"
	midTurnMessageAttachment = "queued_command"
	endTurnStopReason        = "end_turn"
	responseKindFinal        = "final"
	nothingToSendToken       = "BOTMUX_NOTHING_TO_SEND"
)

var (
	userMessageRegexp = regexp.MustCompile(`(?s)<user_message>(.*?)</user_message>`)
	senderRegexp      = regexp.MustCompile(`<sender\b[^>]*\bopen_id="([^"]*)"`)
	botSenderRegexp   = regexp.MustCompile(`<sender\b[^>]*\btype="bot"`)
	botMentionRegexp  = regexp.MustCompile(`^(?:\[用户引用了消息[^\n]*\]\r?\n)*\[来自 .+? 的 @mention\]`)
	locationRegexp    = regexp.MustCompile(`<message_location\b[^>]*\bmessage_id="(om_\w+)"`)
	// botmux send prints "✓ 已发送 <id>" and a JSON line with "messageId"; a pipe such as `| tail -1` may keep only one of them.
	sentMessageIDRegexp = regexp.MustCompile(`已发送 (om_\w+)|"messageId":"(om_\w+)"`)
	sendRefusedRegexp   = regexp.MustCompile(`botmux send refused|无可 @ 对象`)
	// A headless turn's prompt holds botmux's instructions for headless sessions and the caller's task.
	headlessSessionRegexp = regexp.MustCompile(`<botmux_headless_session\b`)
	headlessTaskRegexp    = regexp.MustCompile(`(?s)<botmux_task\b[^>]*>(.*?)</botmux_task>`)
)

type transcriptParser struct {
	transcript   *model.Transcript
	pendingSends []*pendingSend
	// headless is set while the session runs a turn without a chat, whose final answer is the assistant's text
	// rather than a botmux send.
	headless bool
}

type pendingSend struct {
	toolUseID  string
	responseID string
	lineStart  int64
	messages   []*model.SessionMessage
}

// ParseTranscript reads a Claude Code transcript. headless says whether the session runs without a chat where the
// transcript starts; a prompt botmux sends a headless turn sets it, and a chat message clears it.
func ParseTranscript(r io.Reader, headless bool) (*model.Transcript, int64, error) {
	parser := &transcriptParser{headless: headless, transcript: &model.Transcript{
		HumanMessages:        []*model.HumanMessage{},
		BotMessages:          []*model.BotMessage{},
		SessionMessages:      []*model.SessionMessage{},
		SystemMessages:       []*model.Message{},
		ExternalMessageIDMap: map[string]string{},
	}}
	var offset int64
	reader := bufio.NewReader(r)
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return parser.transcript, parser.offsetBeforePendingSends(offset), nil
		}
		if err != nil {
			return parser.transcript, parser.offsetBeforePendingSends(offset), fmt.Errorf("read transcript line: %w", err)
		}
		parser.addLine(line, offset)
		offset += int64(len(line))
	}
}

func (p *transcriptParser) addLine(line []byte, lineStart int64) {
	var e entry
	if err := json.Unmarshal(bytes.TrimSpace(line), &e); err != nil {
		return
	}
	switch e.Type {
	case "ai-title":
		p.transcript.Title = e.AITitle
	case "user":
		var content string
		if e.Origin.Kind == humanOrigin && json.Unmarshal(e.Message.Content, &content) == nil {
			p.addInbound(e, content)
		}
		p.settleSends(e)
	case "attachment":
		if e.Attachment.Type == midTurnMessageAttachment && e.Attachment.Origin.Kind == humanOrigin {
			p.addInbound(e, e.Attachment.Prompt)
		}
	case "assistant":
		p.keepSendsOfEarlierResponses(e.Message.ID)
		p.addPendingSends(e, lineStart)
		p.addHeadlessAnswer(e)
	}
}

// addInbound takes the task of a headless turn's prompt as the user's message, since it is what the local caller
// asked; any other inbound message is read as it was sent in a chat, and ends the headless turns.
func (p *transcriptParser) addInbound(e entry, content string) {
	if headlessSessionRegexp.MatchString(content) {
		p.headless = true
		task := headlessTaskRegexp.FindStringSubmatch(content)
		if task == nil {
			return
		}
		message := model.Message{ID: e.UUID, At: e.Timestamp, Sender: model.SenderHuman, Text: strings.TrimSpace(task[1])}
		p.transcript.HumanMessages = append(p.transcript.HumanMessages, &model.HumanMessage{Message: message})
		return
	}
	if senderRegexp.MatchString(content) {
		p.headless = false
	}
	addInboundMessage(p.transcript, e, content)
}

// addHeadlessAnswer takes the text that ends a headless turn as the session's final message, which botmux hands to
// the caller in place of a botmux send.
func (p *transcriptParser) addHeadlessAnswer(e entry) {
	if !p.headless || e.Message.StopReason != endTurnStopReason {
		return
	}
	var blocks []contentBlock
	if json.Unmarshal(e.Message.Content, &blocks) != nil {
		return
	}
	var texts []string
	for _, block := range blocks {
		if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			texts = append(texts, strings.TrimSpace(block.Text))
		}
	}
	text := strings.Join(texts, "\n\n")
	if text == "" || text == nothingToSendToken {
		return
	}
	p.transcript.SessionMessages = append(p.transcript.SessionMessages, &model.SessionMessage{
		Message:      model.Message{ID: e.UUID, At: e.Timestamp, Sender: model.SenderSession, Text: text},
		ResponseKind: responseKindFinal,
	})
}

func (p *transcriptParser) addPendingSends(e entry, lineStart int64) {
	var blocks []contentBlock
	if json.Unmarshal(e.Message.Content, &blocks) != nil {
		return
	}
	for _, block := range blocks {
		if block.Type != "tool_use" || block.Name != "Bash" {
			continue
		}
		messages := parseSendCommands(block.Input.Command)
		if len(messages) == 0 {
			continue
		}
		for i, message := range messages {
			message.ID = buildSessionMessageID(block.ID, i)
			message.At = e.Timestamp
		}
		fillContentFileText(messages, e.Cwd)
		p.pendingSends = append(p.pendingSends, &pendingSend{toolUseID: block.ID, responseID: e.Message.ID, lineStart: lineStart, messages: messages})
	}
}

func (p *transcriptParser) settleSends(e entry) {
	var blocks []contentBlock
	if json.Unmarshal(e.Message.Content, &blocks) != nil {
		return
	}
	for _, block := range blocks {
		var output string
		if block.Type != "tool_result" || json.Unmarshal(block.Content, &output) != nil {
			continue
		}
		sentMessageIDs := findSentMessageIDs(output)
		for i, sentMessageID := range sentMessageIDs {
			p.transcript.ExternalMessageIDMap[buildSessionMessageID(block.ToolUseID, i)] = sentMessageID
		}
		index := slices.IndexFunc(p.pendingSends, func(send *pendingSend) bool { return send.toolUseID == block.ToolUseID })
		if index < 0 {
			continue
		}
		sent := selectSentMessages(p.pendingSends[index].messages, output, len(sentMessageIDs))
		p.transcript.SessionMessages = append(p.transcript.SessionMessages, sent...)
		p.pendingSends = slices.Delete(p.pendingSends, index, index+1)
	}
}

func selectSentMessages(messages []*model.SessionMessage, output string, sentCount int) []*model.SessionMessage {
	switch {
	case strings.HasPrefix(output, hookBlockedPrefix):
		return nil
	case sendRefusedRegexp.MatchString(output):
		return messages[:min(sentCount, len(messages))]
	default:
		return messages
	}
}

func (p *transcriptParser) keepSendsOfEarlierResponses(responseID string) {
	var waiting []*pendingSend
	for _, send := range p.pendingSends {
		if send.responseID == responseID {
			waiting = append(waiting, send)
			continue
		}
		p.transcript.SessionMessages = append(p.transcript.SessionMessages, send.messages...)
	}
	p.pendingSends = waiting
}

func (p *transcriptParser) offsetBeforePendingSends(offset int64) int64 {
	for _, send := range p.pendingSends {
		offset = min(offset, send.lineStart)
	}
	return offset
}

func addInboundMessage(transcript *model.Transcript, e entry, content string) {
	message := model.Message{ID: e.UUID, At: e.Timestamp, Text: strings.TrimSpace(content)}
	envelope := userMessageRegexp.FindStringSubmatch(content)
	if envelope != nil {
		message.Text = strings.TrimSpace(envelope[1])
		if location := locationRegexp.FindStringSubmatch(userMessageRegexp.ReplaceAllString(content, "")); location != nil {
			message.ExternalMessageID = location[1]
		}
	}
	if sender := senderRegexp.FindStringSubmatch(content); sender != nil {
		if botSenderRegexp.MatchString(content) {
			message.Sender = model.SenderBot
			transcript.BotMessages = append(transcript.BotMessages, &model.BotMessage{Message: message, SenderOpenID: sender[1]})
			return
		}
		message.Sender = model.SenderHuman
		transcript.HumanMessages = append(transcript.HumanMessages, &model.HumanMessage{Message: message, SenderOpenID: sender[1]})
		return
	}
	if botMentionRegexp.MatchString(message.Text) {
		message.Sender = model.SenderBot
		transcript.BotMessages = append(transcript.BotMessages, &model.BotMessage{Message: message})
		return
	}
	if envelope != nil || strings.HasPrefix(message.Text, botmuxNoticePrefix) {
		message.Sender = model.SenderSystem
		transcript.SystemMessages = append(transcript.SystemMessages, &message)
		return
	}
	message.Sender = model.SenderHuman
	transcript.HumanMessages = append(transcript.HumanMessages, &model.HumanMessage{Message: message})
}

func findSentMessageIDs(output string) []string {
	var ids []string
	for _, match := range sentMessageIDRegexp.FindAllStringSubmatch(output, -1) {
		ids = append(ids, cmp.Or(match[1], match[2]))
	}
	return slices.Compact(ids)
}

func buildSessionMessageID(toolUseID string, sendIndex int) string {
	return fmt.Sprintf("%s:%d", toolUseID, sendIndex)
}
