---
title: Limits and failover
weight: 5
aliases: ["/docs/failover/"]
---

Plans have usage windows (five hours, a week) and logins expire. aims keeps track of both, steers new sessions away from accounts that cannot work right now, and repeats a headless run on another account when that is safe.

## Check a move before you need it

Run `aims doctor --handoff` in your project. Each line describes one direction between two profiles of the same tool. A blocked pair cannot move safely. A warning identifies differences that can affect tools or require approval, such as a missing MCP server, a missing bearer token variable or a separate Codex hook trust directory.

The check reads local settings without starting providers or MCP servers. Add `--logins` to inspect local sign-ins through the native credential store or CLI. Neither check can guarantee remote access, OAuth validity or a prompt-free restart.

During an automatic move, a return or `aims move`, aims checks the saved conversation before stopping the current process. Claude Code must report a matching transcript. Codex must have one matching rollout with the same session ID. If the evidence is missing or ambiguous, the session stays open. If a message was held and could not be sent, aims tells you to resend it.

A restart uses the explicit ID and checks the first observed session against the original file. If they disagree, aims stops the restarted process and reports the original ID. Claude's prompt hook can block a mismatched first message. Codex reports the session after launch, so aims cannot guarantee that a turn has not already started.

## When an account counts as unusable

| Mark | Set by | Cleared |
| --- | --- | --- |
| **Limited** until a time | a run that failed on a usage limit; `aims failover`; `f` in the dashboard; the AI through `aims_failover`; a live check | at that time, a run on it that succeeds, a live check that finds it working (only a mark aims set itself), or `aims clear` |
| **Busy** for 2 minutes | a run that failed on a short rate limit (HTTP 429, "too many requests") | at that time |
| **Login expired** | a run that failed on a login error; `aims failover --reason login`; a live check | `aims login`, a run that succeeds, a live check that finds it working (only a mark aims set itself), or `aims clear` |
| **Not logged in** | the account's folder has no login | `aims login` |
| **Near limit** | the last usage report has an account window (`5h`, `7d`, not one model's own) at or over its [threshold](#thresholds) (95% by default); `aims status` shows it as `limited` with the time left | when that window resets |
| **One model limited** | a run that failed on a limit of its model, or the last usage report with that model's own window at or over its threshold; `aims status` shows it as `Fable limited`. The account stays usable for [its other models](#one-models-limit) | at the model's reset, a run on that model that succeeds, a later report that shows a new period with room, or `aims clear` |
| **On hold** | `aims hold <tool> <profile>` | `aims hold <tool> <profile> --off` |

## What aims does

The policy is fixed. The accounts are tried in [order](#order), the active one first:

| Situation | What aims does |
| --- | --- |
| Nothing wrong | New and running sessions use the first usable account. |
| The first account's 5-hour limit is used up | Sessions use the next usable account. Once the first works again, they go back to it. |
| The first account's weekly limit is used up | Sessions stay on the next account until the weekly reset. |
| Only one model's limit is used up | Sessions on that model use the next account that has room for it. Sessions on other models stay. See [One model's limit](#one-models-limit). |
| Every account is limited | The session uses the account that resets first, and continues on its own when it resets. With [other tools](#go-on-in-another-tool) set, it goes on in the first of those that can take it. |
| A login died | Next account, and a hint to run `aims login <tool> <profile>`. |
| A short 429 rate limit | Next account for about 2 minutes, then back. |

aims tells the 5-hour limit from the weekly one by the provider's message ("session limit" and "5-hour limit" are the 5-hour one) or, when the message does not say, by which window the last usage report shows used up.

A limit mark lasts until the reset time the provider gave ("resets 5pm", "try again in 2 hours") or the last usage report shows, and for 5 hours when neither says. A used-up spend limit or credit balance counts as a limit too. When the message names one model ("You've hit your Fable limit"), only [that model](#one-models-limit) is marked, because the account's other models still work. `aims failover --minutes 90` sets it yourself. A short rate limit or a 5-hour limit does not replace a weekly mark that lasts longer, and no check aims makes on its own shortens or lifts a rest you set.

After a banked reset, a newer successful quota reading below the threshold for the same window overrides an older automatic plan-limit mark when choosing an account. The stored mark is kept; manual failover marks, short request-rate limits, unknown windows/percentages and login errors remain authoritative. A quota refresh can succeed while an old login-error mark still blocks CLI routing: it does not verify native model access. A live check lifts only marks from before it started, and one that could not read a Codex account's limits lifts none. `aims move work` asks Codex about the account you name and also lifts a mark you set on it. If that account already works in its provider CLI, `aims clear claude work` removes only its saved marks, keeping login files, quota readings and conversations.

Every mark remembers who set it and the provider's message. The dashboard's card and `aims status --json` show it, and the line aims prints when it skips an account names it, with the command that removes it:

```text
› claude: skipping "work" (5h limit for 4h53m, marked by a live check), using "personal"
  works again? aims clear claude work
```

## One model's limit

A plan can limit one model on its own, such as Fable's weekly limit in Claude Code or GPT-5.3-Codex-Spark's in Codex. When only that is used up on `work`, a session on Fable moves to `personal`, and sessions on other models stay on `work`:

- aims reads the model from the conversation, and follows a change made with `/model`. For a new session it goes by `--model` (`-m` and `-c model=` in Codex), then the environment and settings Claude Code reads, or Codex's `config.toml`. When it cannot tell the model, for example with a Codex config profile, only the account's own limits count.
- When no other account has room for the model, the session stays where it is and aims says so. Pick another model with `/model` to go on at once. Otherwise the conversation continues on its own when the model's limit resets. It does not go on in another tool.
- A new session for which no account has room starts on the first usable account, with a warning.
- When neither the tool nor the last usage report says when the model's limit resets, it counts for 5 hours (`cooldownMinutes`). If it is still there after that, the next one lasts twice as long, up to a week.
- A model that goes on only with usage credits ("Fable 5.2 now requires usage credits") counts as limited, so the session moves to an account that still includes it.
- `aims move work` does not move a conversation to an account without room for its model.

`aims status` names the limited models next to the account, and `modelLimits` in `aims status --json` has each with its reset time.

## Before a session starts

Every `aims claude` or `aims codex` without `@profile` checks the preferred account first (the terminal's pin, then the active account). If it is unusable, aims takes the next usable account in failover order and tells you which one it skipped and why. If every account looks limited, Codex is first asked whether that is still so (for free, through its app server), since a limit can lift before its mark does. If no account looks usable but one has a known reset, it tries the one with the earliest reset. Its warning lists each blocking reason, including login errors, and gives recovery hints; a login problem is not described as a quota limit. If no reset time is known, it starts the preferred one anyway (or, when that one is [on hold](#holding-an-account), the first account that is not), with a warning, so you still see the tool's own message. When every account is on hold, a session without `@profile` does not start and aims names the command that starts one. When a session starts on another account than the preferred one, Codex, where aims has no status line to show it, starts 2 seconds later, so what aims said can be read first.
`@profile` means "this account, no matter what": aims warns if it looks unusable but does not switch.

## During a headless run

A headless run (`claude -p`, `codex exec`, or the `aims_run` MCP tool) that fails with a limit or login error is marked as above. aims then runs it again on the next account **only when the failed attempt cannot have changed anything**:

| Output format | Error | Repeated? | Why |
| --- | --- | --- | --- |
| `claude -p --output-format stream-json`, `codex exec --json` | limit or login, no tool call seen | yes | the stream shows every tool call, and there was none |
| same | limit or login, after a tool call | no | the run may already have edited files or run commands |
| plain text or `json` | limit or login | no | the output does not show whether tools ran |

Output analysis keeps at most 1 MiB per line. A longer line is still passed through unchanged, but aims skips its analysis and does not automatically repeat that attempt. Analysis resumes after the newline, so later status messages remain readable without treating fragments of a large event as separate events.

When it does not repeat a run, aims says so, and the next run goes to another account. Output of a failed attempt is held back for a few seconds, so a repeated run prints only the second attempt's answer. A run that succeeds clears the marks it started with, provided the account registration, login identity and marks have not changed while it ran. A later failure or manual failover mark from another session is preserved.

Errors are read only from the tool's own error output and final status, never from the model's answer or your prompt, so a prompt about rate limits does not trigger a failover.

## In an interactive session

A session started with `aims claude` or `aims codex` without `@profile` (or with plain `claude` and `codex` once the shell integration is on) is supervised and moves by itself. It says so when it starts, Claude Code's status line shows `auto`, and `aims` lists it as "moves at a limit". `aims claude@work` (status line: `pinned`), `claude` without the shell integration (`not via aims`), a Claude Code session in a worktree (`-w`) or tmux (`--tmux`), a Codex Cloud session (`--cloud`), and tools started without aims are not: they keep the login they started with, because Claude Code and Codex read it once, when they start. A conversation only moves to accounts that share its history (the default); one with its own history stays put.

When the account of a supervised session hits a usage limit or its login dies, aims stops the tool and starts it again on the next usable account. It resumes the same conversation (`--resume <id>` for Claude Code, `codex resume <id>` for Codex) with the prompt "continue". Every option you passed is kept; your original prompt and its images are not sent again. aims says what it did:

```text
› claude: personal hit its usage limit; continuing this conversation on work
› claude: personal works again; this conversation goes back to it
```

- **Going back.** Once the first account works again, the conversation goes back to it, without cutting anything short. In Claude Code the move waits for your next message: the hook holds it back (Claude Code shows "blocked by hook: aims: moving this conversation to …"), aims restarts the session on the first account and sends that message there, so nothing you typed is lost (an image you pasted is; paste it again). Codex has no such hook, so it moves once the session has sat idle for two minutes.
- **Before the limit.** If the account is at the threshold (95% by default), the conversation moves on before the hard limit, the same way.
- **Every account limited.** For Codex, aims first asks the app server about every account, which costs nothing: an account whose mark is out of date takes the conversation right away. Otherwise aims waits for the first reset, a minute after it so the tool's own automatic continue wins, and continues on that account. Meanwhile it looks again every 30 seconds, so an account that comes back sooner (`aims clear`, a live check) takes the conversation, and it asks Codex again every 5 minutes; when an account it was sent to hits the limit again, it asks half as often. A move that fails on something passing, such as a CLI that does not answer in time, is tried again 30 seconds later. A conversation can also [go on in another tool](#go-on-in-another-tool) instead of waiting.
- **Codex goals.** A `/goal` the limit stopped is set active again before the restart (through Codex's app server), so Codex goes on with it instead of asking "Resume paused goal?". A goal you paused stays paused.

A completed response in a supervised session also clears unchanged marks from before that worker started. An interrupted turn, an idle-session recheck or a failed response does not count as success. Usage readings are kept, and a newer mark or changed login is not cleared by an older worker.

A restart goes on with the model and effort the conversation had at its last turn, also when you changed them inside it (`/model`, `/effort`): Codex restores them itself, and aims passes Claude Code's from its transcript. When Codex has put the conversation on its Reserve model because of a limit, the restart goes back to the model and effort it had before. Claude Code's permission mode (shift+tab) is carried over too, except bypassing permissions, which only the options you started with can turn on. A mode the installed version cannot be started in becomes your default mode, never a freer one. Codex's sandbox and approvals stay as you started the session. Codex has a check, off by default, that refuses a conversation another account began (`cli_resume_account_check`); aims keeps it off for the conversations it resumes. The other options you started with are kept. What lives only in the session, such as background shells, is not kept.

It goes on in the folder the conversation works in, also when the tool changed that itself: with `/cd`, or in a worktree of Codex's (`/worktree`, `--worktree`). The account order stays that of the folder the session was started in. When the folder it works in is gone, it stays on its account and aims says so.

Folders you added with `--add-dir` stay readable. Claude Code asks about one it does not trust at every start, so aims passes it differently after a restart: its files can be read, but its skills, commands and agents are not loaded, and git commands in it may ask first. To keep those too, start Claude Code in that folder once and trust it.

### Go on in another tool

By default a conversation waits when every account of its tool is limited. It can go on in another tool instead:

```bash
aims failover tools                # which tools could take one now
aims failover tools codex grok     # set them, in the order aims tries them
aims failover tools --off          # wait for the reset again
```

In the app it is **Settings → Accounts → Switching → When every account is limited**.

- **When.** A limit or a dead login cut a turn short in a supervised session, no other account of the tool can go on, and the first reset is more than 15 minutes away or not known. Nothing moves for a short rate limit, or early at the threshold. New sessions, headless runs and sessions pinned to an account (`aims claude@work`) stay in their tool.
- **Where to.** The first tool of the list that can take it now. A conversation that came from a tool you did not list tries that one first. In Claude Code and Codex, their own order picks the account, so [hold](#holding-an-account) the ones that must not get it. Antigravity, Grok, Kiro and OpenCode need a usage reading that shows room. A tool that would first ask something, such as whether to trust the folder, is passed over. While none can take it, aims says why, waits for the reset and looks again every 30 seconds.
- **What it takes along.** aims writes a brief from the conversation's record, on this computer and without a model: what was asked and answered, the goal and the plan, the files changed, the last commands, and the instructions the first tool followed. The next tool starts in the same folder and reads that first. Its model and permissions are the ones you set for it, not those of the first tool.
- **Who reads it.** The next tool sends all of that to its own provider, your `CLAUDE.md` or `AGENTS.md` included. List only tools that may have it.
- **After that.** The conversation stays there. In Claude Code and Codex, aims keeps moving it between accounts, and the same applies when that tool runs out too. Back in a tool it was in before, it goes on in its conversation there and reads only what happened since. The other tools are its last stop: aims only starts them, and they may ask you once before they read the brief. When the last tool ends, aims prints how to open the parts the others have.
- **When it cannot start.** A tool that ends with an error right at its start gives the conversation back: it opens again where it was and waits there. aims does not try that tool again until the next limit.

```text
› claude: personal hit its usage limit; this conversation goes on in Codex on personal
```

To do it yourself at any time, run `aims move codex` in the session, or `aims move codex@work` for one account. That needs no list. See [`aims move`](../commands#move-to-another-tool).

The briefs are in `~/.aims/handoffs`, readable by you only. aims deletes them after 30 days, and `aims clean` does at once.

### Codex hooks

Codex stops at "Hooks need review" when a hook is new or changed, for example after a plugin update, and waits for a key. A session aims restarts while you are away, or brings to Codex from another tool, would wait there until you come back. Choose **Run Codex hooks when aims restarts a session on its own** in `aims setup` (or `aims setup --trust-hooks`) and aims adds `--dangerously-bypass-hook-trust` to the restarts it makes itself; sessions you start still show the review. The first restart in a folder the session was not started in still shows it, and so does a conversation that comes from another tool to a folder with its own Codex settings (`.codex`, `.agents`, `.mcp.json`). It is off by default and not part of `--all`: hooks run outside Codex's sandbox, and with it on a hook that changed overnight runs without you reviewing it. It is `failover.trustHooks` in `config.json`.

### Codex folder trust

Codex asks "Trust this folder?" when it starts in a git repository it has no answer for, and waits. A session that began before the folder became a repository (`git init` during the conversation) reaches that question only when aims restarts it. On the restarts it makes itself, and when a conversation comes from another tool, aims trusts the folder the session was started in for that start only, with `-c projects={...}`; nothing is written to `config.toml`, so Codex asks again the next time you start it there. An answer you gave, trusted or not, is kept. A folder with its own Codex settings (`.codex`, `.agents`, `.mcp.json`), which trusting would load, stays your question: that restart waits for you, and until you have answered it a conversation of another tool goes there only when you ask for it.

How aims knows: for Claude Code it passes `--settings` with SessionStart, UserPromptSubmit, Stop and StopFailure hooks to each session, in a file readable only by you under `~/.aims/runs` (your settings files are not changed, and a `--settings` you pass is merged). For Codex it follows the conversation's rollout file under `sessions/`, and starts `codex` with `--no-daemon` (`-c features.daemon_auto_start=false` on a Codex without it) so the conversation lives in the process aims stops, whether or not a background daemon runs. Every few seconds it asks the system which rollout that codex has open for writing (`lsof` on macOS, `/proc` on Linux), so it follows a conversation you open inside Codex too (`/resume`, `/new`, `/fork`), and never another Codex's. Where it cannot ask (Windows), it follows the one conversation started in that terminal's directory; when two could be it, the session is not followed rather than followed into the wrong one, and aims says so.

Codex can show a status line from an MCP server since 0.178.0, but aims does not offer one. What aims has to say during a session (a move, every account limited, a session it cannot follow) also goes out as a desktop notification, which Ghostty, iTerm2, WezTerm and kitty show. Other terminals ignore it.

To move a supervised conversation yourself, run `aims move work` inside it (`!aims move work` in Claude Code or Codex), or ask the model, which calls `aims_move` (your client asks you to approve it). It stays on that account while it works.

`aims move ../web` moves it to another project folder instead. The account stays the same unless a limit ends the turn before the move: then one restart changes both. From then on, the account order of that folder applies. See [Move to another folder](../commands#move-to-another-folder).

Two logins of the same account (the same e-mail and the same organization or workspace) share its limits: when one is limited, aims does not move the conversation to the other. A personal plan and a team seat on one e-mail are two accounts.

For the sessions that do not move, end the session (`esc`, then `/exit` or `ctrl+c` twice) and run:

```bash
aims failover claude --resume
```

It marks the account you used last and continues the same conversation on the next one. With history shared (the default) the new session reads the whole conversation, so the context is all there; only work that was cut off, such as a background agent that failed on the limit, has to be asked for again. The active account stays as it is: new sessions use the next one while the mark lasts and come back on their own when it lifts. `--to <profile>` makes another account active instead, as `aims use` would. Inside the session, the model can do the first part itself through the [MCP server](../ai-integration#mcp-server) and then tell you the command to continue.

With the [status line](../ai-integration#status-line) on, Claude Code shows the plan usage of the running account, and suggests `aims failover claude` with the next account's name once a window passes the threshold.

## Where usage numbers come from

| Tool | Source | Cost |
| --- | --- | --- |
| Claude Code | The status line while you work; `aims usage --refresh` also reads the profile's existing OAuth usage access without renewing its login. | none |
| Claude Code | `aims status --live` / `aims usage --live`: a one-word Haiku prompt at low effort, to verify the login | a small model request |
| Codex | `aims usage --live`: Codex's local app server reports the account and its rate limits | none |

`aims usage` shows the last report with every window and its reset; `aims status` shows the window that decides each account's state. `r` in the dashboard runs the live check.

## Order

`aims status` lists each tool's accounts in failover order, the active one first. While the active account is limited or logged out, new sessions use the next usable one in this order, tagged `standing in for <active>`, and return to the active one once it works again. To use personal and fall back on work:

```bash
aims order personal work            # every tool that has both
aims order claude personal work     # Claude Code only
aims order                          # asks, shows the order, saves it once you confirm
```

The first account named becomes the active one. `aims use` moves an account to the front the same way.

## Settings

In `~/.aims/config.json` (see [Configuration](../configuration)):

```json
{
  "failover": {
    "auto": true,
    "threshold": 95,
    "weeklyThreshold": 98,
    "cooldownMinutes": 300
  }
}
```

| Key | Default | Meaning |
| --- | --- | --- |
| `auto` | `true` | Pick another account when the preferred one is unusable. With `false`, aims warns but starts the preferred one. |
| `threshold` | `95` | Usage percentage of the five-hour window, and of every window but the weekly one, that counts as "near limit". |
| `weeklyThreshold` | same as `threshold` | The same for the weekly window (`7d`). `0` or absent follows `threshold`. A model's own weekly window, such as Fable's, uses the same value and counts only for sessions [on that model](#one-models-limit). |
| `cooldownMinutes` | `300` | How long a limit mark lasts when the reset time is unknown. |
| `tools` | none | The tools a conversation [goes on in](#go-on-in-another-tool) when every account is limited, in order: `claude`, `codex`, `agy`, `grok`, `kiro`, `opencode`. `aims failover tools` sets it. |
| `tools.<tool>.strategy`, outside `failover` | `order` | How aims picks among usable accounts: `order` or `reset-first`. See [Strategy](#strategy). |

### Thresholds

The five-hour window and the weekly one can stop at different points: a five-hour window that fills comes back in hours, a weekly one in days, so you might let the first run to 95% and leave the weekly one at 98%, or move a weekly window on sooner to keep some of it for later. An account can also have its own, in `threshold` and `weeklyThreshold` on [its profile](../configuration#profiles); each one it does not set follows the global value.

```bash
aims failover threshold                              # the thresholds in effect
aims failover threshold --5h 95 --7d 98              # every account
aims failover threshold claude work --7d 80          # work's own weekly threshold
aims failover threshold claude work --reset          # work follows the global ones again
aims failover threshold --reset                      # back to 95% for every window
```

Thresholds are percentages from 1 to 100. The same values decide when a session moves on, the status line's red and `→`, the colours in `aims status`, `aims usage` and the dashboard, and `thresholds` in `aims status --json`: `{"5h": 95, "7d": 98}` for each account, with `ownThresholds` for an account that sets its own (`0` follows the global value). `aims failover threshold --json` prints the global ones. Other tools' windows in `aims usage` use the global ones.

### Strategy

Each tool picks among its usable accounts in one of two ways:

- `order` (the default): the active account, then the [order](#order). A conversation that moved away goes back to the active account once it works again.
- `reset-first`: the account whose weekly window resets soonest, then the one whose five-hour window does, then the order, to use up quota a reset would otherwise throw away. Reset times come from the last usage reading; an account without one comes after those with one. A running conversation stays on its account while that works, and moves only when it is about to run out, hits a limit or is put on hold, so it does not bounce as reset times change.

```bash
aims failover strategy                     # each tool's strategy
aims failover strategy codex reset-first
aims failover strategy codex order         # back to the default
```

Held, limited and logged-out accounts are never picked, and an explicit `aims claude@work` is not affected. `aims status --json` gives `strategy` for each tool; `aims failover strategy --json` prints `{"claude": "order", "codex": "reset-first"}`.

## Keeping logins alive

A login lasts while it is used: the tool renews its short-lived access token on the next request after it runs out. An account left alone for days can lose its login. `aims keepalive` renews every login whose access token has run out or is within 10 minutes of it, through the tool itself. A fresh login costs nothing.

```text
claude/work: renewed
claude/personal: fresh for 1h12m
codex/work: the login has lapsed (...)
```

Codex renews without a request to the model (its app server reads the account with a refresh). Claude Code uses a one-word Haiku prompt at low effort, the same check as `aims status --live`. Its limits apply only to that helper process; see [probe resource controls](../usage-data#login-probe-resource-controls).

`aims keepalive on` runs it every hour in the background and `aims keepalive off` stops it:

| System | Uses |
| --- | --- |
| macOS | launchd: `~/Library/LaunchAgents/com.doguyilmaz.aims.keepalive.plist`, output in `~/.aims/keepalive.log` |
| Linux | a systemd user timer: `~/.config/systemd/user/aims-keepalive.timer`, output in the journal. It runs while you are logged in, or always after `loginctl enable-linger` |
| Windows | the Task Scheduler: task `aims keepalive` |

It records your `PATH` so the background run finds `claude` and `codex`. `aims setup --keepalive` and `aims init --integrations keepalive` do the same as `on`, `aims doctor` reports whether it is on, and `aims clean` removes it. A login that has lapsed needs `aims login <tool> <profile>`.

A Claude Code login also has an end date that no renewal moves; only a new login does. Three days before it, `aims status`, `aims doctor --logins`, `aims keepalive` and the macOS app say when it ends:

```text
→ claude/work's login ends by Sat 08:59  aims login claude work
```

## Holding an account

To keep an account out of rotation without logging it out, for example a work login you only want to use on purpose:

```bash
aims hold claude work         # aims picks it for nothing
aims hold claude work --off   # back in rotation
```

A held account is never chosen on its own: not for a new session, not for a headless run repeated after a limit, not when a supervised conversation moves, and not as the account that resets first when every other one is limited. If it is the active account, new sessions use the next usable one, as when it is limited. It has no end date; it lasts until `--off`.

An explicit choice still uses it: `aims claude@work` starts on it without a warning. `aims use claude work` makes it the active account, but warns that only explicit starts use it while it is on hold. `aims move work` refuses it, since a supervised conversation would not stay there.

The hold is kept in the profile in `~/.aims/config.json` (`"held": true`), not with the usage marks: holding changes no login, credential, history or mark, and `aims clear` does not release it. `aims status` shows the account as `on hold`; `aims status --json` has `"held": true`, `"usable": false` and the reason `on hold`. Holding the only account that is not on hold is allowed, with a warning: new sessions then need `@profile`.

## Undoing a mark

```bash
aims clear claude work     # one account
aims clear claude          # every Claude Code account
aims clear --all           # every account
```
