package facade

import (
	"context"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/service"
)

const (
	blockedSendLead      = "这条 botmux send 没有声明要不要用户处理，所以没有发出去。"
	unknownNeedsTemplate = "不认识的值："
	blockedMentionLead   = "这条 botmux send 要 @用户，所以没有发出去。本会话由 Kowalski 副手托管，只有 Kowalski 有 @用户的权利；请改用 --no-mention 在本 Thread 回复并声明 USER_ACTION，由 Kowalski 负责代答、把关并在必要时转交用户。"
	blockedNotFinalLead  = "这条 botmux send 要用户处理（USER_ACTION 是 decide、review、operate 或 track），却没有标 --response-kind final，所以没有发出去。本会话由 Kowalski 副手托管，Kowalski 只接手每轮的最终答复，标成 progress 或 auxiliary、或者不写 --response-kind（botmux 默认按 progress）的消息会被漏掉。要用户处理的消息请加 --response-kind final 重发；只汇报阶段进度的消息请改成 USER_ACTION=info。"
)

type SendCheckFacade struct {
	SendCheckService service.SendCheckService
}

// CheckToolCall answers a CLI's PreToolUse hook: in a session Kowalski manages, it blocks a shell call whose botmux send does not
// start with a valid USER_ACTION, and tells the session what the values mean; in the session of a task Kowalski handed
// to its bot, it also blocks a send that mentions the user while the user is away from the task's thread, and a send
// that asks the user to act without --response-kind final; the Kowalski bot's session does both freely.
func (f *SendCheckFacade) CheckToolCall(ctx context.Context, runtime string, input []byte) (*HookOutput, error) {
	protocol, err := protocolFor(runtime)
	if err != nil {
		return nil, err
	}
	call, err := protocol.readShellCall(input)
	if err != nil {
		return nil, err
	}
	if call.Command == "" {
		return &HookOutput{}, nil
	}
	check := f.SendCheckService.CheckSend(ctx, call.Command)
	if check.Passed() {
		return &HookOutput{}, nil
	}
	var reasons []string
	if check.MentionsUser {
		reasons = append(reasons, blockedMentionLead+"\n")
	}
	if check.AsksUserWithoutFinal {
		reasons = append(reasons, blockedNotFinalLead+"\n")
	}
	if !check.NeedsPassed() {
		reason := blockedSendLead + "\n" + f.SendCheckService.SendNeedsRule()
		if values := xslices.Filter(check.InvalidValues(), func(value string) bool { return value != "" }); len(values) > 0 {
			reason += unknownNeedsTemplate + strings.Join(values, "、") + "\n"
		}
		reasons = append(reasons, reason)
	}
	return protocol.block(strings.Join(reasons, "\n")), nil
}
