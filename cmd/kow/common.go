package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

// openApp opens the Kowalski home with the config the command's flags, the KOWALSKI_ environment variables and
// config.json give.
func openApp(cmd *cobra.Command) (*app.App, *model.Config, error) {
	home, err := app.Home()
	if err != nil {
		return nil, nil, err
	}
	config, err := resolveConfig(cmd, home)
	if err != nil {
		return nil, nil, err
	}
	a, err := app.Open(home, config)
	if err != nil {
		return nil, nil, err
	}
	return a, config, nil
}

func resolveConfig(cmd *cobra.Command, home string) (*model.Config, error) {
	input, err := readConfigInput(cmd)
	if err != nil {
		return nil, err
	}
	return app.NewConfigFacade(home).Resolve(cmd.Context(), input)
}

// readConfigInput reads the config flags the command has and the user set; a flag left at its default does not hide
// the value of the environment or config.json.
func readConfigInput(cmd *cobra.Command) (*facade.ConfigInput, error) {
	input := &facade.ConfigInput{}
	for name, value := range map[string]*string{
		userFlag:          &input.UserOpenID,
		urgentBotFlag:     &input.UrgentBotAppID,
		botFlag:           &input.UrgentBotAppID,
		cliFlag:           &input.LLMCLI,
		llmCLIFlag:        &input.LLMCLI,
		llmBinFlag:        &input.LLMBin,
		modelFlag:         &input.LLMModel,
		llmModelFlag:      &input.LLMModel,
		llmBaseURLFlag:    &input.LLMBaseURL,
		llmAPIKeyEnvFlag:  &input.LLMAPIKeyEnv,
		notesDirFlag:      &input.NotesDir,
		obsidianVaultFlag: &input.ObsidianVault,
		kowalskiBotFlag:   &input.KowalskiBotAppID,
		workChatFlag:      &input.WorkChatID,
		kowalskiUserFlag:  &input.KowalskiUserOpenID,
		messageLinkFlag:   &input.MessageLinkCmd,
		nodeListenFlag:    &input.NodeListen,
	} {
		if flag := cmd.Flags().Lookup(name); flag != nil && flag.Changed {
			*value = flag.Value.String()
		}
	}
	if flag := cmd.Flags().Lookup(botmuxNotifyFlag); flag != nil && flag.Changed {
		notify, err := cmd.Flags().GetBool(botmuxNotifyFlag)
		if err != nil {
			return nil, err
		}
		input.UrgentBotmuxNotify = &notify
	}
	if flag := cmd.Flags().Lookup(dashboardPortFlag); flag != nil && flag.Changed {
		port, err := cmd.Flags().GetInt(dashboardPortFlag)
		if err != nil {
			return nil, err
		}
		input.DashboardPort = port
	}
	if flag := cmd.Flags().Lookup(notesIntervalFlag); flag != nil && flag.Changed {
		interval, err := cmd.Flags().GetDuration(notesIntervalFlag)
		if err != nil {
			return nil, err
		}
		input.NotesInterval = interval
	}
	if flag := cmd.Flags().Lookup(recycleDelayFlag); flag != nil && flag.Changed {
		delay, err := cmd.Flags().GetDuration(recycleDelayFlag)
		if err != nil {
			return nil, err
		}
		input.RecycleDelay = delay
	}
	if flag := cmd.Flags().Lookup(triageMaxAutoRoundsFlag); flag != nil && flag.Changed {
		rounds, err := cmd.Flags().GetInt(triageMaxAutoRoundsFlag)
		if err != nil {
			return nil, err
		}
		input.TriageMaxAutoRounds = rounds
	}
	if flag := cmd.Flags().Lookup(triageQuietWindowFlag); flag != nil && flag.Changed {
		window, err := cmd.Flags().GetDuration(triageQuietWindowFlag)
		if err != nil {
			return nil, err
		}
		input.TriageHumanQuietWindow = window
	}
	return input, nil
}

const (
	userFlag          = "user"
	urgentBotFlag     = "urgent-bot"
	botmuxNotifyFlag  = "urgent-botmux-notify"
	obsidianVaultFlag = "obsidian-vault"
	dashboardPortFlag = "dashboard-port"
	botFlag           = "bot"
	cliFlag           = "cli"
	llmCLIFlag        = "llm-cli"
	llmBinFlag        = "llm-bin"
	modelFlag         = "model"
	llmModelFlag      = "llm-model"
	llmBaseURLFlag    = "llm-base-url"
	llmAPIKeyEnvFlag  = "llm-api-key-env"
	notesIntervalFlag = "notes-interval"
	notesDirFlag      = "notes-dir"
	kowalskiBotFlag   = "kowalski-bot"
	workChatFlag      = "work-chat"
	recycleDelayFlag  = "recycle-delay"
	kowalskiUserFlag  = "kowalski-user"
	messageLinkFlag   = "message-link-cmd"

	triageMaxAutoRoundsFlag = "triage-max-auto-rounds"
	triageQuietWindowFlag   = "triage-human-quiet-window"

	llmCLIUsage   = "LLM kow asks: the agy, claude, codex or cursor CLI, or openai for an OpenAI-compatible endpoint (default: KOWALSKI_LLM_CLI, then llm_cli in config.json, then agy)"
	llmBinUsage   = "executable kow runs as the LLM CLI, such as a wrapper script that sets up what the CLI needs under launchd (default: KOWALSKI_LLM_BIN, then llm_bin in config.json, then the CLI's own command on PATH or in ~/.local/bin: agy, claude, codex or cursor-agent)"
	notesDirUsage = "notes vault, an Obsidian vault kept in git (default: KOWALSKI_NOTES_DIR, then notes_dir in config.json, then notes in the Kowalski home)"
)

// addConfigFlags adds the flags of every config value, for the commands that set up the config.
func addConfigFlags(cmd *cobra.Command) {
	addUserFlag(cmd, "your open id in the app of the bot botmux runs; needed only with --urgent-botmux-notify")
	addUrgentBotFlag(cmd, urgentBotFlag, "app id of the bot botmux runs to message you about urgent decisions; needed only with --urgent-botmux-notify")
	cmd.Flags().Bool(botmuxNotifyFlag, false, "also send urgent decisions to you through botmux, on top of desktop notifications (default: KOWALSKI_URGENT_BOTMUX_NOTIFY, then urgent_botmux_notify in config.json, then off; =false turns off what a lower layer turned on)")
	cmd.Flags().String(llmCLIFlag, "", llmCLIUsage)
	cmd.Flags().String(llmBinFlag, "", llmBinUsage)
	cmd.Flags().String(llmModelFlag, "", "model the LLM CLI or endpoint runs; openai needs one (default: KOWALSKI_LLM_MODEL, then llm_model in config.json, then the CLI's own default)")
	cmd.Flags().String(llmBaseURLFlag, "", "OpenAI-compatible endpoint openai calls (default: KOWALSKI_LLM_BASE_URL, then llm_base_url in config.json, then https://api.openai.com/v1)")
	cmd.Flags().String(llmAPIKeyEnvFlag, "", "name of the environment variable that holds the API key of openai; kow never stores the key (default: KOWALSKI_LLM_API_KEY_ENV, then llm_api_key_env in config.json, then OPENAI_API_KEY)")
	cmd.Flags().Duration(notesIntervalFlag, 0, "time between notes rounds of kow run (default: KOWALSKI_NOTES_INTERVAL, then notes_interval in config.json, then 1h)")
	cmd.Flags().String(notesDirFlag, "", notesDirUsage)
	cmd.Flags().String(obsidianVaultFlag, "", "name Obsidian knows the notes vault by, for links that open a note in Obsidian (default: KOWALSKI_OBSIDIAN_VAULT, then obsidian_vault in config.json, then the folder name)")
	cmd.Flags().Int(dashboardPortFlag, 0, "local port of the dashboard, 0 for any free port (default: KOWALSKI_DASHBOARD_PORT, then dashboard_port in config.json, then 0)")
	cmd.Flags().String(kowalskiBotFlag, "", "app id of the bot that posts the tasks kow task hands to other bots (default: KOWALSKI_KOWALSKI_BOT_APP_ID, then kowalski_bot_app_id in config.json)")
	cmd.Flags().String(workChatFlag, "", "chat where each task kow task hands to a bot gets its own thread (default: KOWALSKI_WORK_CHAT_ID, then work_chat_id in config.json)")
	cmd.Flags().Duration(recycleDelayFlag, 0, "how long the session of a delivered task lives on before Kowalski closes it (default: KOWALSKI_RECYCLE_DELAY, then recycle_delay in config.json, then 30m)")
	cmd.Flags().String(kowalskiUserFlag, "", "your open id in the app of the Kowalski bot, which messages you about the tasks that need you urgently (default: KOWALSKI_KOWALSKI_USER_OPEN_ID, then kowalski_user_open_id in config.json, then the one botmux recorded for that app, then --user)")
	cmd.Flags().Int(triageMaxAutoRoundsFlag, 0, "rounds in a row Kowalski answers or pushes back a bot before it asks you, 0 for the default (default: KOWALSKI_TRIAGE_MAX_AUTO_ROUNDS, then triage_max_auto_rounds in config.json, then 2)")
	cmd.Flags().String(messageLinkFlag, "", "command that finds the links opening the messages of the decision items, run without a shell: it reads {\"message_ids\":[...]} on stdin and prints {\"links\":{\"<id>\":\"<http(s) link>\"}} (default: KOWALSKI_MESSAGE_LINK_CMD, then message_link_cmd in config.json, then none, and items open their session)")
	cmd.Flags().Duration(triageQuietWindowFlag, 0, "how long after you last wrote in a task's thread Kowalski leaves the bot to you (default: KOWALSKI_TRIAGE_HUMAN_QUIET_WINDOW, then triage_human_quiet_window in config.json, then 5m)")
}

func addUserFlag(cmd *cobra.Command, usage string) {
	cmd.Flags().String(userFlag, "", usage+" (default: KOWALSKI_USER_OPEN_ID, then user_open_id in config.json)")
}

func addUrgentBotFlag(cmd *cobra.Command, name, usage string) {
	cmd.Flags().String(name, "", usage+" (default: KOWALSKI_URGENT_BOT_APP_ID, then urgent_bot_app_id in config.json)")
}

func addLLMFlags(cmd *cobra.Command) {
	cmd.Flags().String(cliFlag, "", llmCLIUsage)
	cmd.Flags().String(llmBinFlag, "", llmBinUsage)
	cmd.Flags().String(modelFlag, "", "model the LLM CLI or endpoint runs (default: KOWALSKI_LLM_MODEL, then llm_model in config.json, then the CLI's own default)")
}

func printJSON(cmd *cobra.Command, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode output: %w", err)
	}
	fmt.Fprintln(cmd.OutOrStdout(), string(data))
	return nil
}

func warnUnreachableBots(cmd *cobra.Command, botAppIDs []string) {
	if len(botAppIDs) > 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "botmux daemons not read: %s\n", strings.Join(botAppIDs, ", "))
	}
}
