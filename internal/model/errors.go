package model

import "errors"

var (
	ErrNotFound  = errors.New("not found")
	ErrExists    = errors.New("already exists")
	ErrEmptyName = errors.New("name is empty")

	ErrSessionInTwoDirections = errors.New("a session can belong to only one direction")

	ErrUnknownNeeds     = errors.New("unknown needs")
	ErrNoDecisionNeeded = errors.New("message needs no decision")
	ErrUnknownStatus    = errors.New("unknown status, use pending, handled or closed")
	ErrUnknownFilter    = errors.New("unknown queue filter")
	ErrEmptyNotes       = errors.New("notes are empty")

	ErrNoteChanged  = errors.New("notes file changed after it was read")
	ErrEmptyComment = errors.New("comment is empty")
	// ErrCommentResolved is a change to a comment Kowalski or the user already resolved, which no longer changes.
	ErrCommentResolved = errors.New("comment is resolved")

	ErrTranscriptUnreadable = errors.New("transcript cannot be opened")

	ErrEmptyReply         = errors.New("reply is empty")
	ErrReplyUnsupported   = errors.New("the dashboard cannot reply to this session")
	ErrNoBot              = errors.New("no bot chosen")
	ErrRelativeWorkingDir = errors.New("working directory must be an absolute path")
	ErrEmptyTask          = errors.New("task is empty")
	ErrBotmuxCallFailed   = errors.New("botmux call failed")

	ErrUnknownBot    = errors.New("unknown bot")
	ErrBadBotProfile = errors.New("bad bot profile")
	ErrNoBotProfiles = errors.New("no bot profiles: list the bots Kowalski can hand tasks to in bot_profiles of config.json or in bot_profiles.json")
	// ErrNoOpenID is a bot whose open id in the Kowalski bot's app is unknown, which a mention needs.
	ErrNoOpenID           = errors.New("open id in the Kowalski bot's app unknown: set open_id in its bot profile, or have the Kowalski bot see the bot in a chat once")
	ErrNoKowalskiBot      = errors.New("kowalski_bot_app_id is not set: Kowalski posts the tasks as this bot")
	ErrNoWorkChat         = errors.New("work_chat_id is not set: Kowalski opens each task's thread in this chat")
	ErrEmptyTaskGoal      = errors.New("task goal is empty")
	ErrTaskClosed         = errors.New("task is closed")
	ErrEmptyTaskRef       = errors.New("no task given: give its id, the root message id of its thread or its session id")
	ErrEmptyTaskMessage   = errors.New("message to the task's bot is empty")
	ErrUnknownTaskStatus  = errors.New("unknown task status, use active, waiting_user, completed, closed or all")
	ErrUnknownSendKind    = errors.New("unknown send kind, use context, answer, pushback or user_reply")
	ErrTaskMessageTooLong = errors.New("message is too long for one chat message")
	ErrBadSessionID       = errors.New("not a full botmux session id")
	ErrBadTriageVerdict   = errors.New("the LLM's triage verdict can not be used")
	ErrBadRoute           = errors.New("the LLM's route can not be used")
	ErrEmptyHandoffSource = errors.New("no source given: give --from-session a task id, the root message id of its thread or a session id")
	ErrHandoffNoDirection = errors.New("the source session is in no direction: name the new task's direction with --direction")
	// ErrTaskChanged is a task another kow changed between reading and storing it, such as one closed or reopened meanwhile.
	ErrTaskChanged       = errors.New("task changed meanwhile, try again")
	ErrNoKowalskiUser    = errors.New("kowalski_user_open_id is not set and botmux recorded none")
	ErrUnsafeMessageLink = errors.New("not an http or https link")

	ErrEarlierStepFailed = errors.New("skipped because an earlier step failed")

	ErrUnknownLLMCLI         = errors.New("unknown LLM CLI")
	ErrNegativeNotesInterval = errors.New("notes interval is negative")
	ErrNegativeRecycleDelay  = errors.New("recycle delay is negative")
	ErrNegativeTriageRounds  = errors.New("triage max auto rounds is negative")
	ErrNegativeQuietWindow   = errors.New("triage human quiet window is negative")
	ErrNegativeBudget        = errors.New("monthly_budget_usd is negative")
	ErrBadDashboardPort      = errors.New("dashboard port must be between 0 and 65535")
	ErrBadNodeListen         = errors.New("node_listen must be a host:port with a port between 1 and 65535")
	ErrOpenAINeedsModel      = errors.New("llm_cli openai needs llm_model")
	// ErrBadAPIKeyEnv never quotes the value, which may be a key pasted by mistake.
	ErrBadAPIKeyEnv         = errors.New("llm_api_key_env must name an environment variable, such as OPENAI_API_KEY, not hold the key")
	ErrBotmuxNotifyNeedsBot = errors.New("urgent_botmux_notify needs urgent_bot_app_id and user_open_id: set them with kow setup install")

	ErrNoDatabase       = errors.New("no kowalski.db to migrate")
	ErrSameHome         = errors.New("the home to migrate from is the Kowalski home itself")
	ErrSourceInsideHome = errors.New("the home to migrate from is inside the Kowalski home")
	ErrHomeHasData      = errors.New("the Kowalski home already has kowalski.db or config.json: pass --force to replace the home")
	ErrKowRunRunning    = errors.New("kow run of the Kowalski home is running: stop it first")
)
