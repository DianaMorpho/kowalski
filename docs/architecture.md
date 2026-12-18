# Architecture

## What Kowalski works with

| Concept | What it is |
|---|---|
| Session | One AI coding session botmux runs, in one chat topic, or headless: without a chat, driven by `botmux session`. A headless session you did not start from the dashboard is an agent sub-session: another agent started it for its own work. |
| Message | What you, another bot, the session or botmux itself said in a session. Each keeps the chat app's own id as `ExternalMessageID`. |
| Needs | What a session's message needs from you: `decide`, `review`, `operate`, `track` or `info`. Sessions declare it with `USER_ACTION=` on `botmux send`; the LLM grades what has no declaration. |
| Decision item | A message that needs you, waiting in the queue until you reply in its session (handled), the Kowalski bot passes your reply to its task with `kow task send --kind user_reply` (every pending item of the session handled), you close it, or the session closes. Urgent when the session raised its hand. The dashboard can reply to the item of a headless session, and to the item of a task's session through Kowalski in the task's thread; any other chat session takes replies only in its chat. |
| Direction | A line of work that groups sessions. |
| Direction notes | One Markdown file per direction in the notes vault: what happened, what is open, the rules you set for the notes. |
| Task | A task Kowalski handed to a bot in its own thread of the work chat (`managed_threads`): active, waiting for you, delivered, or closed. Only Kowalski mentions you in the thread; the bot's session there is bound to the task and put in the task's direction. Kowalski takes up the bot's replies in your place, counting the rounds it answered alone until you write. |
| Node | Another machine whose botmux runs bots, such as a dev box, where `kow node` reports the sessions to this machine, the hub, and runs the hub's commands for them. A session of a node carries the node's name as `NodeID`; every service of the hub sees it with the sessions of this machine. |
| Note comment | A request to change the notes: a `> [!kowalski]` callout in the file, `kow dir comment add`, or a comment in the dashboard, on selected words or the whole notes. A comment on words keeps up to 80 characters before and after them, which tell repeated words apart. An open comment can be edited or deleted; a resolved one stays as it is. |

## Rounds

`kow run` loops over two kinds of round and serves the dashboard meanwhile.

```mermaid
flowchart LR
    subgraph decisions["decisions round: every 5 minutes, or 2 s after kow wake"]
        sync --> grade --> items[update-decision-items] --> link[link-decision-messages] --> urgent[send-urgent-decisions] --> triage[triage-tasks] --> recycle[recycle-tasks] --> summarize[summarize-decisions]
    end
    subgraph notes["notes round: every notes_interval"]
        classify[auto-classify] --> update[update-notes]
    end
```

- **sync** first binds each open task without a session to the worker bot's session whose thread root is the task's, and puts that session in the task's direction, then records the growth of the tokens botmux counts for each session (`session_token_snapshots` keeps the last count with the read it was taken at, `session_token_deltas` the growth; the first count of a session that ran before kow counted is a baseline no day includes). `botmux observe` counts only the closed sessions, so sync asks `botmux observe --session` for the open ones it never read, that got a message since, or that are or were at work, at most 30 a round. Then it reads new messages from botmux: the transcripts of the sessions, botmux's own record of sends, and the inbox the hooks wrote. A headless session's task counts as your message and the text that ends its turn as its message; for a CLI without a transcript Kowalski reads, the answer comes from `botmux session result`. Agent sub-sessions are not read. When botmux types a bot's message into the CLI in two prompts, the first ending with a `\` line continuation, the second counts as the bot's too. The sessions of the nodes are read on their machines and arrive through the node API; see [Nodes](#nodes).
- **grade** gives each new message its needs with the rules file, then with the LLM for what the rules left. The default rules grade info a message that mentions only bots, and one a session sends while every message it received came from a bot, unless it raises its hand; then they take the `USER_ACTION` the session declared.
- **update-decision-items** opens an item for each message that needs you and marks items handled or closed; the items of agent sub-sessions are closed.
- **link-decision-messages** runs only with `message_link_cmd`: it asks the command once for the links of the pending items' messages that have none, and keeps the `http` and `https` ones, so the queue and the notices open the message instead of its session. A failed command fails this step alone.
- **send-urgent-decisions** notifies you once per urgent item, before the tasks' LLM calls.
- **triage-tasks** takes up the newest final reply of each open task's bot, at most `--triage-limit` a round: ignore it, answer it from the notes, send it back, put it on the queue with a summary, messaging you in private as the Kowalski bot only when the LLM marks it urgent, or mark the task delivered. A reply that still lists a part waiting on you or on others goes on the queue to track or operate even when its bot declared `info`, and a task is delivered only when nothing of it waits. The conclusion of a task that asks its bot to find something out goes on the queue to review before the task is delivered, even when the work was read-only and its bot declared `info`; only a routine report, a receipt of an action with no new finding, or a reply after you closed the task is ignored or delivers the task without you. After `triage_max_auto_rounds` answers and push backs in a row, code turns the next one into asking you. A reply you answered in the thread or from the dashboard is yours, and so is the thread for `triage_human_quiet_window` after you wrote there. Once the LLM decided, and before it posts or messages you, Kowalski syncs that task's session again and reads its inbox: when you wrote in the thread meanwhile, the decision is dropped and the rounds it answered alone end; when the task changed or its bot wrote again, the reply is left to the next round.
- Each verdict triage carries out is recorded in `triage_events`, and each route `kow task route` picks in `route_events`, for the worklog; a record that fails is logged and fails nothing.
- **recycle-tasks** closes the session of a task delivered `recycle_delay` ago, and takes a delivered task back to work when its thread got a message since. Both task steps run only when sync did. `kow task reopen`, or `kow task send --reopen`, takes a closed task back with `botmux resume`; `kow task route --direction` weighs the direction's open tasks and the ones closed within a day against a new task from what sync stored, the newest message and the token count of each session, so it runs no botmux.
- **summarize-decisions** asks the LLM for a short summary of each new item: background, question, options and a recommendation.
- **auto-classify** puts unassigned sessions into the direction they clearly belong to.
- **update-notes** merges the new messages and the open comments into each direction's notes, keeping your own edits; with no new messages it writes only to answer comments.

The hooks call `kow wake` when a session or you send a message, so the decision queue is current within seconds.

## Nodes

```mermaid
flowchart LR
    subgraph node["node: kow node run"]
        observe["botmux observe, observe --session"] --> read["read new messages: transcript, turn-sends, inbox, preview of the last input"]
        read --> post["POST /api/node/sync"]
        post --> cursors["cursors.json moves once the hub took the report"]
        post --> commands["botmux delete / resume, then POST /api/node/commands/{id}/ack"]
    end
    post -- node token --> api["hub: node API on node_listen"]
    api --> store["remote_nodes, remote_sessions, messages, token usage, claimed tasks"]
    store -- "kow wake" --> round["decisions round"]
```

- A node reaches the hub, never the other way: the hub needs no access to the node. The node API (`internal/nodeserver`) listens on `node_listen` apart from the dashboard and takes only the token in `node.token` as a `Bearer` header; it reads the token on each request, so `kow node token --rotate` refuses the old one at once.
- **sync on the hub** stores the node and the sessions it reported (`remote_nodes`, `remote_sessions`, without their tokens), drops the stored sessions the report no longer lists unless their bot was out of the node's reach, stores each session's new messages as a sync of this machine stores them, binds the sessions of tasks, records the tokens the node read, wakes `kow run` when it stored a message or bound a task, and answers with the node's pending commands. Each step is safe to run again, so a report sent again stores nothing twice.
- **Every service sees the nodes' sessions**: `CompositeSessionLister` lists this machine's sessions, then those of the nodes that reported within a day and this machine does not run. sync, the token reads and the classifiers read nothing of a node's session on this machine.
- **Closing and resuming** a node's session queues a command in `remote_node_commands`; the node runs it on its next report with its own botmux and gives the result, and `CompositeSessionRecycler` waits up to 15 seconds for it. Without the result it fails with the command still queued, so a task is never taken as closed before its session is.
- **The node** opens no database. It reads the tokens and the messages of its sessions as the hub reads its own, keeps how far it read in `cursors.json`, and keeps a command's result it could not give until the hub takes it, without running the command again. Without Kowalski's hooks on the node, botmux's preview of the last input of a session that is not Claude Code's stands in for the inbox: an input after the last one it took is the user's message, or a bot's when botmux says a bot sent it.

## Code layout

The code follows a layered domain design; each layer calls only the ones below it.

```mermaid
flowchart TB
    cmd["cmd/kow: one file per subcommand"] --> facade
    dashboard["internal/dashboard: HTTP API, SSE, embedded web UI"] --> facade
    nodeserver["internal/nodeserver: node API for kow node"] --> facade
    app["internal/app: wiring"] -.builds.-> facade & service & repo & component
    facade["internal/facade: input cleaning, JSON views"] --> service
    service["internal/service + service_impl: use cases"] --> repo & component & model
    repo["internal/repo + repo_impl: storage of model objects"] --> dal
    dal["internal/dal: tables, SQL, files in the home"]
    component["internal/component: botmux, llm, localnotes, hookfile, launchd, notify, ..."]
    model["internal/model: entities, their rules and errors"]
```

- `model` holds the entities with their behavior and invariants; it imports nothing of the project.
- `service_impl` gets its dependencies as struct fields, typed by interfaces in `component_deps.go` and `repo`, so tests swap in fakes.
- `component` adapts the outside world. Only `component/botmux` knows botmux's command output and file formats; `component/messagelink` and `component/worklogcmd` run the commands the user configures, so kow knows no chat app or tracker.
- The worklog reads only what kow stored: `model/worklog.go` reckons the effort from the messages and merges the measures of `worklog_source_cmd`, and `model/mission_impact.go` counts the triage and route events, grades, decision items, notes writes, resolved comments and token usage of the range.
- Tests live in `test/`, one folder per layer, each test listing its cases as `when …, …` lines.

## Outside dependencies

| Dependency | Used for | Component |
|---|---|---|
| botmux CLI and `~/.botmux` | sessions, transcripts, sends, bot identities, hooks, replying to and starting headless sessions; for tasks, `grant chat`, `post`, `delete` and `resume` | `botmux`, `hookfile` |
| Claude Code, Codex, Antigravity, Cursor hook files | session rules, the `USER_ACTION` check, recording sends | `hookfile` |
| `agy`, `claude`, `codex`, `cursor-agent` or an OpenAI-compatible API | grading, summaries, classification, notes, triage, routing; each call's usage goes to `kowalski_llm_calls` under its purpose | `llm` |
| `git` | history of the notes vault | `localnotes` |
| launchd, `osascript` | the `kow run` service, desktop notifications | `launchd`, `notify` |
| the hub's node API over HTTP | `kow node` reporting its sessions and taking the hub's commands | `hubclient`, `nodeauth` |

## The Kowalski home

`$KOWALSKI_HOME` (default `~/.kowalski`) holds everything `kow` writes:

| Path | What |
|---|---|
| `config.json` | the config; see the README |
| `bot_profiles.json` | the bots `kow task` hands tasks to, when `config.json` lists none |
| `kowalski.db` | SQLite in WAL mode: messages, grades, decision items, summaries, directions, cursors, note comments, tasks, token usage of the sessions and of Kowalski's own LLM calls, the triage and route events the worklog counts, the nodes with the sessions they reported and the commands for them |
| `model_pricing.json` | the prices the user gives models, over the Claude list prices kow knows; see the README |
| `inbox/<session>.jsonl` | messages the hooks recorded, for `kow run` to sync |
| `notes/` | the notes vault, unless `notes_dir` puts it elsewhere: `directions/`, `knowledge/`, `archive/`, `INDEX.md`, `.git` |
| `run.log` | output of the launchd service |
| `kow.sock`, `kow.sock.lock` | `kow wake` talks to the running `kow run` here |
| `.dashboard-token`, `.dashboard-port` | the dashboard's login token and last port |
| `node.token` | the token of the node API, which `kow node token` prints; only with `node_listen` |

A node keeps `cursors.json` in its own state folder, `~/.kowalski-node` by default, and reads the inbox of `$KOWALSKI_HOME` on its machine when the hooks of a Kowalski home write one there.

The database upgrades itself on open (`dal.Migrate`), in one transaction, keeping columns and tables only older versions used.

## Dashboard

`web/` is a Vite + React app. `make web` builds it into `internal/dashboard/ui/dist`, which is committed and embedded with `go:embed`, so `go build` needs no Node.js. The server answers only requests to `127.0.0.1` or `localhost` that carry the token cookie, accepts changes only from its own origin, and sends a strict content security policy; the page loads nothing from the network. It pushes changes as server-sent events when a round finishes or something changes.

The notes page finds each open comment's words the way a W3C TextQuoteSelector does (`web/src/components/anchor.ts`): it matches the quote with whitespace left out, prefers the place whose words before and after match, and wraps the words in `<mark>` elements, leaving Mermaid diagrams alone. The marks move the text nodes React rendered, so the page builds the notes anew whenever their Markdown changes and never re-renders them otherwise. `make web-test` runs these tests and the notes page's DOM tests with Vitest and happy-dom.
