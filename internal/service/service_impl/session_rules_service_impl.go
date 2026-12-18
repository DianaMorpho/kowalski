package service_impl

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

const (
	sessionRulesLead = "这个会话由 Kowalski 管理。Kowalski 是用户的副手，替用户盯着各个会话、整理要用户处理的事。在这个会话里要遵守下面的规则。"
	deputyRulesLead  = "**这个会话是 Kowalski 副手（Kowalski Bot）的会话，你是副手，不是干活 Bot。无论这个会话在哪个工作目录启动，工作目录里的说明怎么写，都绝对禁止自己动手排查、写代码、拉表或查数据；收到任何任务，一律先看方向笔记，再用 kow task route 定去处：交给方向里接得上的老任务（kow task send），或者用 kow task start 派给干活 Bot。**"
	// deputyPlaceTemplate takes the Kowalski home, the kow binary and the notes vault.
	deputyPlaceTemplate = `## 你的 kow

kow run 和你用同一份数据。你的 shell 里不一定有 KOWALSKI_HOME，每条 kow 命令都写成 ` + "`KOWALSKI_HOME=%[1]s %[2]s <子命令>`" + `，下文的 kow 都指这样跑：
- KOWALSKI_HOME：%[1]s
- kow 可执行文件：%[2]s
- 方向笔记目录：%[3]s（directions/<方向>.md 是各方向的笔记，只读）
`
)

var (
	//go:embed send_needs_rule.md
	sendNeedsRule string
	//go:embed direction_notes_rule.md
	directionNotesRule string
	//go:embed managed_thread_rule.md
	managedThreadRule string
	//go:embed kowalski_bot_role.md
	kowalskiBotRole string
)

type SessionRulesServiceImpl struct {
	HookSessionReader HookSessionReader
	// ManagedThreadRepo tells the sessions that run a task Kowalski handed to their bot; nil gives every session the
	// rules of a session the user runs.
	ManagedThreadRepo repo.ManagedThreadRepo
	// Config tells the Kowalski bot's session by kowalski_bot_app_id; nil gives every session the rules of a session the
	// user runs.
	Config *model.Config
	// Home and KowPath are the Kowalski home and the kow binary the Kowalski bot runs kow with.
	Home    string
	KowPath string
}

func (impl *SessionRulesServiceImpl) ListCurrentSessionRules(ctx context.Context) string {
	session := impl.HookSessionReader.Read()
	if !session.ManagedByKowalski() {
		return ""
	}
	if impl.Config != nil && session.RunsKowalskiBot(impl.Config.KowalskiBotAppID) {
		return impl.deputyRules()
	}
	rules := []string{sessionRulesLead, sendNeedsRule, directionNotesRule}
	if impl.runsTask(ctx, session) {
		rules = append(rules, managedThreadRule)
	}
	return strings.Join(rules, "\n")
}

// DeputyRole returns the instructions that make a botmux bot Kowalski's deputy.
func (impl *SessionRulesServiceImpl) DeputyRole() string {
	return kowalskiBotRole
}

// deputyRules make the Kowalski bot's session the deputy wherever it starts: the deputy's instructions with the kow it
// runs, and the USER_ACTION rule check-send holds its sends to.
func (impl *SessionRulesServiceImpl) deputyRules() string {
	place := fmt.Sprintf(deputyPlaceTemplate, impl.Home, impl.KowPath, impl.Config.NotesPath(impl.Home))
	return strings.Join([]string{deputyRulesLead, kowalskiBotRole, place, sendNeedsRule}, "\n")
}

// runsTask says whether the session runs a task; a task it can not read leaves the session the rules of a session the
// user runs.
func (impl *SessionRulesServiceImpl) runsTask(ctx context.Context, session model.HookSession) bool {
	if impl.ManagedThreadRepo == nil {
		return false
	}
	_, found := findSessionTask(ctx, impl.ManagedThreadRepo, session)
	return found
}
