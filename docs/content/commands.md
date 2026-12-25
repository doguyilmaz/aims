---
title: Commands
weight: 10
aliases: ["/docs/commands/"]
---

`aims help <command>` shows the same with examples. `<tool>` is `claude` or `codex`; `<profile>` is an account name you chose.

Arguments in `[brackets]` are optional. Leave them out and aims asks on a terminal: it lists your accounts with who they are and how they are doing, and checks before anything it cannot undo. A profile name alone means the tool that has it (`aims logout work`). In a script, a missing argument is an error that shows an example.

## Get started

### `aims init`

Sets up your accounts step by step: finds the tools and your current logins, names the accounts, sets what they share, connects the integrations and walks you through the logins. Run it again to add an account or reconnect the tools.

| Flag | Default | |
| --- | --- | --- |
| `-y`, `--yes` | | No questions; logins are left for later. Tools that already have profiles are skipped, so it is safe to repeat. |
| `--tools` | every installed tool | Comma-separated, e.g. `claude` |
| `--current` | `personal` | Name for the login you already have |
| `--second` | `work` | Name for the other account |
| `--share` | `all` | `all`, `settings` or `none`. See [What accounts share](../sharing). |
| `--integrations` | `all` | `skill`, `mcp`, `statusline`, `shell`, `keepalive`, `trusthooks` (comma-separated), `all` (all but `trusthooks`) or `none` |

### `aims login [tool] [profile] [-- tool flags]`

Runs the tool's own login for the profile, creating the profile if it is new. Without a profile, aims asks which account to log in, starting on one that needs it, or sets up a new one. Flags after `--` go to the tool:

```bash
aims login claude work -- --email me@company.com
aims login codex work -- --device-auth
```

`--share` sets the sharing mode of a new profile. When the login turns out to be an account another profile already uses, aims says so.

## Every day

### `aims status [tool]`

What is going on, in a few lines. Alias: `aims ls`.

With no accounts, `aims` and plain `aims status` offer guided setup in an interactive terminal. Decline to get the `aims init` hint. Scripts still get the status report.

- **Each account:** the plan, its state (`ready`, `limited 2h10m`, `login expired`, `not logged in`, `on hold`) and the usage window that decides that state. `●` marks the account sessions start on. A tag says when an account is `standing in for` the active one, `pinned in this terminal`, `isolated` or keeps its `own history`.
- **Under each tool,** when an account is out: what a session does now (`new sessions start on work`, `a session at its limit has nowhere to move`, `no account works now; sessions wait 1h23m`, `every account is on hold`). With [tools to go on in](../failover#go-on-in-another-tool), also which those are.
- **Open sessions:** the sessions aims started that still run, with their account, folder, age and last activity; for a session aims moves, what it does (`running`, `idle`, `waiting for work at 14:05`, `moving to work`, `moving to Codex on work`, `moving to ~/src/web`); `pinned` or `auto off` when they will not move at a limit. `aims sessions` lists the same with their pids.
- **Next:** what is left to set up, each with the command that does it. Empty once aims is fully set up. It can say:
  - an account is not logged in, is logged in to the same account as another, or has out-of-date details: `aims login <tool> <profile>`
  - a login [ends within three days](../failover#keeping-logins-alive): `aims login <tool> <profile>`
  - a tool has one account, so there is nothing to move to: `aims login <tool> <name>`
  - plain `claude` and `codex` skip aims: `aims setup --shell <shell>`
  - a session is pinned to an account: the command that restarts it on auto
  - the login keepalive is gone: `aims keepalive on`
  - auto moves are off: the setting that turns them on
  - an account takes no part in moves until no instance of the tool uses it: `aims doctor`
  - an account keeps unused database copies: `aims doctor --fix`

| Flag | |
| --- | --- |
| `--live` | Ask the providers first. Free for Codex and the other tools; costs a few tokens for Claude Code. |
| `--verify` | Ask Claude and Codex which account each login belongs to and whether that is the email aims shows. Free; changes nothing. |
| `--json` | Everything, as JSON: emails, every usage window, marks and who set them, `held` for an account on hold, and `loginEndsAt` when the login has a known end |
| `--meters` | Also list the [Grok and OpenCode accounts](#grok-and-opencode-accounts). With `--json`, each entry gets `kind` (`tool` or `meter`); a meter entry has `capabilities` and no `strategy`. Plain `--json` stays as it was. |

`aims status grok` and `aims status opencode` list that tool's accounts alone.

### `aims sessions`

The sessions started with `aims claude` or `aims codex` that still run, one line each: pid, tool, account, what it does, folder, age and last activity. A session aims moves between accounts is `running` (a turn is under way), `idle`, `waiting for <account> at <time>` (every account is limited) or `moving to <account, tool or folder>`; others are `pinned` or `auto off`. It reads only aims' own records in `~/.aims/sessions`: no provider is asked, and nothing you typed is shown. Records of sessions whose aims died, or whose pid now belongs to another process, are dropped.

| Flag | |
| --- | --- |
| `--json` | `{"schemaVersion":1,"generatedAt":…,"sessions":[…]}`; each session has `pid`, `tool`, `profile`, `mode` (`watched`, `pinned`, `unwatched`), `dir`, `started`, `lastActivity`, and for watched sessions `state`, `stateSince`, `waiting` (`on`, `at`), `moving` (`to`, `why`: `asked`, `hold`, `limit`, and `tool` or `dir` when it goes to another tool or folder), `canChangeFolder` and `canChangeTool` (it can go on in [another folder](#move-to-another-folder) or [tool](#move-to-another-tool); an aims from before that says nothing) and `conversation` (the tool's id of the conversation) |

### `aims history [search]`

Inside Codex, type `!aims history` to list recent saved conversations in the current folder. Copy a displayed `/resume <id>` into the same chat to open it. When profiles share history this includes their local conversations, even if Codex’s built-in `/resume` picker filters by account. Codex applies its normal permissions when opening a conversation. Use `!aims history meeting` to search by title.

### `aims usage [provider]`

See usage windows and reported reset times for Claude, Codex, Antigravity, Kiro, Grok and OpenCode. Columns line up across all of them, and on a narrow terminal the windows wrap under each other. Each account or provider says when it was last checked; **refresh due** means the reading is older than the [refresh interval](../usage-data#provider-data-and-resets). For Antigravity, the models that share a group's limits are listed below it.

aims queries `grok usage --json`, OpenCode's server, Antigravity's `agy usage` (1.5.22 or newer) and the service behind Kiro's `/usage` using Kiro's existing login. Filter by `claude`, `codex`, `kiro`, `grok`, `grok@<profile>`, `agy`, `opencode` or `opencode@<profile>`. With [Grok or OpenCode accounts](#grok-and-opencode-accounts), each account has its own rows, with that account's own `error`, and the row's `profile` names it: a Grok row is `<profile>`, an OpenCode row `<profile>/<row>`. Without them the output is unchanged.

Scheduled resets, banked reset inventory and user reminders are separate. Banked reset counts come from Codex's account API when available; detail lists can be absent or capped. aims never redeems or buys a reset. A reset time in the past means the reading needs refreshing, not that usage is now zero. Failed refreshes retain the previous numbers **and their original observation time**.

| Flag | |
| --- | --- |
| `--live` | Ask the providers first. Free for Codex and the other tools; costs a few tokens for Claude Code. |
| `--refresh` | Refresh quotas without a model prompt or clearing manual routing/login marks. Claude reads its profile's existing OAuth usage access without renewing or rewriting credentials; expired/rejected access retains the old measurement and asks you to use that account in Claude Code, then retry. Mutually exclusive with `--live`. |
| `--json` | Versioned usage snapshot: accounts/groups, windows, reset timestamps, banked resets, freshness, errors and custom reminders. Omits credential fields, account email, tenant and profile paths. Reads caches without provider/keychain calls unless refreshing. |
| `--history` | With `--json`, add each window's usage over the last 14 days. See [Usage history](../usage-data#usage-history). |

`aims usage reset add <provider> <row-id> --at <RFC3339> --label <text>` adds a custom reminder. Take the row ID from `aims usage --json`; `--at` must include a timezone. `aims usage reset remove <id>` removes it. Both accept `--json` to return the updated snapshot. The reminders live in `AIMS_HOME/usage-reminders.json`, separately from provider data, credentials and session history. Malformed or newer reminder formats are left unchanged.

For the optional native menu bar, Edge Dock and pinned overview, see [Aims Usage for macOS](../macos-usage).

### `aims app` (macOS only)

Run `aims app` to open the optional menu bar and Edge Dock. On first use in a terminal, it offers to install and open Aims Usage. `aims app install` installs it in `~/Applications`. The installer uses the reviewed archive from the tap when published. It reports when the package is unavailable. Explicit source builds require Swift 6.2.0 or newer. Select the source explicitly with `--build` or install an existing bundle with `--from '/path/to/Aims Usage.app'`. `aims app update` replaces an older app with the latest release, moves the old copy to the Trash and reopens the app if it was running. Other commands in a terminal do this in the background when the app is older than aims (see [Upgrade](../installation#upgrade); `AIMS_NO_APP_UPDATE=1` turns it off). `aims app status --json` reports the detected paths. `aims app link-cli` can expose the bundled CLI in `~/.local/bin` when no CLI is on PATH. Add that directory to PATH if needed.

The TUI's **m** shortcut and `init --app` / `setup --app` lead to this installation. App controls and optional informational doctor checks are absent on Linux and Windows. `doctor --fix` never installs it.

### `aims use [tool] <profile>`

Makes a profile the account new sessions start on in this project, and puts it first in the project's failover order. A project is the git repository you are in, or the folder itself outside one; its order is kept in `~/.aims/config.json`, never in the project. aims says what changed and what other folders use. Without a tool, every tool that has a profile with that name switches. For a profile [on hold](#aims-hold-tool-profile), aims warns that only explicit starts use it.

| Flag | |
| --- | --- |
| `--global` | Change every folder without an order of its own instead. aims names the projects that keep theirs. |

### `aims claude [args]`, `aims codex [args]`

Run the tool as the active account (or the next usable one). All arguments go to the tool. `aims claude@work` and `aims codex@work` pick the account.

Without `@profile`, an interactive session is watched and moves to the next usable account by itself when its account hits a limit or its login dies; see [In an interactive session](../failover#in-an-interactive-session).

### `aims grok [args]`

Run `grok` as the active [Grok account](#grok-and-opencode-accounts), or the first usable one in order when it is limited, logged out or on hold; aims says which. With none usable it starts on the active one and warns. Limits come from the last reading, read again first (at most 5 seconds) when it is missing or at least 2 minutes old. All arguments go to `grok`. `aims grok@work` pins the account. A running Grok session never changes account. Without Grok profiles it is plain `grok`.

### `aims run <tool>[@profile] [args]`

The same as the lines above, spelled out.

### `aims env [tool] [profile]`

Prints the exports that pin the current terminal to a profile. Use with `eval "$(aims env work)"`.

| Flag | |
| --- | --- |
| `--reset` | Unpin |
| `--shell` | `bash`, `zsh`, `fish` or `powershell` (default: detected) |

### `aims exec [--claude profile] [--codex profile] -- <program> [args...]`

Starts another application with the preferred CLI accounts in this project. Explicit flags pin them. The child receives aims' home, database and memory routing, without the enclosing session's move hooks or CLI session identifiers. Its arguments and exit code pass through. `--dry-run` prints the selected tools and profile names without running it. No config, links, logins or account order are changed by aims. The application owns its session lifecycle and may override the inherited environment. See [Other coding apps](../other-apps).

`--launchers` puts installed aims launchers first on this child's PATH only. Run `aims bridge install` first. Bundled SDK runtimes and explicit executable overrides are preserved.

## Accounts

### `aims add [tool] [profile]`

Adds a profile without logging in. Without a profile, aims asks for the tool, a name and what it shares, and offers to log it in.

| Flag | |
| --- | --- |
| `--existing` | Adopt the login already in the tool's own folder |
| `--share` | `all`, `settings` or `none` |
| `--dir` | Use this folder instead of `~/.aims/profiles/<tool>/<profile>`. It must not overlap your home folder, `~/.aims`, the tool's folder or another profile. |
| `--login` | Log in right away |

### `aims failover [tool]`

Marks the account you used last as limited. New sessions use the next usable account until the mark lifts, then return to the active one.

Without a tool, aims uses the only tool with a second account, or asks. On a terminal it also asks which account hit its limit (starting on the one used last) and what happened, then offers to continue your last conversation on the next account.

| Flag | |
| --- | --- |
| `--from` | The profile to mark (default: the one used last) |
| `--to` | Make this profile first in this project instead, as `aims use` would |
| `--global` | With `--to`: first in every folder without an order of its own |
| `--minutes` | How long the mark lasts when the reset time is unknown |
| `--reason` | `limit` (default) or `login`. A login mark lasts until `aims login`. |
| `--resume` | Continue the last conversation on the new account |

Run inside a session that [moves by itself](../failover#in-an-interactive-session), it also moves that session's conversation to the next account.

### `aims failover threshold [tool profile]`

Sets the usage at which an account counts as near its limit, per window: `--5h` for the five-hour window and every other window but the weekly one, `--7d` for the weekly one. Without an account it sets the global values (`failover.threshold` and `failover.weeklyThreshold`); with one, that account's own, which it keeps when the global ones change. Without flags it prints the thresholds in effect: the global ones and every account that has its own. See [Thresholds](../failover#thresholds).

| Flag | |
| --- | --- |
| `--5h` | Percentage, 1 to 100, for the five-hour window and every non-weekly one |
| `--7d` | Percentage, 1 to 100, for the weekly window |
| `--reset` | Drop the account's own thresholds so it follows the global ones; without an account, back to 95% for every window |
| `--json` | Without an account or other flags: print the global thresholds, `{"5h": 95, "7d": 98}` |

### `aims failover strategy [tool] [order|reset-first]`

Sets how a tool picks among its usable accounts, for new sessions and for a session that hits a limit: `order` (the default) takes the active account, then the order; `reset-first` takes the one whose weekly window resets soonest, then the five-hour one, then the order, and leaves a running conversation where it is until that account is about to run out. Without a value it prints each tool's strategy, or the named tool's. `--json` prints them as `{"claude": "order", "codex": "reset-first"}`. See [Strategy](../failover#strategy).

### `aims failover tools [tool]...`

Sets the tools a conversation goes on in when every account of its own is limited, in the order aims tries them: `claude`, `codex`, `agy`, `grok`, `kiro`, `opencode`. Without a tool it prints them and says of each tool whether it could take a conversation now, or why not. By default there are none, and a conversation waits for the first reset. The next tool, and so its provider, reads what the conversation was about: see [Go on in another tool](../failover#go-on-in-another-tool).

| Flag | |
| --- | --- |
| `--off` | Wait for the reset again |
| `--cached` | Go by the last usage readings, without asking the providers |
| `--json` | `{"tools": ["codex"], "states": [...]}`; each state has the tool's `id` and `title`, the `account` it would use, `installed`, `usable` and `why` not |

### `aims move [profile | tool | [session] folder]`

Moves a conversation to another account, to [another tool](#move-to-another-tool) or to [another folder](#move-to-another-folder).

Run inside a session started with `aims claude` or `aims codex` (no `@profile`), for example as `!aims move work` in Claude Code. aims restarts the session on that account and resumes the conversation: right away when the session is idle, once the current turn ends otherwise. The conversation then stays there while that account works, instead of going back to the first one. Without a profile, the next usable account takes it. The model can do the same with the `aims_move` MCP tool.

From anywhere else, `aims move --session <pid> [profile]` moves the session `aims sessions` lists with that pid. It works for sessions aims moves only (not `pinned` or `auto off` ones), runs the same checks (the account exists, shares the conversation's history and can be used now), and restarts the tool once it is idle: text typed into it but not sent yet is lost.

#### Move to another tool

```bash
aims move codex                       # the session this runs in
aims move codex@work                  # on that account, where it then stays
aims move --session 4242 grok         # from anywhere else
```

The conversation goes on in Claude Code (`claude`), Codex (`codex`), Antigravity (`agy`), Grok (`grok`), Kiro (`kiro`) or OpenCode (`opencode`), also when no account is limited. aims writes down what was said and done, starts the tool in the same folder and has it read that, so all of it goes to that tool's provider. If the last turn was finished, the tool says where things stand and waits for you; otherwise it goes on. `aims move claude` from there takes it back to where it was, with what happened since. What goes along and what does not is in [Go on in another tool](../failover#go-on-in-another-tool).

aims refuses a tool that cannot take the conversation now and says why. If a profile has the name of a tool, `aims move` goes to the profile.

#### Move to another folder

A conversation that began in the wrong project, or that belongs in another one now, goes on there:

```bash
aims move ../web                                       # the session this runs in
aims move 4242 ../web                                  # an open one, by its pid in aims sessions
aims move 7c9e6679-7425-40de-944b-e07fc1f90ae7 ../web  # a closed one, by its id
```

Write the folder with a slash or a dot (`./web`), so it is not read as a profile or a tool. Before anything changes, aims lists what the conversation no longer loads and what it loads there: instructions (`CLAUDE.md`, `AGENTS.md`), project settings, MCP servers and Claude Code's memory notes. It also says what to expect, such as a folder the tool will ask you to trust.

- **Open session.** It has to be one aims moves. It restarts in the new folder on the same account: right away when idle, once the current turn ends otherwise. When a limit ends that turn, it goes to the next account and the new folder in one restart. Text typed into it but not sent yet is lost.
- **Closed conversation.** aims opens it in the new folder. Outside a terminal, and with `--json`, it prints the command that does.
- **Next to `/cd`.** Claude Code and Codex can change the folder of an idle session themselves, with `/cd`. aims shows first what that changes, copies memory notes, and also moves closed conversations and sessions you are not in.
- **One conversation.** It keeps its id, so its history and [token usage](../analytics) stay one entry. Grouped by project, tokens count for the folder they were used in.
- **What the model sees.** Everything said so far stays in the conversation, including what it read from the old project. The new folder's instructions apply from the next message on.
- **Memory notes.** Claude Code keeps its memory notes per project. aims names the ones the new project does not have and copies those you pick. The old project keeps them, and a note that already exists is never overwritten.

Background shells and other things that live only in the session end with the restart. A Claude Code session in a worktree (`-w`) or tmux (`--tmux`) is not one aims moves. One you send to the background (`/background`) stays on its account; stop it with `claude stop` before you move the conversation.

| Flag | |
| --- | --- |
| `--session` | The pid of the session to move; for a folder, it can also come before the folder |
| `--check` | With a folder: show what the move changes and stop there |
| `--notes` | With a folder: memory notes to copy (names separated by commas, or `all`) |
| `-y`, `--yes` | With a folder: do not ask |
| `--json` | With a folder: print JSON, and do not open a closed conversation. `schemaVersion` is 1; `drops` and `loads` list what changes (`kind`, `path`, `name`), `warnings` what to expect, `memory` the notes the new project does not have, `resume` the command that opens the conversation there, and `moved` whether it was moved or its session was asked to. |

### `aims clear [tool] [profile]`

Removes limit and login marks. Without arguments, aims lists the marked accounts, all picked, and clears the ones you keep picked. A script names the account, or passes `--all` to clear every mark. It does not release a hold.

### `aims hold <tool> <profile>`

Takes an account out of rotation without logging it out: aims never picks it on its own, for a new session, a repeated headless run, a supervised move or as the account that resets first. If it is the active account, new sessions use the next usable one. `aims <tool>@<profile>` still starts on it. The hold has no end date and is kept in `~/.aims/config.json`; logins, history and marks are untouched. A profile that does not exist is an error that lists the tool's profiles. Holding the last account not on hold is allowed, with a warning that new sessions then need `@profile`. See [Holding an account](../failover#holding-an-account).

| Flag | |
| --- | --- |
| `--off` | Release the hold |

### `aims order [tool] [profile]...`

Sets which account comes first and which stand in for it. The first becomes the active account; while it is limited or logged out, new sessions use the next usable one, in this order. `aims order claude personal work` means "personal, and work when personal is out".

Every argument is optional. Without a tool, every tool that has the named profiles changes (`aims order personal work`). Without profiles, aims asks which tool (or both, when they have the same accounts), and which account comes first, shows the order and saves it once you confirm. What happens at a limit is fixed; see [What aims does](../failover#what-aims-does).

Like `aims use`, it sets the order of this project (the git repository, or the folder outside one). Profiles it does not name follow, in the order of every other folder.

| Flag | |
| --- | --- |
| `--global` | Set the order of every folder without one of its own |
| `--reset` | Drop this project's own order, so it follows the order of every folder again |

### `aims logout [tool] [profile]`

Runs the tool's logout for the profile. Without a profile, aims asks which logged-in account, then checks first (No is the default).

### `aims rm [tool] [profile]`

Forgets a profile. Alias: `aims remove`. Without a profile, aims asks which account and what should happen to it: keep it (the default), forget it, or log it out and delete its folder.

| Flag | |
| --- | --- |
| `--purge` | Also log it out and delete its folder. Anything shared that was written there moves to the hub first; shared history and settings are never deleted. aims only deletes folders it created, and none that holds a git worktree: Codex, Grok and OpenCode keep the ones they make (`--worktree`) beside the login, and work that is not committed exists only there. A Codex account's folder stays with only its links to the shared conversations: Codex opens the ones that account began through them. |
| `--force` | Purge even if some shared entries could not be moved or git worktrees are in the folder; does not bypass a failed logout |
| `-y`, `--yes` | Do not ask |

### Grok and OpenCode accounts

`aims add`, `login`, `logout`, `rm`, `use` and `hold` also take `grok <profile>`. Each Grok profile is its own `GROK_HOME` in `~/.aims/profiles/grok/<profile>`, kept in `~/.aims/meter-profiles.json`; nothing is shared between them. aims reads each account's usage with `grok usage --json` in that home, without `XAI_API_KEY`, `GROK_CODE_XAI_API_KEY`, `GROK_AUTH` or `GROK_AUTH_PATH`, so a logged-out profile never falls back to a key. [`aims grok`](#aims-grok-args) starts Grok on a profile.

- `aims add grok personal --existing` adopts the login in `~/.grok` (or `$GROK_HOME`). Its usage row, history and reminders move from `credits` to `personal`. Until a profile adopts it, aims keeps showing that login as before.
- `aims login grok work [-- --device-auth]` runs `grok login` in the profile's home, creating the profile first. aims then names the account from the e-mail in the home's `auth.json` and warns when another profile is logged in to the same account (`sameAs` in `aims status grok --json`).
- `aims logout grok work` runs `grok logout` there; `aims rm grok work --purge --yes` logs out and deletes the folder. An adopted login is only ever forgotten.
- `aims use grok work` makes it the active Grok account; `aims hold grok work [--off]` takes it out of automatic choices.

OpenCode profiles work the same way, with `opencode <profile>`. Each is its own store in `~/.aims/profiles/opencode/<profile>`: `XDG_DATA_HOME` (the login) and `XDG_STATE_HOME` (the background service) move together, `XDG_CONFIG_HOME` stays shared, and `OPENCODE_DB` and `OPENCODE_API_KEY` are left out. aims logs a profile in and out with `opencode --standalone auth login|logout opencode` and reads it with `opencode --standalone api GET /api/experimental/usage/limits`, on a private server that exits with the command, so it never reaches your own OpenCode service or leaves one running. `aims add opencode personal --existing` adopts the store in `~/.local/share/opencode` (or `$XDG_DATA_HOME/opencode`) and keeps using your service; its rows move below `personal/`. OpenCode keeps the account's e-mail only beside its tokens, so aims names an account by the Console workspace its usage reports (`sameAs` when two profiles read the same workspace).

Kiro and Antigravity keep one login, and aims says so.

Purge records its intent before logging out or deleting files. The native tool must complete logout even if the folder is already missing, because a keychain/keyring login can outlive it. A completed logout is checkpointed; an interrupted purge can then resume without running logout again. Pending profiles cannot start new work or renew their login. Run `aims doctor --check` to see the explicit retry command, then repeat `aims rm <tool> <profile> --purge`. Doctor repair keeps these files and never completes a destructive purge automatically. Removing without `--purge` forgets the label and keeps remaining files; it cannot restore a login already revoked by an earlier purge attempt.

## Integrations

### `aims bridge`

Read-only comparison of the current process' CLI homes, aims profiles and actual transcript link targets. It never invokes a provider, reads credentials, repairs links or changes setup. `--json` prints routing metadata without secrets.

### `aims bridge install`, `aims bridge uninstall`

Create or remove dedicated executable links under `~/.aims/bridge/bin` (or `$AIMS_HOME/bridge/bin`). Clients that accept one executable path can use these for their CLI/SDK connection. Original CLIs, global PATH, app settings, logins and conversations stay. Changed launchers and unrelated files are never overwritten or deleted. Installation requires a persistent aims binary, not `go run`.

### `aims bridge commands`

Print generic CLI, app-server and ACP integration commands. `--json` returns a versioned catalog of executable paths, argument arrays and environment maps, and an SDK executable path after launcher installation. No arbitrary profile environment or credentials are exported. Use it to configure custom agents in editors without depending on an app-specific exporter.

### `aims bridge run <tool>[@profile] [--] [args...]`

Start a native CLI with the preferred or explicit account. stdin, stdout, stderr and arguments pass through without analysis, buffering, retries or authentication probes. Only the named tool is routed; files and sharing modes are not migrated. The native process replaces aims on Unix, and Windows uses attached streams. The client owns active sessions and account switching.

### `aims bridge acp <tool>[@profile] [--] [args...]`

Start an installed upstream `claude-agent-acp` or `codex-acp` with the selected aims account environment. The adapter keeps its bundled native runtime and explicit executable overrides. On Windows, standard npm command shims run through their recorded Node entrypoint or native executable, with arguments passed directly. Custom batch scripts require an explicit native/runtime command (for example `aims exec -- node <adapter-entrypoint>`). No protocol translation, adapter downloads or preview upgrades happen in aims. See [ACP clients](../other-apps#acp-clients).

### `aims bridge t3 [tool@profile]`

Shows the native binary, home and instance for each aims profile. A selector such as `claude@work` limits the preview or export to one account. Existing providers, defaults and unknown settings are retained; managed T3 logins remain separate. Use T3's import flow to add available CLI conversations to its own thread list.

| Flag | |
| --- | --- |
| `--settings` | Read another T3 server settings file instead of `$T3CODE_HOME/userdata/settings.json` or `~/.t3/userdata/settings.json` |
| `--check` | Inspect local plugin sharing, Claude user MCP registration differences and Codex MCP startup requirements. |
| `--json` | Print the profile mapping, new connections and diagnostics. |
| `--output` | Write merged settings to a **new**, private export file. Refuses existing paths, symlinks and live settings. |

Close T3 before installing a reviewed export, generate it from the latest settings and retain a backup. The exporter does not modify running apps, copy credentials or change sharing modes. See [T3 Code setup](../other-apps#t3-code) for activation, keychain identity and import limits.

### `aims setup`

Connects aims to the tools. On a terminal without flags it lists what aims can add (MCP server and skill, status line, shell integration, login keepalive, Codex hooks on restarts), one line each on what it does, with what is set up now selected; it adds or removes what you change. Flags do the same in a script. See [AI integration](../ai-integration).

When a new version of aims can add something you were never asked about, the next command you run says so once, and `aims setup` is where you choose.

| Flag | |
| --- | --- |
| `--all` | Skill, MCP server, status line, shell integration and keepalive |
| `--no-skill`, `--no-mcp` | Skip one |
| `--refresh` | Refresh existing managed skills and Codex MCP settings locally. May be combined with `--tools`. |
| `--statusline` | Show the account and plan usage in Claude Code's status line |
| `--shell [name]` | Add the shell integration to your shell's startup file |
| `--keepalive` | Renew logins in the background; see [`aims keepalive`](#aims-keepalive-onoff) |
| `--trust-hooks` | Run Codex's hooks without its review when aims restarts a session; see [Failover](../failover#codex-hooks) |
| `--tools` | Only these tools |

### `aims sync [tool]`

Reconciles shared links for every profile (each launch does this for the profile it starts) and shares Claude Code MCP servers and project trust between your accounts. It keeps conflicting versions and returns a failure when an entry still needs attention. Close affected tools before reconciling independent content. Open databases, recovery sidecars, unrelated symlinks and independent data databases are kept. For conservative migration repairs, start with `aims doctor --check`, then `aims doctor --fix`.

### `aims shell-init [shell]`

Prints the shell integration: `claude` and `codex` functions and completion for aims.

### `aims mcp`

The MCP server. Claude Code and Codex start it; you do not run it yourself.

## Maintenance

### `aims doctor`

Read-only checks of shared folders, account routing, existing bridge launchers, installed skills and MCP settings. The default check may run installed CLIs for version information. Login inspection and repairs are opt-in. Warnings and failures return exit code `1`.

| Flag | Behavior |
| --- | --- |
| `--check` | Explicit spelling of the default read-only check |
| `--handoff` | Compare each direction between profiles in the current project. Checks shared history, MCP settings and trust locally. Add `--logins` to inspect local sign-ins or `--json` for automation. Cannot be combined with `--fix`. |
| `--json` | Versioned report (`schemaVersion: "1.0.0"`) with `checks` and `repairs`; no credential values |
| `--fix` | Create missing links, apply explicit sharing-policy changes and repair an existing owned launcher installation; keep independent settings, histories and data databases |
| `--logins` | Inspect local login status and provider versions, account sharing and MCP secret warnings; may invoke installed CLIs, read login files/keychain and update aims' cached account details |

The JSON report includes a `<provider>/profiles` check with a `profileNames` array for each provider that supports named profiles. An empty array means no profiles are configured. An unreadable meter profile store is reported as a failed check. An installed provider that manages its own sign-in may have an `<provider>/account` check with the native executable and sign-in arguments.

`--fix --json` reports attempted repairs and then checks the resulting state. Repeating a successful fix makes no further changes. Use `--logins` with `--json` to include login checks in the report.

Fix never forces an open database to move. Verified-unused index/log copies and their SQLite sidecars are archived together in a private `.aims-recovery-*` folder in the profile. The report gives the recovery path. A missing open-file inspection capability leaves them in place. Independent content requires an explicit `aims sync` after closing affected tools; two independent data databases require deliberate SQLite reconciliation. Existing symlinks managed by other tools remain untouched. See [Troubleshooting](../troubleshooting).

### `aims keepalive [on|off]`

Renews every login whose access token has run out or is within 10 minutes of it, through the tool itself. A fresh login costs nothing. Codex renews without a request to the model; Claude Code gets a one-word prompt to its smallest model, the same check as `aims usage --live`.

`on` runs it every hour in the background (launchd, a systemd user timer or the Windows Task Scheduler); `off` removes that. See [Keeping logins alive](../failover#keeping-logins-alive).

### `aims clean`

Takes aims out of your tools (skill, MCP server, status line, shell line, keepalive) and forgets its settings and marks, and the [briefs](../failover#go-on-in-another-tool) it wrote for other tools. Every login and account folder stays, so `aims init` brings them back without logging in again. If an integration cannot be removed, configuration and marks are retained for retry. Recovery copies and user additions stay. Alias: `aims uninstall`. `-y` skips the question.

### `aims wipe`

Logs out every account aims created and deletes its folder, then cleans. Anything shared that was written in a folder moves to `~/.claude` or `~/.codex` first. Your conversations, sessions, skills, settings and main logins are never touched, and custom `--dir` folders are forgotten, not deleted. The folder of a Codex account stays with only its links to the shared conversations, which Codex needs to open the ones that account began. Recovery copies are retained, so the aims home can remain after wipe even though its account configuration and profile folders have been removed.

If a native logout fails or its executable is unavailable, wipe stops with that profile and its registration retained. `--force` does not bypass logout; earlier completed removals remain completed.

| Flag | |
| --- | --- |
| `-y`, `--yes` | Do not ask |
| `--force` | Delete a folder even if something in it is not shared, or a git worktree is in it |

### `aims upgrade`

Upgrades aims with the tool that installed it, then replaces an Aims Usage older than the latest release, or older than this aims when the release lookup fails. It runs in the foreground even after a background app update. You can also use `aims update`. The CLI on PATH runs `aims setup --refresh` after a successful update or when already current. `--check` skips maintenance and only previews the upgrade.

### `aims completion <shell>`

Prints the completion script for `bash`, `zsh`, `fish` or `powershell`.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | An error, or `doctor` found problems |
| `2` | A command-line mistake, or an unknown profile |
| `130` | Cancelled with Ctrl+C |
| other | `aims claude` and `aims codex` exit with the tool's own code |


## Local token analytics

Use `aims tokens enable` to opt in. `aims tokens today`, `aims tokens week` and `aims tokens month` select common ranges. Combine `--days 30`, `--group provider|model|account|project|session|app`, `--provider codex` and `--json` for reports. `--session <conversation id>` reports one conversation and the agents it started. See [Local analytics](../analytics) for budgets, privacy and removal.
