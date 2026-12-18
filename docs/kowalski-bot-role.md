# The Kowalski bot: your deputy

`kow task` hands a task to one of your bots in its own thread of a work chat, and `kow run` takes up what that bot says there. Both work from the command line. To hand tasks over in a chat instead, run one more botmux bot as Kowalski's deputy: you tell it what you want, it opens the threads with `kow task`, and it is the only one that mentions you about them.

## How a task runs

```mermaid
flowchart LR
    You((You)) -- goal --> K[Kowalski bot]
    K -- "kow task start" --> T[thread in the work chat]
    W[worker bot] -- "replies, --no-mention" --> T
    T --> R[kow run: triage-tasks]
    R -- "answer / push back" --> T
    R -- "escalate" --> Q[decision queue on the dashboard]
    R -- "urgent escalate only" --> P[private message from the Kowalski bot]
    Q --> You
    P --> You
    You -- "reply on the dashboard, or in the thread" --> T
    R -- "complete, then 30 min quiet" --> X[session closed]
```

1. You give the Kowalski bot a goal. It reads the direction's notes (`kow dir notes <direction>`) and asks `kow task route --direction <direction>` where the goal goes. When an earlier task of the direction, open or closed within a day, does closely related work, its session may take the goal on: `kow task route` weighs how close the work is, whether the session's prompt cache is still warm (idle 55 minutes or less of the hour the cache lives) and how long its context has grown. For `reuse_active` the Kowalski bot hands the goal to the open task with `kow task send <task> --kind user_reply`; for `reopen_closed` it adds `--reopen`, which resumes the closed session with `botmux resume` and takes the task back to work first. Otherwise, for `new_task`, it opens a thread with the bot the route picks (`kow task start`), whose first message has the task, the direction, the path of its notes and the rule that only Kowalski mentions you.
2. The worker bot replies in the thread with `--no-mention` and its `USER_ACTION`. `kow check-send` blocks its `--mention-back` and its `--mention` of you while you are away from the thread, and a reply that asks you to decide, review, operate or track without `--response-kind final`, which botmux would send as progress.
3. Each round, `kow run` takes up the worker's newest final reply, or a newer reply that asks you to act though the worker did not send it as final, once it is a minute old. It answers what the notes or your messages answer in black and white, sends back material that lacks a comparison of options, the impact, a recommendation or evidence, puts what needs you on the decision queue with a three-sentence summary, or marks the task delivered. A reply that still lists something waiting on you or on others, such as an approval, goes on the queue to track or operate, even when the worker said it needs nothing from you; a task is delivered only when nothing of it waits. A task that asks the worker to find something out, such as to check facts, investigate or sum up, puts the conclusion on the queue to review before it is delivered, even when the work was read-only and the worker marked it as needing nothing; the worker is told to send such a conclusion as review. Only a routine report, a receipt of an action with no new finding, or a reply after you closed the task is ignored or delivers the task without you. You take up the queue on the dashboard; only what can not wait, such as a permission only you can give, a link that expires, a blocked rollout or an irreversible step, also reaches you in private as the Kowalski bot. After `triage_max_auto_rounds` answers and push backs in a row, code, not the LLM, asks you instead.
4. You answer on the dashboard, where the card's reply box posts your words in the thread through Kowalski and wakes the worker, or you step into the thread and talk to the worker yourself. Either way the rounds Kowalski answered alone start over. While you have written in the thread within `triage_human_quiet_window`, Kowalski neither answers nor pushes back, and the worker may mention you. Kowalski reads the thread again just before it posts, so what you said while it decided wins, and the worker is told that your word wins over a push back or an answer of Kowalski that comes after it.
5. A delivered task's session closes `recycle_delay` after the delivery. A message in the thread before that takes the task back to work, and `kow task reopen` or `kow task send --reopen` takes it back later.
6. When you want to go on with an older session that grew long, went cold, may hang, or is no task of Kowalski at all, the Kowalski bot checks it with `kow task inspect-session <session or task>` and, when any of those holds, hands its work to a new task with `kow task handoff --from-session <session or task> --goal "<next step>"`. The LLM distills a brief from the direction's notes and the session's newest messages, in five parts: the exact state with the items in flight, the resources and commands, the red lines, what to check first so nothing is done twice, and the next steps. The new task starts with that brief instead of rereading the whole session; without the LLM, or when it fails, the brief quotes the session's newest final answers. `--close-source` closes the source task, and `--dry-run` prints the brief without opening a thread.

## Set it up

1. Create a botmux bot for Kowalski (Claude Code works well) and put it in the work chat with the worker bots.
2. Set `kowalski_bot_app_id` to its app id (step 3). Wherever its session starts, `kow session-rules` then gives it the deputy's instructions, which `kow task role` prints, with the `KOWALSKI_HOME`, the `kow` binary and the notes vault your `kow run` uses, in place of the rules of a worker's session, and `kow check-send` lets it mention you.
3. Configure the home, with `kow setup install` flags or in `config.json`:

```json
{
  "kowalski_bot_app_id": "cli_...",
  "work_chat_id": "oc_...",
  "kowalski_user_open_id": "ou_...",
  "bot_profiles": [
    {"bot_app_id": "cli_...", "name": "Claude", "harness": "claude-code", "strengths": ["coding"]},
    {"bot_app_id": "cli_...", "name": "Codex", "harness": "codex", "skip_grant": true}
  ]
}
```

| Key | What it is |
|---|---|
| `kowalski_bot_app_id` | the Kowalski bot: it posts the tasks and messages you about them |
| `work_chat_id` | the chat where each task gets its thread |
| `kowalski_user_open_id` | your open id in the Kowalski bot's app; every app gives you another one. Left out, kow takes the one botmux recorded for that app by the email it links to `user_open_id`, then `user_open_id` itself |
| `triage_max_auto_rounds` | answers and push backs in a row before Kowalski asks you; default 2 |
| `triage_human_quiet_window` | how long after you wrote in a thread Kowalski leaves it to you; default `5m` |
| `recycle_delay` | how long a delivered task's session lives on; default `30m` |
| `skip_grant` (in a bot profile) | the bot's botmux daemon runs on another host, so kow can not let the Kowalski bot talk to it there; allow the Kowalski bot on that host yourself |

4. `kow run --triage-limit 10` takes up at most that many replies a round; `--triage-limit 0` leaves the tasks to you.

## The two rules

- **Only Kowalski mentions you.** A worker in a task's thread never mentions you; the Kowalski bot tells you what a task needs, one thing at a time, with the thread's link.
- **The thread is yours whenever you want it.** Kowalski answers in your place only while you are away, and what you said in the thread or on the dashboard wins over the notes and over Kowalski's earlier answers.
