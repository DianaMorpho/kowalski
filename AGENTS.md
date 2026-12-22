# Kowalski — Agent Memory & Engineering Guide

> This file is the canonical project memory for AI coding and design agents working on Kowalski (Claude Code, Codex, Antigravity, Cursor, etc.). Keep it strictly generic and open-source safe — never record private org names, internal hostnames, emails, or chat IDs here.

## 1. Product Positioning & Non-Negotiable Invariants

Kowalski is a **local-first personal Chief of Staff (副手)** sitting between one human user and many concurrent AI CLI sessions managed by `botmux`.

- **Human-in-the-loop only**: Kowalski gathers, filters, summarizes, routes, relays, and tracks work; the human user owns all business decisions, approvals, and final direction. Never turn Kowalski into an autonomous decision-maker that approves work on the user's behalf.
- **Single source of truth per carrier**:
  - **Raw sessions**: verbatim history and debugging detail.
  - **Decision queue (Dashboard)**: active human actions only (`decide`, `review`, `operate`, `track`). Never clutter it with `info`.
  - **Direction notes (Obsidian Markdown vault)**: living overview, active rules, decision-level context, long-pending (>14d) stalls, and source links (`2000–3500` chars target). Never duplicate a todo list or dump raw logs there.
  - **Static docs (`docs/`)**: architecture, living product whitepaper, roadmap, and setup guides.
- **Single `@user` contract (managed threads)**: In deputy-managed workflows, only Kowalski mentions the user directly; worker sessions report to Kowalski, who triages (auto-answer / push back / escalate) before surfacing to the user.
- **One pending item at a time**: A managed session should not stack multiple unrelated non-`info` asks while the previous ask awaits a human reply (unless raising an urgent `--attention` blocker).
- **Read-only research is `review`, not `info`**: When a user delegates an investigation, fact-check, or research task, delivering the conclusion goes to `review` (`--response-kind final`), even if the session was 100% read-only. Only routine scheduled broadcasts, pure receipts, acknowledgments, and bot-to-bot coordination stay `info`.
- **Non-task legacy sessions**: Old sessions not started via `kow task start` cannot be relayed via `kow task send`; the deputy should surface the thread link and status summary so the user talks to that worker directly.
- **Direction notes ownership**: Only Kowalski writes `directions/<name>.md`; worker sessions read only. User manual edits in Obsidian always win over AI rewrites, and `> [!kowalski]` callout comments act as explicit edit instructions.

## 2. Architecture & Code Rules

See [docs/architecture.md](docs/architecture.md) for full package layout and [docs/whitepaper.md](docs/whitepaper.md) for product/domain design.

- **Zero internal / chat-app coupling in core**: Keep `kow` a single Go binary with an embedded Vite/React dashboard (`internal/dashboard/ui/dist`) and zero hardcoded chat-app, issue-tracker, or company-specific logic. All external integrations live behind explicit, shell-free subprocess hooks:
  - `message_link_cmd` — resolve chat message IDs to deep links
  - `worklog_source_cmd` — override effort estimates from external trackers
  - `worklog_sync_cmd` — preview/apply worklog sync to external boards
  - `backend_switch_cmd` — report/switch LLM backend profiles from the dashboard
  - `llm_bin` — point an LLM CLI backend at a custom executable/wrapper
- **Strict Go DDD layering**:
  - `cmd/kow/` and `internal/dashboard/` (HTTP/SSE handlers) call **`internal/facade/` only** — never bypass directly to `internal/dal/` or `internal/component/`.
  - `internal/service/` owns business logic and interfaces; `internal/service/service_impl/` holds implementations.
  - `internal/dal/` owns SQLite/GORM persistence; `internal/component/` wraps external tools (`botmux`, `llm`, `localnotes`, `hookfile`, `launchd`, `notify`, `hubclient`).
- **Session rules live in repo, not global CLI config**: Rules injected into Kowalski-managed sessions live in `internal/service/service_impl/*_rule.md` (`send_needs_rule.md`, `direction_notes_rule.md`, `managed_thread_rule.md`) and are delivered dynamically by `kow session-rules` via CLI hooks. Never write Kowalski-specific rules into a user's global `~/.claude/CLAUDE.md` — unmanaged personal CLI sessions must remain unaffected.
- **Backward-compatible SQLite migrations**: Upgrading `kow` against an existing `kowalski.db` must preserve all directions, sessions, messages, decision items, summaries, usage baselines, and worklog data with zero loss.
- **Test-first & verification**:
  - Write unit/integration tests before or alongside implementation.
  - Before committing/pushing, run:
    - `make test` (`go test -race -count=1 ./...`)
    - `make vet`
    - `make web-test` (whenever `web/` changes) and `make build` (to refresh embedded `internal/dashboard/ui/dist`)
    - `make lint-leaks` (mandatory leak check against emails, home paths, IDs, and private patterns)

## 3. Hard-Won Technical Pitfalls (Do Not Re-Introduce)

- **No empty string `""` in LLM JSON schema enums**: Gemini rejects `""` as an enum value with HTTP 400. Use explicit sentinel values like `"none"` (e.g. `user_action: "none"`). Service tests should assert no empty enum values appear in schemas.
- **Triage race condition guard**: Automated LLM triage can take 30–40s. Before posting any auto-answer or push-back to a managed thread, re-sync that single session (`SyncSession`) and check `inbox/` (user replies land in `inbox/` before appearing in transcript). Abort the stale decision if the user spoke, task status changed, worker emitted new messages after the triage snapshot, or sync failed.
- **Urgent DM gating & dedup**: Normal triage escalations enter the Dashboard queue silently (no private DM spam). Only items with `item.Urgent == true` (including already-urgent items in queue) send a private DM, deduplicated via `RecordUrgentSent`. In E2E urgent tests, timestamps must fall within `urgentMessageMaxAge` (30m) and use a fake `osascript` stub to avoid popping real macOS notifications.
- **macOS 104-byte Unix socket limit**: `kow.sock` lives in `$KOWALSKI_HOME/kow.sock`. On macOS, Unix domain socket paths fail past 104 bytes — always use short temp paths (e.g. `/tmp/kow-test-*`) in smoke/integration tests.
- **Strip `BOTMUX_*` env vars on child `botmux` calls**: When `kow` invokes `botmux observe` / `post` / `send`, clear inherited `BOTMUX_*` environment variables so child invocations are not misattributed to a caller's session.
- **Token usage baselines & `/clear` resets**: When a pre-existing session is observed for the first time, record its existing tokens as a baseline (counted only in `all`, never inflating `today`/`7d`/`month` deltas). When `/clear` causes token counters to drop, treat as reset — never emit negative deltas. Unpriced models must display as unpriced rather than inventing fallback prices.
- **Remote `kow node` constraints**: `kow node run` must remain pure Go with zero SQLite dependency (`make build-linux` produces a static Linux x86_64 binary). Advance `~/.kowalski-node/cursors.json` only after the Hub acknowledges sync with HTTP 200. When remote nodes lack hooks, infer user replies from `botmux` raw preview fields (`previewUserFullText` / `previewUserAt` / `lastInputFromBot`).
- **Deputy reply hygiene**: In managed sessions using `botmux send --response-kind final`, output `BOTMUX_NOTHING_TO_SEND` as the final assistant turn text so the bridge does not duplicate cards; block non-`info` task asks missing `--response-kind final`.
- **Multi-instance Dashboard cookie collision (known issue)**: `internal/dashboard/auth.go` currently uses a fixed cookie name `kowalski_dashboard`, which collides in browsers across multiple ports on `127.0.0.1` (e.g. SSH-forwarded Hub + local instance). Workaround: open one on `127.0.0.1` and the other on `localhost`; planned fix: include port or instance ID in cookie name (see [docs/roadmap.md](docs/roadmap.md)).

## 4. Docs Maintenance

When changing domain rules, user flows, CLI flags, config keys, or milestones:
- Update [docs/whitepaper.md](docs/whitepaper.md) (living product & domain spec)
- Update [docs/architecture.md](docs/architecture.md) (code layout, round steps, config)
- Update [docs/roadmap.md](docs/roadmap.md) (shipped status & Stage 5 backlog)
- Update [README.md](README.md) / [docs/quickstart.md](docs/quickstart.md) if user-facing flags or setup changed.
