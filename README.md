# Kowalski

Kowalski (`kow`) sits between you and the AI coding sessions (Claude Code, Codex, Antigravity, Cursor) that [botmux](https://github.com/deepcoldy/botmux) runs in your chat app. With a dozen sessions running at once, you become the bottleneck: every session waits for you, and every switch costs you the context. Kowalski reads what each session sends, keeps the messages that need you in one decision queue, tells you about the urgent ones, and writes a Markdown notes file per line of work (a *direction*) into a local Obsidian vault.

Everything stays on your machine: a SQLite database, a folder of Markdown files under git, and a dashboard on `127.0.0.1`. Bots that run on another machine, such as a dev box, join through `kow node`, which reports their sessions to this machine: see [Sessions on other machines](#sessions-on-other-machines).

```mermaid
flowchart LR
    subgraph botmux["botmux (open source)"]
        S1[Claude Code session]
        S2[Codex session]
        S3[Antigravity session]
        S4[Cursor session]
    end
    S1 & S2 & S3 & S4 -- transcripts, hooks --> R["kow run"]
    R -- grade, summarize --> LLM["LLM: agy, claude, codex, cursor-agent or an OpenAI-compatible API"]
    R --> DB[("kowalski.db")]
    R --> V["Obsidian vault<br/>directions/*.md under git"]
    R --> D["Dashboard on 127.0.0.1"]
    R -- urgent --> N["macOS notification"]
    You((You)) --> D & V
```

- **Decision queue.** Each message a session sends is graded by what it needs from you: decide, review, operate, track or info. The first four become decision items, which are marked handled when you reply in their session. Work agents do for each other stays out unless it raises its hand: a session another bot dispatched is graded info until you write in it, and a headless session you did not start from the dashboard is not read at all.
- **Urgent decisions.** When a session raises its hand, you get a desktop notification, and, if you turn it on, a private message through botmux. The dashboard can also show them as browser notifications.
- **Direction notes.** Every hour, Kowalski puts new sessions into the direction they clearly belong to and merges what happened into each direction's notes. Edit the file whenever you like: your edits win. Ask for changes with a `> [!kowalski]` callout, or select words on the dashboard and comment on them.
- **Dashboard.** The queue, the notes rendered with Mermaid and callouts, the sessions and the health of `kow run`, refreshed live. Reply to a headless session's decision right from its card, and start a headless session in a direction from its notes page.
- **Usage and cost.** Each round records the tokens botmux counts for the sessions on this machine and on the machines `kow node` reports, and Kowalski records each of its own LLM calls. `kow usage` and the dashboard's *用量与成本* page add them up by day, role, purpose, bot, model and direction, price them, and measure the month against a budget. See [Usage and cost](#usage-and-cost).
- **Effort and impact.** `kow worklog` and the dashboard's *工时与效能* page reckon what you and the agents spent on each session, by day and by direction, from the messages Kowalski stored, and count what Kowalski did in your place: answers and push backs, messages kept off the queue, quiet decisions, notes kept and sessions reused. Directions and tasks can carry an external ref, such as an issue id, and two optional commands plug in precise measures and a sync to an outside tracker. See [Effort and impact](#effort-and-impact).
- **Tasks handed to bots.** `kow task` gives a task to one of your bots in its own thread of a work chat, where you, Kowalski and the bot all see it. Only Kowalski mentions you there: the bot reports in the thread, Kowalski answers what the notes answer, sends back unfinished work and asks you only what needs you, and you can step into the thread at any time. A Kowalski bot can do the handing over for you in chat: [docs/kowalski-bot-role.md](docs/kowalski-bot-role.md).

## Requirements

- macOS for the launchd service and desktop notifications. On other systems, start `kow run` yourself; urgent decisions go to `run.log`.
- [botmux](https://github.com/deepcoldy/botmux), which runs the sessions. Kowalski reads its CLI output and files and adds hooks to it; it never talks to the chat app itself, and posts the messages of `kow task` through botmux.
- `git`, for the history of the notes.
- One LLM: the `agy`, `claude`, `codex` or `cursor-agent` CLI, or any OpenAI-compatible chat completions API.
- Go 1.27 or newer to build. Node.js 18 or newer only to change the dashboard.

## Quick start

```bash
git clone https://github.com/DianaMorpho/kowalski && cd kowalski
scripts/install.sh    # builds kow into ~/.local/bin
kow setup plan        # checks everything, changes nothing
kow setup install     # does what plan shows as pending
kow dashboard current --open
```

`kow setup install` writes `~/.kowalski/config.json`, creates `kowalski.db` and the notes vault, adds Kowalski's hooks to botmux and to each installed CLI next to your own hooks, and loads a launchd agent that keeps `kow run` running. Run it again at any time: it only does what is left. `kow setup inspect` checks the health, and `kow setup reset --yes` takes it all off (`--purge` also deletes the data).

Step by step, in Chinese: [docs/quickstart.md](docs/quickstart.md). Moving from an older Kowalski home: [docs/migration.md](docs/migration.md).

## Dashboard

`kow run` serves the dashboard on `127.0.0.1`. `kow dashboard current --open` prints and opens a login link that carries the token in `$KOWALSKI_HOME/.dashboard-token`; the page trades it for an HttpOnly cookie. `kow dashboard rotate` logs out every browser. The port is kept in `.dashboard-port`; fix it with `--dashboard-port` or `dashboard_port`.

- **Replying from the queue.** A headless session takes your reply from its card as its next turn (`botmux session send`), and the item leaves the queue once botmux took it. A chat session, in a group, a topic or a private chat, wakes only on a message you write in its chat: `botmux post` writes as the bot, and a bot does not receive its own messages. Its card opens the chat instead. *仅移出队列（不回会话）* and *忽略* change the queue alone and send nothing to the session.
- **Starting a session.** *+ 拉起新会话* on a direction's notes page starts a headless session (`botmux session start --headless`) with a bot and working directory you pick. Its first turn names the direction, its description and its notes file, then your task, and the session is assigned to the direction. Kowalski records it as yours and reads its tasks and final answers like any other session's messages; the sessions page marks the headless sessions other agents started as *Agent 子会话*.
- **Commenting on the notes.** Select words on a direction's notes page and click *💬 批注*. The comment keeps the words with about 40 characters on each side, so each open comment stays highlighted on its own words even where they occur more than once, and the notes prompt tells the model which place it means. Click a highlight to find its comment, or a comment to scroll to its words. Edit, delete or resolve an open comment in place; *添加并立即同步* has Kowalski apply a new comment at once. *+ 整篇批注* comments on the whole notes, and a comment whose words the notes no longer have is marked *原文已变更*.
- **Browser notifications.** The bell in the top bar asks the browser for permission and then shows a system notification for each new urgent decision while the dashboard is open.

## Handing tasks to bots

`kow task` needs the bot Kowalski posts as, the chat where each task gets its thread, and the bots it can hand tasks to. Put both bots in the chat, then:

```json
{
  "kowalski_bot_app_id": "cli_...",
  "work_chat_id": "oc_...",
  "bot_profiles": [
    {"bot_app_id": "cli_...", "name": "Claude", "harness": "claude-code", "provider": "anthropic",
     "strengths": ["coding", "testing"], "description": "writes code and tests", "default_working_dir": "/path/to/repo"}
  ]
}
```

`bot_profiles` can also live alone in `$KOWALSKI_HOME/bot_profiles.json`, as that list or as an object with the key. A profile's `open_id` is the bot's id in the Kowalski bot's app, which a mention needs; leave it out and kow takes the one botmux recorded when the Kowalski bot saw the bot in a chat.

```bash
kow task route "add tests for sync" --direction proj         # an earlier task whose session takes it on, or which bot fits, and why
kow task start --direction proj --title "Tests" --goal "..."  # opens the thread; --bot picks the bot yourself
kow task send 3 --text "use plan B" --kind user_reply         # also context, answer or pushback; --reopen takes a closed task back first
kow task reopen 3                                             # resumes a closed task's session and takes the task back to work
kow task close 3 --reason "delivered"                         # closes the bot's session and the task
kow task inspect-session 3                                    # whether a session's work should go on in a new task: unmanaged, long, cold or stuck
kow task handoff --from-session 3 --goal "..."                # a new task that takes the work over with a distilled brief; --dry-run, --close-source
kow task ls --status all
```

`kow run` is no botmux session, so it does not use `botmux dispatch`: `kow task` lets the Kowalski bot talk to the worker in the chat with `botmux grant chat`, which botmux keeps, then posts with `botmux post`, mentioning the worker. A bot profile with `"skip_grant": true` skips the grant, for a bot whose botmux runs on another host. The first message names the task, the direction and the path of its notes, and says that only Kowalski mentions you. Each sync binds the worker's session in the thread to its task and puts it in the task's direction, and the session gets that rule from Kowalski's session hook as well; `kow check-send` blocks the worker's mentions of you while you are away from the thread. The Kowalski bot's own session gets the deputy's instructions from the hook instead, wherever it starts, and may mention you. The sessions page lists the open tasks with their threads and closes one after you confirm in its row, and a direction's notes page shows its open tasks.

Each round, `kow run` takes up the worker's newest final reply in your place: it answers from the notes, sends unfinished work back, or puts the reply on the decision queue, and messages you in private as the Kowalski bot only when it can not wait, such as a permission only you can give; after `triage_max_auto_rounds` answers in a row it asks you whatever the LLM decided. Reply from the card on the dashboard and Kowalski posts your words in the thread; a delivered task's session closes after `recycle_delay` without a new message. How the deputy bot works and how to set it up: [docs/kowalski-bot-role.md](docs/kowalski-bot-role.md).

## Sessions on other machines

Run `kow node` on another machine whose botmux runs bots, such as a Linux dev box, and its sessions count like the ones on this machine, the hub: their messages reach the decision queue, the tasks of `kow task` bind them, their tokens count in `kow usage`, triage takes up their replies, the notes cover them, and the hub closes and resumes them. The node only ever connects out to the hub, so the hub needs no access to the node.

On the hub, serve the node API next to the dashboard and print its token:

```bash
# config.json: "node_listen": "0.0.0.0:18921", or KOWALSKI_NODE_LISTEN, or kow run --node-listen
kow node token            # makes $KOWALSKI_HOME/node.token on first use; --rotate refuses the old token from the next report on
kow node ls               # the nodes, their last report, whether they are online and their sessions
```

On the node, put the token in a file only you can read and start the node:

```bash
make build-linux          # on the hub: kow-linux-amd64, no C toolchain needed; copy it to the node as kow
kow node once --hub http://<hub>:18921 --node devbox --token-file ~/.kowalski-node/hub.token   # one round, to check
kow node run  --hub http://<hub>:18921 --node devbox --token-file ~/.kowalski-node/hub.token   # every 10s until stopped
```

- **Separate from the dashboard.** The node API takes only the node token as a `Bearer` header, compared in constant time; the dashboard still answers only `127.0.0.1` and never takes the node token. Leave `node_listen` empty, the default, and kow serves no node API.
- **Each round** the node lists its sessions with `botmux observe`, reads the tokens of the open ones with `botmux observe --session` on the same terms as the hub, at most 30 four at a time, and reads the new messages: the transcript of a Claude Code session, and for the other CLIs botmux's record of the sends with the whole text of their content files and the inbox of a Kowalski home on the node, when its hooks write one. Without those hooks, botmux's preview of the last message that came into a session counts as your message, or a bot's when botmux says a bot sent it, so the queue closes an item when you reply on the node too. Sends without the hooks carry no `USER_ACTION`, so the LLM grades them.
- **Nothing is lost.** The node keeps its cursors in `cursors.json` in its state folder, `~/.kowalski-node` by default, and moves them only once the hub took a report; it opens no database. A report the hub refused is read and sent again the next round, and the hub stores nothing twice.
- **Closing and resuming.** When the hub closes or resumes a node's session, it queues the command, the node runs `botmux delete` or `botmux resume` on its next report and gives the result, and the hub waits up to 15 seconds for it. A node that does not report in time leaves the command queued for when it does, and the hub says so instead of taking the session as closed.
- The hub lists the sessions of a node that reported within a day; the dashboard's health page shows each node, online when it reported in the last two minutes, and the sessions page marks the sessions of a node with its name.

## Obsidian

Open the notes vault (`$KOWALSKI_HOME/notes` by default) in Obsidian, or point `--notes-dir` at a vault you already have. Live Preview, Mermaid, the `> [!kowalski]` callout and the dashboard's *Open in Obsidian* button: [docs/obsidian-setup.md](docs/obsidian-setup.md).

## LLM providers

```bash
kow setup install --llm-cli claude                          # the claude CLI, its default model
kow setup install --llm-cli codex --llm-model <model>       # codex exec
kow setup install --llm-cli cursor                          # cursor-agent --print in ask mode
kow setup install --llm-cli cursor --llm-bin ~/bin/cursor-agent-wrapper
kow setup install --llm-cli openai --llm-model llama3.1 \
  --llm-base-url http://localhost:11434/v1 --llm-api-key-env OLLAMA_API_KEY
```

With `openai`, the key is read from the environment variable `llm_api_key_env` names and never stored. The launchd service does not see your shell, so also run `launchctl setenv <VARIABLE> <key>`.

`llm_bin` points any CLI at an executable of your own, such as a wrapper script that sets the CA certificates or the credential store the CLI needs under launchd; kow runs it with the CLI's own arguments. Without it, kow finds the CLI's command on `PATH` or in `~/.local/bin`. `cursor-agent` has no flag for a JSON schema, so kow puts the schema at the end of the prompt and takes the answer out of a code fence the model still wraps it in.

## Config

Each value comes from the first of: the command line flag, the environment variable, `$KOWALSKI_HOME/config.json`, the default. `KOWALSKI_HOME` defaults to `~/.kowalski`; each home has its own hooks and its own launchd label, so a second home does not touch the first.

| config.json | Environment | Default |
|---|---|---|
| `llm_cli` | `KOWALSKI_LLM_CLI` | `agy`; also `claude`, `codex`, `cursor`, `openai` |
| `llm_bin` | `KOWALSKI_LLM_BIN` | the CLI's own command on `PATH` or in `~/.local/bin`: `agy`, `claude`, `codex` or `cursor-agent` |
| `llm_model` | `KOWALSKI_LLM_MODEL` | the CLI's own; `openai` needs one |
| `llm_base_url` | `KOWALSKI_LLM_BASE_URL` | `https://api.openai.com/v1` |
| `llm_api_key_env` | `KOWALSKI_LLM_API_KEY_ENV` | `OPENAI_API_KEY` |
| `notes_interval` | `KOWALSKI_NOTES_INTERVAL` | `1h` |
| `notes_dir` | `KOWALSKI_NOTES_DIR` | `$KOWALSKI_HOME/notes` |
| `obsidian_vault` | `KOWALSKI_OBSIDIAN_VAULT` | the folder name of `notes_dir` |
| `dashboard_port` | `KOWALSKI_DASHBOARD_PORT` | `0`, any free port |
| `urgent_botmux_notify` | `KOWALSKI_URGENT_BOTMUX_NOTIFY` | off; `false` in a higher layer turns off what a lower one turned on |
| `urgent_bot_app_id` | `KOWALSKI_URGENT_BOT_APP_ID` | needed only with `urgent_botmux_notify` |
| `user_open_id` | `KOWALSKI_USER_OPEN_ID` | your id in the chat app; needed only with `urgent_botmux_notify` |
| `kowalski_bot_app_id` | `KOWALSKI_KOWALSKI_BOT_APP_ID` | needed only with `kow task` |
| `work_chat_id` | `KOWALSKI_WORK_CHAT_ID` | needed only with `kow task` |
| `recycle_delay` | `KOWALSKI_RECYCLE_DELAY` | `30m`, how long a delivered task's session lives on |
| `kowalski_user_open_id` | `KOWALSKI_KOWALSKI_USER_OPEN_ID` | your id in the Kowalski bot's app; else the one botmux recorded, else `user_open_id` |
| `triage_max_auto_rounds` | `KOWALSKI_TRIAGE_MAX_AUTO_ROUNDS` | `2`, answers and push backs in a row before Kowalski asks you |
| `triage_human_quiet_window` | `KOWALSKI_TRIAGE_HUMAN_QUIET_WINDOW` | `5m`, how long after you wrote in a thread Kowalski leaves it to you |
| `message_link_cmd` | `KOWALSKI_MESSAGE_LINK_CMD` | none, and an item opens its session; see [Message links](#message-links) |
| `bot_profiles` | — | none; else `$KOWALSKI_HOME/bot_profiles.json` |
| `monthly_budget_usd` | — | none; what LLMs may cost a calendar month, which *用量与成本* measures the month against |
| `node_listen` | `KOWALSKI_NODE_LISTEN` | none, and kow run serves no node API; a `host:port` such as `0.0.0.0:18921` takes the reports of `kow node` |
| `worklog_source_cmd` | `KOWALSKI_WORKLOG_SOURCE_CMD` | none, and the worklog estimates every session; see [Effort and impact](#effort-and-impact) |
| `worklog_sync_cmd` | `KOWALSKI_WORKLOG_SYNC_CMD` | none, and `kow worklog sync` has nothing to run; see [Effort and impact](#effort-and-impact) |

### Message links

Kowalski knows no chat app, so an item on the queue opens its session's chat. To open the message itself, as in a long thread, set `message_link_cmd` to a command that finds message links in your chat app. Each round, after the items are updated, kow runs it once for the pending items without a link whose message has an id of the chat app:

- kow runs the command without a shell: the first word is the program, found on `PATH` unless it is a path, and the other words are its arguments, so quotes and `$` mean nothing.
- kow writes `{"message_ids": ["<id>", ...]}` to its stdin. The command prints `{"links": {"<id>": "<link>"}}`, or the plain `{"<id>": "<link>"}`, and leaves out a message it found no link for.
- kow keeps only `http` and `https` links, drops a query parameter that repeats an earlier one under a name differing only in case, `_` or `-`, and keeps the link on the item: the card's button and the urgent notices open the message, and kow asks about the item no more.
- The command has 15 seconds. When it fails, times out or prints something else, the round records the error under `link-decision-messages` and goes on; the items keep their session's link and are asked about next round.

## Usage and cost

`kow usage [--window today|7d|month|30d|all] [--json]` and the dashboard's *用量与成本* page report the tokens and their estimated cost in USD, split three ways: Kowalski's own LLM calls (by purpose: `triage`, `notes`, `summary`, `grade`, `classify`, `route`), the sessions of the Kowalski bot, and the sessions of the bots that do the work.

- **Sessions.** Each sync reads the tokens botmux counts for each session since it began and records the growth since the last sync. `botmux observe` lists the tokens only of the closed sessions, so kow asks for an open session's tokens on their own with `botmux observe --session <id> --include-raw` when it never read them, when a message came in since the last read, while the session is at work, and once more after it stopped, since botmux records no activity while a session works. Each sync reads at most 30 open sessions, four at a time, the ones at work first, then the latest active; the others wait for the next syncs. A session botmux has not counted yet, as on the first read of an `agy` session, records nothing and is asked again the next sync. A session kow sees the first time records what it used before as a *baseline*: only the all window counts it, and no day does, so a session that ran for a month does not make today look expensive. A session that started after kow began counting counts in full. A count that drops, as after `/clear`, starts over: the new count is all new usage, never a negative one.
- **Kowalski's own calls.** Each call records the usage the CLI or the API reported: `claude`'s `usage`, `agy`'s `usage` (whose `input_tokens` include the cache reads), `codex exec --json`'s `turn.completed`, `cursor-agent`'s `usage` (whose `inputTokens` include the cache reads and writes), an OpenAI-compatible API's `usage`. A call that reported none, failed calls included, is estimated from its text and marked *估算*. `agy` and `cursor-agent` do not say which model they ran, so their calls count under `agy (model not given)` (*agy（未指定模型）* on the page) or `cursor (model not given)` and have no price; set `llm_model` in `config.json`, for example `"gemini-4-neon-high"`, and the calls after it count under that model and its price.
- **Prices.** A model costs the price whose `prefix` is the longest start of its name, ignoring case. kow knows Anthropic's list prices of the Claude models, with cache writes at the one-hour price Claude Code pays; give other models, or your own rates, a price in `$KOWALSKI_HOME/model_pricing.json`, in USD per million tokens. Your price wins over kow's for the same prefix, and a model without a price costs nothing and is listed as unpriced:

```json
{"models": [{"prefix": "gemini-4", "input_per_m": 1.25, "output_per_m": 10, "cache_read_per_m": 0.125, "cache_create_per_m": 0}]}
```

The report covers the sessions botmux runs on this machine and on the machines whose `kow node` reports to it, from the first report of each, and Kowalski itself; bots on machines without `kow node` are not counted.

## Effort and impact

`kow worklog [--window today|7d|month|30d|all] [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--json]` and the dashboard's *工时与效能* page add up, over local days, what you and the agents spent on the sessions Kowalski observes, on this machine and on the `kow node` machines, by day and by direction, with each session's tokens and cost.

- **Your time.** Kowalski counts your prompts: your own messages, and in a task's thread the replies it passes on for you. The first prompt of a session costs five minutes, a later prompt after an answer the time since that answer, at most ten minutes, and one sent before an answer the time since your prompt before, at most two minutes. Prompts from botmux, schedules, other agents and Kowalski's own answers and push backs cost you nothing, and a session another agent started has no prompts of yours.
- **Agent time.** A session runs from each message it gets to its last answer before the next message, each step at most thirty minutes, so a machine asleep counts no long run. Time counts on the local day it falls on.
- **Impact.** Leverage is agent time over your time, with the directions and sessions at work. The noise filter is the share of graded messages kept off the queue as info. The deputy counts the task turns Kowalski answered, sent back or marked delivered without you; for the days before it recorded its triage, it counts the answers and push backs it posted in the threads. Decisions count the items, the handled and summarized ones, the ones that never reached you in private, and how soon you answered, overall and after 30 minutes away. Memory counts the notes writes, the comments taken in, the routes that reused an earlier task's session and the prompt cache's hit rate.
- **External refs.** `kow dir set-ref <name> <ref>` and `kow task set-ref <task> <ref>` tie a direction or a task to an item outside Kowalski, such as `PROJ-123` or an `http` or `https` link, and `kow task start --external-ref` sets one at the start; `""` clears it. The worklog shows the refs, and the page edits them inline.

Two optional commands run without a shell, like `message_link_cmd`:

- `worklog_source_cmd` measures the effort more precisely, for instance from your CLI's hooks. kow writes `{"from":"YYYY-MM-DD","to":"YYYY-MM-DD"}` to its stdin and reads `{"entries":[{"date","sessionId","userDurationMs","agentDurationMs","interactions","workName"}]}`. An entry takes the place of the estimate for its day and session, except that a session another agent started keeps no time of yours; entries of sessions Kowalski does not observe are left out. The command has 15 seconds; when it fails, the worklog keeps the estimates and says why.
- `worklog_sync_cmd` records the worklog outside Kowalski, such as on the issues the refs name. `kow worklog sync` and the page's *同步到外部看板* write `{"mode":"preview"|"apply","worklog":<the worklog as --json prints it>}` to its stdin and read `{"ok","mode","summary","items":[{"direction","externalRef","action","detail","status","error"}]}`. Without `--apply` the mode is preview, and the command should only say what it would change. The command has 30 seconds.

## Develop

```bash
make build        # rebuild the dashboard in web/ (needs Node.js), then kow
make kow          # build kow only; the built dashboard is committed, so no Node.js
make build-linux  # kow-linux-amd64 for a Linux x86_64 node
make test         # go test -race ./...
make web-test     # the dashboard's unit and DOM tests (Vitest with happy-dom; needs Node.js)
make vet
make lint-leaks   # fail on ids, emails, home paths and private patterns in tracked files
```

`npm run dev` in `web/` serves the dashboard with hot reload and sends `/api` to the `kow run` at `KOW_DASHBOARD_URL`.

## Docs

- [AGENTS.md](AGENTS.md) — project memory, engineering rules, and technical pitfalls for AI agents
- [docs/whitepaper.md](docs/whitepaper.md) — living product and domain whitepaper
- [docs/architecture.md](docs/architecture.md) — code layout, round mechanics, and storage
- [docs/roadmap.md](docs/roadmap.md) — shipped baseline, known issues, and Stage 5 backlog
- [docs/quickstart.md](docs/quickstart.md) — installation and setup guide
- [docs/kowalski-bot-role.md](docs/kowalski-bot-role.md) — deputy bot role contract
- [docs/obsidian-setup.md](docs/obsidian-setup.md) — Obsidian vault configuration
- [docs/migration.md](docs/migration.md) — migrating an older home or publishing cleanly

## License

[MIT](LICENSE)
