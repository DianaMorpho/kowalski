package service_impl

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

const (
	itemConfigFile = "config.json"
	itemDatabase   = "kowalski.db"
	itemNotesVault = "notes vault"
	itemService    = "kow run service"
	itemRunLog     = "run.log"
	runLogErrorMax = 3
)

type SetupServiceImpl struct {
	ConfigRepo   repo.ConfigRepo
	Database     Database
	BinaryFinder BinaryFinder
	// LookupEnv reads the environment kow setup runs in, to check that the API key of openai is there.
	LookupEnv func(name string) (string, bool)
	// NewNotesStore gives the notes vault the config names.
	NewNotesStore func(config *model.Config) NotesStore
	HookFiles     []HookFile
	// Daemon is nil on a host whose service manager kow does not support.
	Daemon       Daemon
	RunLogReader RunLogReader
	HomePurger   HomePurger
}

// setupPlan is what Plan found, kept for Install to act on.
type setupPlan struct {
	report *model.SetupReport
	config *model.Config
}

func (impl *SetupServiceImpl) Plan(ctx context.Context, request *model.SetupRequest) *model.SetupReport {
	return impl.plan(ctx, request).report
}

func (impl *SetupServiceImpl) Install(ctx context.Context, request *model.SetupRequest) (*model.SetupReport, error) {
	plan := impl.plan(ctx, request)
	var changes []string
	stop := func(step model.SetupStep) *model.SetupReport {
		report := impl.plan(ctx, request).report
		report.Changes, report.StoppedBefore = changes, step
		return report
	}
	if plan.report.Blocked(model.SetupStepCLI, model.SetupStepConfig) {
		return stop(model.SetupStepData), nil
	}
	configChanged := plan.report.Pending(model.SetupStepData, itemConfigFile)
	if configChanged {
		if err := impl.ConfigRepo.Save(ctx, plan.config); err != nil {
			return nil, err
		}
		changes = append(changes, "wrote config.json")
	}
	if plan.report.Pending(model.SetupStepData, itemDatabase) {
		if err := impl.Database.Create(); err != nil {
			return nil, err
		}
		changes = append(changes, "created kowalski.db")
	}
	if plan.report.Blocked(model.SetupStepData) {
		return stop(model.SetupStepNotes), nil
	}
	if plan.report.Pending(model.SetupStepNotes, itemNotesVault) {
		if err := impl.NewNotesStore(plan.config).Init(ctx); err != nil {
			return nil, err
		}
		changes = append(changes, "created the notes vault "+impl.NewNotesStore(plan.config).Root()+" with its git repository")
	}
	if plan.report.Blocked(model.SetupStepNotes) {
		return stop(model.SetupStepHooks), nil
	}
	for _, file := range impl.HookFiles {
		if !plan.report.Pending(model.SetupStepHooks, string(file.Target())) {
			continue
		}
		if err := file.Write(model.KowalskiHooks(file.Target())); err != nil {
			return nil, err
		}
		change := fmt.Sprintf("wrote the %s hooks", file.Target())
		if file.Target().AsksTrust() {
			change += fmt.Sprintf("; %s runs them only after you trust them when it starts next", file.Target())
		}
		changes = append(changes, change)
	}
	switch {
	case plan.report.Pending(model.SetupStepService, itemService):
		if err := impl.Daemon.Install(ctx); err != nil {
			return nil, err
		}
		changes = append(changes, "loaded the kow run service")
	case configChanged && plan.report.Has(model.SetupStepService, itemService, model.SetupOK):
		if err := impl.Daemon.Restart(ctx); err != nil {
			return nil, err
		}
		changes = append(changes, "restarted kow run to read the new config.json")
	}
	return stop(""), nil
}

func (impl *SetupServiceImpl) Inspect(ctx context.Context, request *model.SetupRequest) *model.SetupReport {
	report := &model.SetupReport{}
	impl.checkService(ctx, report)
	impl.checkRunLog(report)
	impl.planHooks(report)
	impl.planNotes(report, request.Config)
	return report
}

func (impl *SetupServiceImpl) Reset(ctx context.Context, purge bool) (*model.SetupReport, error) {
	report := &model.SetupReport{}
	var errs []error
	if impl.Daemon != nil {
		removed, err := impl.Daemon.Remove(ctx)
		errs = append(errs, err)
		if removed {
			report.Changes = append(report.Changes, "stopped and removed the kow run service")
		}
	}
	for _, file := range impl.HookFiles {
		removed, err := file.Remove()
		errs = append(errs, err)
		if removed > 0 {
			report.Changes = append(report.Changes, fmt.Sprintf("removed %d %s hooks", removed, file.Target()))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return report, err
	}
	if !purge {
		report.Changes = append(report.Changes, "kept config.json and kowalski.db")
		return report, nil
	}
	if err := impl.HomePurger.Purge(); err != nil {
		return report, err
	}
	report.Changes = append(report.Changes, "deleted the Kowalski home")
	return report, nil
}

func (impl *SetupServiceImpl) plan(ctx context.Context, request *model.SetupRequest) *setupPlan {
	plan := &setupPlan{report: &model.SetupReport{}, config: request.Config}
	impl.planCLIs(plan.report, request.Config)
	impl.planConfig(plan.report, request.Config)
	impl.planData(ctx, plan.report, plan.config)
	impl.planNotes(plan.report, plan.config)
	impl.planHooks(plan.report)
	impl.planService(ctx, plan.report, request.Service)
	return plan
}

func (impl *SetupServiceImpl) planCLIs(report *model.SetupReport, config *model.Config) {
	llmFix := map[string]string{
		model.LLMCLIAgy:    "install the Antigravity CLI (agy), or pass --llm-cli claude, codex, cursor or openai",
		model.LLMCLIClaude: "install Claude Code (claude), or pass --llm-cli agy, codex, cursor or openai",
		model.LLMCLICodex:  "install the Codex CLI (codex), or pass --llm-cli agy, claude, cursor or openai",
		model.LLMCLICursor: "install the Cursor CLI (cursor-agent), or pass --llm-cli agy, claude, codex or openai",
	}
	clis := []struct{ name, binary, fix string }{
		{name: "botmux", binary: "botmux", fix: "install botmux and put it on PATH"},
		{name: "git", binary: "git", fix: "install git; the notes vault keeps its history in git"},
	}
	switch {
	case config.LLMCLI == model.LLMCLIOpenAI:
		impl.planAPIKey(report, config)
	case config.LLMBin != "":
		clis = append(clis, struct{ name, binary, fix string }{name: config.LLMCLI, binary: config.LLMBin, fix: "fix llm_bin, the executable kow runs as " + config.LLMCLI})
	default:
		clis = append(clis, struct{ name, binary, fix string }{name: config.LLMCLI, binary: model.LLMCLIBinary(config.LLMCLI), fix: llmFix[config.LLMCLI]})
	}
	for _, cli := range clis {
		if path, ok := impl.BinaryFinder.Find(cli.binary); ok {
			report.Add(model.SetupStepCLI, cli.name, model.SetupOK, path, "")
			continue
		}
		report.Add(model.SetupStepCLI, cli.name, model.SetupBlocked, cli.binary+" not found", cli.fix)
	}
}

// planAPIKey checks that the variable named for the API key of openai is set, without ever reading out the key.
func (impl *SetupServiceImpl) planAPIKey(report *model.SetupReport, config *model.Config) {
	name := cmp.Or(config.LLMAPIKeyEnv, llm.DefaultOpenAIAPIKeyEnv)
	item := "openai api key"
	if value, ok := impl.LookupEnv(name); ok && strings.TrimSpace(value) != "" {
		report.Add(model.SetupStepCLI, item, model.SetupOK, "set in "+name, "")
		return
	}
	report.Add(model.SetupStepCLI, item, model.SetupBlocked, name+" is not set",
		fmt.Sprintf("export %s in your shell; kow run as a launchd service does not see your shell, so also run launchctl setenv %s with the key", name, name))
}

// planConfig reports the values that change what kow does; none is required unless urgent decisions also go through
// botmux, which needs the bot and the user.
func (impl *SetupServiceImpl) planConfig(report *model.SetupReport, config *model.Config) {
	if !config.UrgentBotmuxNotifyOn() {
		report.Add(model.SetupStepConfig, "urgent notifications", model.SetupOK, "desktop notifications only", "")
		return
	}
	for _, value := range []struct{ name, value, fix string }{
		{name: "user_open_id", value: config.UserOpenID, fix: "pass --user with your open id in the app of the bot"},
		{name: "urgent_bot_app_id", value: config.UrgentBotAppID, fix: "pass --urgent-bot with the app id of the bot botmux runs to message you"},
	} {
		if value.value == "" {
			report.Add(model.SetupStepConfig, value.name, model.SetupBlocked, "not set, and urgent_botmux_notify is on", value.fix)
			continue
		}
		report.Add(model.SetupStepConfig, value.name, model.SetupOK, value.value, "")
	}
}

func (impl *SetupServiceImpl) planData(ctx context.Context, report *model.SetupReport, config *model.Config) {
	stored, err := impl.ConfigRepo.Get(ctx)
	switch {
	case err != nil:
		report.Add(model.SetupStepData, itemConfigFile, model.SetupBlocked, err.Error(), "fix config.json or delete it")
	case stored == nil:
		report.Add(model.SetupStepData, itemConfigFile, model.SetupPending, "will create it", "")
	case !stored.Equal(config):
		report.Add(model.SetupStepData, itemConfigFile, model.SetupPending, "will update it", "")
	default:
		report.Add(model.SetupStepData, itemConfigFile, model.SetupOK, "up to date", "")
	}
	if impl.Database.Exists() {
		report.Add(model.SetupStepData, itemDatabase, model.SetupOK, "exists", "")
		return
	}
	report.Add(model.SetupStepData, itemDatabase, model.SetupPending, "will create it", "")
}

func (impl *SetupServiceImpl) planNotes(report *model.SetupReport, config *model.Config) {
	store := impl.NewNotesStore(config)
	dir := store.Root()
	if store.Initialized() {
		report.Add(model.SetupStepNotes, itemNotesVault, model.SetupOK, dir+", a git repository", "")
		return
	}
	report.Add(model.SetupStepNotes, itemNotesVault, model.SetupPending,
		fmt.Sprintf("will create %s with directions/, knowledge/, archive/, INDEX.md and a git repository", dir), "")
}

func (impl *SetupServiceImpl) planHooks(report *model.SetupReport) {
	for _, file := range impl.HookFiles {
		target := file.Target()
		name := string(target)
		if _, ok := impl.BinaryFinder.Find(target.Binary()); !ok && target != model.HookTargetBotmux {
			report.Add(model.SetupStepHooks, name, model.SetupSkipped, target.Binary()+" is not installed", "")
			continue
		}
		specs := model.KowalskiHooks(target)
		state, err := file.Read(specs)
		if err != nil {
			report.Add(model.SetupStepHooks, name, model.SetupBlocked, err.Error(), "fix the file; kow setup does not change a file it can not read")
			continue
		}
		notes := hookNotes(state)
		if state.Current {
			report.Add(model.SetupStepHooks, name, model.SetupOK, fmt.Sprintf("%d hooks in %s%s", state.Count, state.Path, notes), "")
			continue
		}
		action := fmt.Sprintf("will add %d hooks to %s", len(specs), state.Path)
		if state.Count > 0 {
			action = fmt.Sprintf("will replace the %d hooks in %s with %d", state.Count, state.Path, len(specs))
		}
		report.Add(model.SetupStepHooks, name, model.SetupPending, action+notes, "")
	}
}

func hookNotes(state *model.HookFileState) string {
	var notes []string
	if state.OtherHomeCount > 0 {
		notes = append(notes, fmt.Sprintf("%d kow hooks of another Kowalski home stay as they are", state.OtherHomeCount))
	}
	if state.Untrusted > 0 {
		notes = append(notes, fmt.Sprintf("codex runs %d of them only after you trust them when codex starts", state.Untrusted))
	}
	if len(notes) == 0 {
		return ""
	}
	return "; " + strings.Join(notes, "; ")
}

func (impl *SetupServiceImpl) planService(ctx context.Context, report *model.SetupReport, wanted bool) {
	if impl.Daemon == nil {
		report.Add(model.SetupStepService, itemService, model.SetupSkipped, "kow setup runs the service with launchd, which this host does not have", "run kow run yourself")
		return
	}
	if !wanted {
		report.Add(model.SetupStepService, itemService, model.SetupSkipped, "--no-service", "")
		return
	}
	status, err := impl.Daemon.Status(ctx)
	switch {
	case err != nil:
		report.Add(model.SetupStepService, itemService, model.SetupBlocked, err.Error(), "")
	case status.Current && status.Loaded && status.PID != 0:
		report.Add(model.SetupStepService, itemService, model.SetupOK, fmt.Sprintf("%s runs kow run, pid %d", status.Label, status.PID), "")
	case status.Current && status.Loaded:
		report.Add(model.SetupStepService, itemService, model.SetupPending,
			fmt.Sprintf("will start kow run, which is not running (last exit: %s)", status.LastExit), "")
	case status.Loaded:
		report.Add(model.SetupStepService, itemService, model.SetupPending, fmt.Sprintf("will rewrite %s and reload %s", status.Path, status.Label), "")
	default:
		report.Add(model.SetupStepService, itemService, model.SetupPending, fmt.Sprintf("will write %s and load %s", status.Path, status.Label), "")
	}
}

func (impl *SetupServiceImpl) checkService(ctx context.Context, report *model.SetupReport) {
	if impl.Daemon == nil {
		report.Add(model.SetupStepService, itemService, model.SetupSkipped, "this host has no launchd", "")
		return
	}
	status, err := impl.Daemon.Status(ctx)
	switch {
	case err != nil:
		report.Add(model.SetupStepService, itemService, model.SetupBlocked, err.Error(), "")
	case !status.Loaded:
		report.Add(model.SetupStepService, itemService, model.SetupPending, status.Label+" is not loaded", "run kow setup install")
	case status.PID == 0:
		report.Add(model.SetupStepService, itemService, model.SetupBlocked,
			fmt.Sprintf("%s is loaded but kow run is not running (last exit: %s)", status.Label, status.LastExit), "see run.log")
	case !status.Current:
		report.Add(model.SetupStepService, itemService, model.SetupPending,
			fmt.Sprintf("kow run is running, pid %d, from a service file another kow or home wrote", status.PID), "run kow setup install")
	default:
		report.Add(model.SetupStepService, itemService, model.SetupOK, fmt.Sprintf("kow run is running, pid %d", status.PID), "")
	}
}

func (impl *SetupServiceImpl) checkRunLog(report *model.SetupReport) {
	log, err := impl.RunLogReader.Read()
	switch {
	case err != nil:
		report.Add(model.SetupStepRunLog, itemRunLog, model.SetupBlocked, err.Error(), "")
	case log == nil:
		report.Add(model.SetupStepRunLog, itemRunLog, model.SetupPending, "kow run has not written it yet", "")
	case log.Healthy():
		report.Add(model.SetupStepRunLog, itemRunLog, model.SetupOK, "last round: "+log.LastRound, "")
	case log.LastRound == "" && len(log.Trailing) == 0:
		report.Add(model.SetupStepRunLog, itemRunLog, model.SetupPending, "kow run has not finished a round yet", "")
	default:
		problems := slices.Concat(log.LastRoundErrors, log.Trailing)
		detail := "no round finished"
		if log.LastRound != "" {
			detail = "last round: " + log.LastRound
		}
		report.Add(model.SetupStepRunLog, itemRunLog, model.SetupBlocked,
			detail+"; errors: "+strings.Join(problems[max(0, len(problems)-runLogErrorMax):], " | "), "see "+log.Path)
	}
}
