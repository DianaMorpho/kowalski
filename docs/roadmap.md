# Kowalski Roadmap & Current Status

> Snapshot as of **2026-12-21** (after Wave 9.4 & GitHub open-source split).

## Shipped Baseline (Stages 1–4)

All core capabilities through V2.1 / Wave 9.4 are implemented and verified:

- **Local-first core (V1.0–V1.1)**: Single Go binary + embedded React/Vite dashboard (`127.0.0.1`), SQLite storage, Obsidian Markdown vault (`directions/`, `knowledge/`, `archive/`), Git-backed manual-edit preservation, `> [!kowalski]` & inline Dashboard comments, desktop notifications.
- **Deputy bidirectional loop (V2.0 / Wave 5–7)**: Managed threads, single-`@user` contract, cache- and size-aware 3-way routing (`reuse_active` / `reopen_closed` / `new_task`), downstream auto-answer, upstream pre-review push-back with 2-strike circuit breaker, inbox race-condition guard, unresolved-wait `track` safety net, silent normal queue vs. urgent-only DM, pluggable `message_link_cmd`, 30m auto-recycle & `reopen`.
- **Multi-machine & observability (V2.1 / Wave 6, 8, 9.1–9.4)**:
  - `Hub + kow node` outbound-only multi-machine sync (`make build-linux`, zero SQLite on node)
  - End-to-end Token & USD usage tracking (`model_pricing.json`, `monthly_budget_usd`, stacked daily trend chart)
  - Effort & Impact worklog (`kow worklog`, external refs, pluggable `worklog_source_cmd` & `worklog_sync_cmd`)
  - Session handoff (`kow task handoff`) for long/cold/stuck/unmanaged sessions + `--response-kind final` send guard
  - `cursor` CLI LLM backend, `llm_bin` custom executable override, `~/.cursor/hooks.json` integration
  - Delegated read-only research/fact-check conclusions routed to `review` queue

---

## Known Issues (Quick Fixes)

1. **Multi-instance Dashboard cookie collision**: `internal/dashboard/auth.go` uses a static cookie name `kowalski_dashboard`. Running two instances accessible via different ports on `127.0.0.1` (e.g. local personal instance + SSH-forwarded secondary instance) causes browsers to overwrite each other's login cookie.
   - **Planned fix**: Scope the cookie name by port or instance fingerprint (e.g. `kowalski_dashboard_<port>`).
   - **Current workaround**: Access one instance via `127.0.0.1:<port>` and the other via `localhost:<port>`.
2. **Cursor CLI token usage reporting**: Pending upstream `botmux` support for extracting live token counts from `cursor-agent` sessions (UI currently annotates this gap).

---

## Stage 5 Candidate Directions (Pending Prioritization)

1. **Immediate comment-triggered notes sync & diff UX**
   - After submitting a Dashboard or Obsidian `> [!kowalski]` comment, trigger a 2-minute debounced sync for that direction alone (instead of waiting for the 30m tick), persisting pending triggers across restarts.
   - Add a diff view and comment-to-history jump in the Dashboard Direction Notes page.
2. **Proactive stall & long-pending watcher**
   - Periodically scan `active` managed tasks for silent stalls (e.g. external wait open > N days, background job silently dropped, worker unresponsive) and emit rate-limited summary reminders instead of waiting passively for new messages.
3. **Remote node (`kow node`) enhancements**
   - Optional lightweight hook installation on remote nodes so remote workers declare `USER_ACTION` and obey the single-`@user` guardrail directly (cutting LLM grading calls).
   - TLS/encrypted transport option and an initial-sync cutoff flag so newly attached nodes do not flood the queue with ancient historical messages.
4. **Cost & effort governance refinement**
   - High-burn session anomaly alerts and automated weekly/monthly cost & leverage digests.
   - Decide wall-clock deduplication vs. per-session sum for overlapping user-effort intervals in `kow worklog`.
5. **Dashboard polish & multi-instance ergonomics**
   - Fix multi-instance cookie scoping (see Known Issues #1).
   - Add one-click **Reopen** on recently closed tasks and a per-task **Triage Audit Log** view (showing why Kowalski auto-answered, pushed back, or escalated).
   - Optional `managed_bot_app_ids` / `ignore_bot_app_ids` filtering in `config.json` for users running multiple logical bot groups against one `botmux` instance.
