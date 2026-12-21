# Kowalski Living Whitepaper (Product & Domain Design)

> This is the **living product whitepaper** for Kowalski (unversioned). It defines Kowalski's positioning as a personal AI Chief of Staff, role contracts, domain model, core workflows, and maturity stages.
> For code layout and round mechanics see [architecture.md](architecture.md). For upcoming priorities see [roadmap.md](roadmap.md).

---

## 1. Problem & Product Positioning

When one person coordinates a dozen concurrent AI CLI sessions across multiple projects, AI execution speed outpaces human bandwidth — **human attention becomes the sole bottleneck**. Flat chat threads break down in four structural ways:

| Pain Point | Symptom | Kowalski's Solution |
|---|---|---|
| **1. Channel congestion** | Decisions, routine progress, and bot-to-bot chatter are mixed across dozens of threads | Require an explicit **human action classification** per message; only real human asks enter the **Decision Queue** |
| **2. Priority inversion** | Time-sensitive blockers (expiring auth links, irreversible confirmations, stuck tasks) get buried under routine updates | Separate **urgency** as an orthogonal dimension; pin urgent blockers and notify immediately |
| **3. Expensive context recovery** | Returning to a thread hours later requires scrolling through dozens of messages to understand the state | Pre-generate structured **Decision Summaries** (background, blocker, question, options, recommendation) for 10-second decisions |
| **4. Multi-session amnesia** | One workstream spans many sessions; new sessions lose rules and history | Continuously merge multi-session progress into per-direction **Direction Notes** (Obsidian Markdown) |

**One-liner**: Kowalski is not another coding agent. It is a **personal Chief of Staff** sitting between the user and a fleet of AI worker sessions — triaging asks, preparing decision briefs, relaying instructions, keeping sessions healthy, and maintaining long-term per-direction memory.

---

## 2. Three Roles & Contracts

```mermaid
flowchart LR
  U(("User\nDirection Owner\nFinal Decisions"))
  K["Kowalski (Chief of Staff)\nTriage · Decision Briefs · Relay\nDirection Memory · Fleet Ops"]
  subgraph AI["Worker AI Sessions"]
    direction TB
    A1["Worker A\n(Coding / Debugging)"]
    A2["Worker B\n(Design / Research)"]
    A3["Worker C\n(Review / Patching)"]
  end
  N["Direction Notes (Obsidian)\nGlobal State · Active Rules · Context"]
  Q["Decision Queue (Dashboard)\nUnified Inbox · Direct Reply"]

  AI -- "Asks / Deliverables\n(Declared action + one ask at a time)" --> K
  K -- "Filtered queue + briefs" --> Q
  K <-- "Incremental sync + human overrides" --> N
  N -. "Inject context & rules on start" .-> AI
  Q --> U
  N --> U
  U -- "Decide / Reply / Launch task" --> Q
  Q -. "Relay reply / Spawn session" .-> K
  K -. "Auto-answer / Push back / Dispatch" .-> AI
```

| Role | Responsibilities | Hard Boundaries |
|---|---|---|
| **User (Direction Owner)** | Make key decisions, review deliverables, execute human-only actions, establish direction rules | Never hunt across dozens of chats for todos; never hand-maintain progress logs |
| **Kowalski (Chief of Staff)** | Watch all sessions, grade actions, prepare briefs, surface urgent blockers, relay replies, act as **sole writer** of direction notes | **Never make business decisions for the user**; **never invent sourceless todos** (every item traces to a session) |
| **Worker AI Sessions** | Execute coding, debugging, research, and writing; continue once user decides | Must follow **session rules**: declare `USER_ACTION`, **one non-`info` ask at a time**, mark bot-to-bot traffic as `info`, **read-only** on direction notes |

---

## 3. Domain Model & Source of Truth Boundaries

### 3.1 Core Vocabulary

- **Direction**: One independent project or workstream. A session belongs to at most one direction.
- **Session**: A single AI worker session managed by `botmux` (any CLI harness: Claude Code, Codex, Antigravity, Cursor, etc.). Sessions are the sole source of decision items.
- **Message**: A single turn, strictly typed by sender: **user** (closes pending items), **session** (worker output, can open items), **other bot** (never treated as user reply), **system** (schedule/recovery notices, never treated as user reply).
- **Action (`USER_ACTION`)**: Fixed 5-value enum declaring what the human must do:
  - `decide` — pick among options, approve direction/plan
  - `review` — inspect deliverables, PR/MR approvals, **conclusions of delegated research/fact-checking**
  - `operate` — human-only action (OAuth/device login, clicking approvals, manual setup)
  - `track` — waiting on an external person or dependency; report back when resolved
  - `info` — progress updates, pure action receipts, routine scheduled reports, bot-to-bot coordination (**kept off the decision queue**)
- **Urgent**: Orthogonal time-sensitivity flag for expiring auth links, hard blockers, or irreversible confirmations requiring immediate attention.
- **Decision Item**: Tracked unit spawned by a non-`info` worker message (`pending → handled / closed`), paired with a structured decision summary.
- **Direction Notes**: Living Markdown file (`directions/<name>.md`) serving two readers: (1) human owner (5-second overview), (2) new AI sessions (instant rules & decision-level context). Contains a structured body plus a trailing rules/skeleton section.
- **Knowledge Base**: Static long-lived documents (whitepaper, architecture, design specs) complementing dynamic direction notes.

### 3.2 Source of Truth Matrix

| Carrier | Authoritative For | Put Here | Never Put Here |
|---|---|---|---|
| **Raw sessions** | Full reasoning & logs | Verbatim discussions, tool outputs, traces | Global status summaries |
| **Decision queue** | Active human actions | Open asks, decision briefs, reply/dismiss actions | Routine `info` updates |
| **Direction notes** | State & shared memory | Core narrative, current status, active rules, >14d stalls, source links (`~2000–3500` chars) | Duplicate todo lists, raw command dumps |
| **Static docs & external trackers** | Specs & delivery ledgers | Whitepaper, architecture, code repos, external issues/PRs | Duplicated verbatim inside direction notes |

---

## 4. Core Workflows

### 4.1 Session Ask → Decision Closure

1. Worker emits a message with `USER_ACTION` (enforced by hook) and optional `--attention` urgency.
2. Kowalski grades/validates: `info` stays silent; non-`info` creates or updates a Decision Item and generates a concise brief.
3. Normal items appear in the Dashboard queue silently; **only `item.Urgent`** triggers desktop notification and optional private DM (deduplicated).
4. User replies in the original thread or directly from Dashboard; Kowalski relays the reply and closes the item as `handled`. Explicit dismiss/ignore exits exist for already-resolved items without messaging the worker.
5. **Internal agent calls stay quiet**: Unregistered headless sub-sessions and bot-to-bot dispatched threads without human participation never enter the user's queue unless `--attention` fires or the user joins.

### 4.2 Multi-Session Synthesis → Bidirectional Direction Notes

1. New sessions are auto-classified into a direction (only when high-confidence).
2. Periodically (default `30m`), Kowalski merges new messages, pending comments (`> [!kowalski]` or Dashboard inline comments), and manual user edits into `directions/<name>.md` (versioned in Git).
3. **Human edits always win**: Manual edits made in Obsidian are detected via git diff and preserved on subsequent syncs. Long-term style/writing comments are promoted into the trailing rules block.

### 4.3 Deputy Mode: Managed Threads, Triage & Lifecycle

In deputy mode, Kowalski actively manages the bidirectional channel between user and workers:

1. **Create / Route / Reuse (`kow task route`)**: Evaluates active and recently closed (<24h) tasks in the same direction across **fit × prompt-cache warmth (≤55m hot window) × context size**:
   - `reuse_active`: continue a warm, focused active session
   - `reopen_closed`: resume a recently recycled session via `botmux resume`
   - `new_task`: dispatch the best-matched worker profile (`harness + provider + strengths`) into a new thread with direction context and the single-`@user` contract
2. **Handoff (`kow task handoff`)**: Distills context from a long, cold, stuck, or unmanaged session into a clean brief for a fresh managed task.
3. **Downstream auto-answer**: If a worker asks a question already settled in direction notes or prior decisions, Kowalski answers directly in the thread without disturbing the user.
4. **Upstream pre-review & race protection**:
   - Incomplete outputs or rule violations are pushed back in-thread (circuit-breaker after 2 consecutive push-backs).
   - Even when a worker marks an update `info`, unresolved external waits/approvals spawn a non-urgent `track` item so subtasks are never dropped.
   - Before sending any auto-answer or push-back, Kowalski re-syncs the session and checks `inbox/` to abort if the user already intervened.
   - Non-`info` task sends without `--response-kind final` are blocked by hook.
5. **Lifecycle & recycling**: Completed tasks auto-close after `recycle_delay` (default `30m`) of silence (`botmux delete` locally or queued command on remote nodes) and can be reopened anytime (`kow task reopen`).

### 4.4 Multi-Machine Fleet (`Hub + kow node`)

When worker bots run on additional machines (e.g. a Linux server or secondary workstation), a lightweight static binary `kow node run` runs outbound-only sync to the Hub:
- **Zero inbound credentials**: Remote nodes push sessions, incremental messages, and live token usage to Hub's independent `node_listen` port authenticated by `node.token`; Hub returns pending `close`/`resume` commands in the sync response.
- **Crash-safe cursors**: Remote state is only `~/.kowalski-node/cursors.json` (no SQLite), advancing strictly after HTTP 200.
- **Unified view**: Remote sessions carry a node badge and participate identically in decision queues, triage, direction notes, usage tracking, and worklogs.

### 4.5 Token Usage, Cost Transparency & Effort Worklog

- **End-to-end metering**: Tracks Kowalski background LLM calls (broken down by role: `triage / notes / summary / grade / classify / route`), deputy sessions, and all local + remote worker sessions.
- **Clean deltas**: Pre-existing sessions record an initial baseline (counted in `all` only, not daily/7d/monthly deltas); `/clear` resets never produce negative counts. Custom `model_pricing.json` supports longest-prefix matching and `monthly_budget_usd` budget bars; unpriced models stay honestly labeled unpriced.
- **Effort & Impact (`kow worklog`)**: Estimates daily human time vs. agent time per direction, leverage ratio, noise-filter rate, deputy deflection count, and cache hit rate; supports external refs (`kow dir set-ref`, `kow task set-ref`) and pluggable `worklog_source_cmd` / `worklog_sync_cmd` commands.

---

## 5. Maturity Panorama

| Stage | Focus | Core Capabilities | Status |
|---|---|---|---|
| **Stage 1: Chief-of-Staff Inbox** | Visibility & zero missed asks | Multi-CLI observation, action grading, one-ask rule, 5-group queue, decision briefs, urgent alerts, auto-classify, Obsidian notes with bidirectional overrides | **Shipped** (V1.0) |
| **Stage 2: Operator Console** | Decide & annotate in one screen | Direct reply from Dashboard, session launcher, desktop notifications, internal-agent noise filtering, inline text-selection comments | **Shipped** (V1.1) |
| **Stage 3: Active Deputy** | Manage bidirectional flow & lifecycle | Managed threads, single-`@user` contract, auto-answer, pre-review push-back, race guard, `track` safety net, silent normal escalation, pluggable message links, auto-recycle/reopen, cache-aware routing, handoff, read-only research → `review` | **Shipped** (V2.0 / Wave 5–9.4) |
| **Stage 4: Fleet, Cost & Effort** | Multi-machine & full transparency | `Hub + kow node`, multi-LLM backends (`agy` / `claude` / `codex` / `cursor` / `openai` + `llm_bin`), end-to-end token/USD metering, daily effort worklog & pluggable external sync | **Shipped** (V2.1 / Wave 6–9.3) |
| **Stage 5: Proactive & Polish** | Proactive nudges & UX refinement | See [roadmap.md](roadmap.md) | **Planned** |
