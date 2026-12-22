---
name: aims
description: Manage several Claude Code and Codex accounts (personal, work) with the aims CLI. Use when the user asks which account is active, wants to switch accounts, hits a usage limit ("You've hit your limit", "usage limit reached"), sees a login error ("Please run /login", "refresh token was already used"), or wants to hand a task to another account.
---

# aims: several Claude Code and Codex accounts on one machine

aims keeps each account's login in its own config folder (`CLAUDE_CONFIG_DIR`
or `CODEX_HOME`). By default, settings and conversations link to the shared
`~/.claude` or `~/.codex`. A profile using `share: settings`, `share: none` or
custom exclusions may have private history. Check sharing before promising a
cross-account resume. Never copy login files to make a conversation visible.

## What a running session can and cannot do

- Env `AIMS_SESSION_PROFILE` names this session's account (`claude:work`,
  `codex:personal`); unset means the session was not started through aims.
- **A session started with `aims claude` or `aims codex` (no `@profile`) moves
  on its own** (env `AIMS_RUN` is set): when its account hits a limit or its login
  dies, aims restarts it on the next usable account and continues the
  conversation; once the first account works again, aims moves it back after a
  turn. When every account is limited, it waits for the first reset and goes
  on, or goes on in another tool the user listed (`aims failover tools`).
  Nothing to do; tell the user what happened if they ask.
- **To move such a session to another account on purpose**, call `aims_move`
  (or run `aims move [profile]`), then end your turn: aims restarts the session
  on that account once the turn ends and resumes the conversation, which stays
  there while it works. The user can do the same with `!aims move work`. With
  `tool` (`aims move codex`) the conversation goes on in another tool, whose
  provider then reads it: only when the user asks for that.
- Any other running session (`aims claude@work`, plain `claude` or `codex`) keeps
  the login it started with. `aims use` and `aims failover` change the account
  of **new** sessions, in this project unless `--global`. To move such a conversation, the user exits and runs
  `aims claude --continue` or `aims codex resume --last`;
  `aims failover claude --resume` does both.
- To use another account **right now**, run a self-contained task with it:
  the `aims_run` MCP tool (read-only unless you pass `write: true`), or
  `aims claude@work -p "..."` / `aims codex@work exec "..."`.
- A login opens a browser and needs the person. Never try to complete one;
  give the user the command: `aims login <tool> <profile>`.

## Tools

Prefer the MCP tools when they are available: `aims_status`, `aims_usage`, `aims_tokens`, `aims_switch`,
`aims_failover`, `aims_move`, `aims_clear`, `aims_run`, `aims_login_help`. Codex may not list
them up front: look for `mcp__aims__aims_status` and the rest among its deferred
tools (in `exec`, `ALL_TOOLS`; call `await tools.mcp__aims__aims_status({})`).
Plugin installations can namespace tools. Match the available tool names by
suffix and use one server. Do not install a second copy over a working setup.
Start with cached status. A live check can contact providers, and `aims_run`
starts a model request. Never use it as a connectivity test.

`aims_usage` also covers Kiro, Grok, Antigravity and OpenCode. Before you send
heavy or parallel work to a provider, call it with that `provider` and
`refresh: true`: a pool that looked free minutes ago can be gone. When a pool
runs out, every model in its row's `models` is out too; pick another pool.

Otherwise use the CLI:

| Task | Command |
| --- | --- |
| Accounts, logins, plan usage | `aims status` (`--live` asks the providers, `--json` for scripts) |
| Local token counts and their API price | `aims tokens today --cached --json` or `aims tokens --days 7 --group model --cached --json` (also by account, project or app); one conversation: `aims tokens --session <its id> --json`. State the period and coverage. Disabled or missing data is unknown. Do not enable indexing without consent. API equivalents are estimates, separate from quota and payments. |
| All provider limits and normal/banked resets | `aims usage --json`; `--refresh` updates free quota readers without a model prompt (Claude uses the profile's existing OAuth access without renewing it) |
| Personal reset reminder | `aims usage reset add <provider> <row-id> --at <RFC3339> --label <text>`; this never changes provider quota |
| Switch the account for new sessions in this project | `aims use work` (every tool) or `aims use claude work`; `--global` for every folder |
| The current account hit its limit | `aims failover claude` (marks it; new sessions use the next one) |
| Move this session's conversation now | `aims move work` (only in a session aims moves) |
| Go on with a conversation in another project folder | `aims move <pid or conversation id> ../web --check` shows what it loads there; without `--check` it moves. Inside the session the user runs `!aims move ../web`. Unsent text is lost. |
| Go on with this conversation in another tool | `aims move codex` (or `claude`, `agy`, `grok`, `kiro`, `opencode`; `codex@work` for one account). It starts from what aims wrote down, not from the full conversation. When every account is limited, on its own: `aims failover tools codex grok`; `aims failover tools` shows which could take it. Both send the conversation to that provider, so ask first. |
| Running sessions and what they do | `aims sessions` (`--json`; never shows prompts); move one from outside with `aims move --session <pid> work` |
| Undo a wrong mark | `aims clear claude [profile]` |
| Move earlier or later at a limit | `aims failover threshold --5h 90 --7d 98` (every account) or `aims failover threshold claude work --5h 80` |
| Keep an account out of rotation | `aims hold claude work` (`--off` puts it back; `aims claude@work` still starts it) |
| Spend the account that resets soonest first | `aims failover strategy codex reset-first` (`order` is the default) |
| Run something as a given account | `aims claude@work -p "prompt"`, `aims codex@personal exec "prompt"` |
| Log an account in again | tell the user: `aims login claude work` |
| Pin only this terminal | `eval "$(aims env work)"`; undo with `eval "$(aims env --reset)"` |
| Check paths and integrations without changes | `aims doctor --check` (`--json` for scripts) |
| Repair missing links and sharing-policy changes | `aims doctor --fix` (independent data and recovery copies stay) |
| Inspect local logins and CLI versions | `aims doctor --logins` |

If a privacy change is incomplete, close affected tools and run `aims doctor --fix` before launching the profile or exporting it to another app. Purge/wipe stop when native logout cannot complete; keep the registration for retry. For duplicate labels that use the same login folder, remove only the duplicate label without `--purge`.

## Editors, SDKs and orchestrators

Use `aims bridge` (or `--json`) to inspect the actual homes and shared
transcript paths without running a provider, probing a login or repairing files.
For a program that inherits CLI environment, use `aims exec -- <program>`.

For machine protocols, use `aims bridge run <tool>[@profile] -- <args>`:
it passes through stdin/stdout/stderr without buffering, retries or supervision.
For ACP clients, use `aims bridge acp <tool>[@profile]` with an already installed
upstream adapter. It preserves the adapter's bundled CLI and explicit runtime
overrides. Do not configure Codex app-server as an ACP agent.

`aims bridge install` creates dedicated executable links under aims' own
directory for clients that accept a single CLI path. It does not modify global
PATH, editor settings or credential files. `aims bridge commands --json` prints
credential-free command/argument/environment entries for client setup, including
a custom `AIMS_HOME`. `aims exec --launchers -- <program>` opts into those links
on that child's PATH only; `aims bridge uninstall` removes the owned links.
Install from a persistent aims binary, not `go run`.

These connections keep their account for the lifetime of the client's process;
aims preference changes apply to new processes. The client owns import/resume
and its sidebar's session list, even when conversation files are shared.
Managed application logins and API-native agents can keep separate credentials.
Use their supported CLI/provider connection instead of copying tokens or
rewriting session databases. `aims bridge t3` is an optional T3 settings preview;
it does not activate or modify a running app.

## Limits and login errors

1. **Usage limit.** In a session aims moves on its own (above), do nothing.
   Otherwise call `aims_failover` (or `aims failover <tool>`), then tell the
   user which account new sessions use now, as its answer says, and how to
   continue (`aims claude --continue`). Once the limit resets, new sessions
   return to the active account on their own. Headless runs started through aims move
   to the next account on their own, but only when the failed attempt did
   nothing; otherwise the account is marked and the next run uses another one.
   Check what a failed run already changed before running it again.
2. **Dead login** ("Please run /login", "OAuth token revoked", "refresh token
   was already used"). Call `aims_failover` with `reason: "login"` so new
   sessions avoid the account, and give the user `aims login <tool> <profile>`.
3. **Never copy** `.credentials.json` or `auth.json` between profiles. Refresh
   tokens rotate, so a copied login logs both copies out.

Keep the user's accounts apart: do not move work data to a personal account,
or the reverse, unless the user asks for it.
