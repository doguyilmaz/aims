---
title: AI integration
weight: 7
aliases: ["/docs/ai-integration/"]
---

The skill teaches Claude Code and Codex how to use aims. The local MCP server lets them inspect account status, switch profiles and run tasks on another account. Review tool approvals before allowing a client to change accounts or run a prompt that uses quota.

The server runs locally as `aims mcp` over stdio. No source checkout, background service or separate server download is required. Any MCP client can launch it with command `aims` and argument `mcp`. Use the absolute path to the installed executable if a desktop client has a different PATH. The skill is optional.

## Connect a client

[Install the aims CLI](../installation) and the client first. Choose **one method per client**. If you selected the MCP server and skill during `aims init`, skip installation and restart the client.

**Use aims setup for multiple accounts.** In a terminal, run `aims setup` and select the option to let your tools check and switch accounts. Keep any other integrations you want selected. For both clients, this command installs just the skill and server without the interactive menu.

```sh
aims setup --tools claude,codex
```

| What you need | Run one command |
| --- | --- |
| Claude Code only | `aims setup --tools claude` |
| Codex only | `aims setup --tools codex` |
| Skill only | `aims setup --tools claude,codex --no-mcp` |
| MCP only | `aims setup --tools claude,codex --no-skill` |

The skip flags leave existing installations in place. `--all` also enables shell integration, the Claude Code status line and login keepalive. [Keepalive](../commands#aims-keepalive-onoff) can use quota.

**Prefer a plugin manager?** Skip setup for that client and follow [Optional plugins](#optional-plugins).

## Verify setup

Restart the client after saving any work. Run `aims doctor --check` to inspect aims-managed settings without starting a model session. For a plugin install, use the plugin list commands below. Confirm the client shows the skill and one aims MCP server. If the server cannot start, check that the client can find the CLI. For a GUI with a different PATH, [check the client environment](../other-apps#mcp-startup-after-switching-providers).

## MCP server

`aims mcp` is an [MCP](https://modelcontextprotocol.io) server over stdio. `aims setup` registers it as a user-level server named `aims`: with `claude mcp add` in every Claude Code login (each login keeps its own list), and in the shared `config.toml` for Codex.

Codex starts MCP servers with only a few variables (`HOME`, `PATH` and the like) and stops waiting for a tool after 60 seconds. So the Codex entry also lists the variables aims reads (`env_vars`: the session's account, pins, `AIMS_HOME` and so on) and waits up to an hour (`tool_timeout_sec`). Running `codex mcp add aims` yourself drops both; `aims doctor` notices, and `aims setup` puts them back. Codex may also keep MCP tools out of the model's first view and let it find them when needed; the skill tells it to look for `mcp__aims__*`.

| Tool | What it does |
| --- | --- |
| `aims_status` | Every account with its login, plan usage and marks, and which account this session runs as. `live: true` asks the providers first and can use Claude quota. |
| `aims_usage` | The limits of every provider in `aims usage --json`: Claude Code, Codex, Kiro, Grok, Antigravity and OpenCode, with the age of each reading and the models that share a pool. `provider` picks one. `refresh: true` asks it first, without a model prompt and at most every 2 minutes (Claude: 5). |
| `aims_tokens` | What was used, in tokens and API price, from [local analytics](../analytics): today or the last `days`, by `group` (model, provider, account, project, session or app), or for one conversation with `session`. Reads the logs on this computer and contacts no provider. |
| `aims_switch` | Make a profile the one new sessions start on in this project (the git repository or folder the session runs in), for one tool or every tool that has it; `global` for every folder. |
| `aims_failover` | This account hit its limit or lost its login: mark it, so new sessions use the next one (until it works again). With `to`, that profile comes first in this project (`global`: every folder). Answers with the command that continues the conversation there. |
| `aims_clear` | Remove marks from one profile or all of a tool's profiles. |
| `aims_move` | Move this session's conversation to another account once the current turn ends (only in a session that [moves by itself](../failover#in-an-interactive-session)), or with `tool` to [another tool](../failover#go-on-in-another-tool). |
| `aims_run` | Run a prompt now with another account (`claude -p` or `codex exec`), with the same [retry rules](../failover#during-a-headless-run) as the CLI. Returns the final answer. Read-only unless the call sets `write`. Gives up after 10 minutes, or `timeoutSeconds` (at most an hour). |
| `aims_login_help` | The command a person must run to log a profile in. The model cannot complete a browser login, and does not try. |

A session started with `aims claude` or `aims codex` (no `@profile`) moves on by itself at a limit; the model has nothing to do, and `aims_move` moves it on purpose. In such a session `aims_failover` moves the conversation too. Any other running session cannot change its own login, so the model tells you to restart (`aims claude --continue`) instead of pretending it switched. Each session started through aims carries `AIMS_SESSION_PROFILE` (for example `claude:work`), which `aims_status` reports and `aims_failover` uses as the account to mark.

By default, `aims_run` requests the upstream CLI's restrictive mode: Claude Code's plan mode or Codex's read-only sandbox. These are the installed CLI's permission controls; aims does not add operating-system isolation. With `write: true` the run gets your normal settings, which for a headless Claude Code run still excludes anything that would ask for approval. Review your MCP client's approval settings for this tool, including the `write` argument: aims does not enforce the client's approval policy. A run started this way cannot start another `aims_run`, and when the MCP client disconnects, aims stops any run it started.

Individual MCP request cancellation is also passed to headless workers and live probes. A canceled live-status check stops before probing the next profile and does not replace cached account state with a canceled result. The server remains available for other requests.

Before setup, refresh or removal changes an MCP registration, aims retains a private recovery copy of its settings under `~/.aims/recovery/mcp` (or `$AIMS_HOME/recovery/mcp`). Unchanged contents reuse the same copy. A registration failure names the recovery path; compare it with the current settings before restoring anything, because another tool may have edited them meanwhile. These settings may include inline MCP secrets, so keep recovery files private. Login credential files and keychain entries are not backed up or moved by this mechanism.

## Skill

`aims setup` writes `skills/aims/SKILL.md` into `~/.claude` and `~/.codex` (and into profiles that keep skills private through `share: none` or `exclude`). It teaches the model when to use the MCP tools (a limit error, a dead login, "which account am I on?") and the rules around them: never copy login files, and never move one account's data to another unasked.

Skill updates preserve previous text in a private `.aims-skill-*.bak` beside the installed `aims` skill directory. Externally managed symlinks are left to their owner; uninstall recognizes previously bundled skill versions and keeps edited skills, backups and user additions. Automatic pre-session refresh shares the profile lifecycle lock with setup, logout, purge and clean, so an integration write cannot recreate a home after its removal transaction. `aims doctor --check` diagnoses stale skills and MCP settings without starting a provider session. Use the indicated setup command to update those integrations deliberately.

## Keep integrations current

Run `aims update` from the CLI on PATH. It refreshes existing integrations even when the CLI is current. Use `aims setup --refresh` to do just the local refresh, or `aims setup --refresh --tools codex` to limit it to one client. Neither refresh installs missing entries. Edited skills and custom commands stay in place. Recognized older skills and managed Codex environment and timeout settings are updated. Claude Code launches the updated server through its existing registration. Restart active clients to pick up changes.

Refreshing an existing managed Codex entry works even when Codex is temporarily unavailable. An explicit MCP setup for a named client requires its executable. If detection fails, check PATH or set `AIMS_CODEX_BIN` or `AIMS_CLAUDE_BIN` to the executable path, then rerun setup. Skill-only setup works without either client. If you set `CODEX_HOME` yourself, ensure the directory exists before running native Codex plugin commands.

## Optional plugins

The client manages plugin updates. Each plugin includes a skill and configuration for launching the local MCP server. The client needs `aims` on its PATH. Plugins leave profile creation, login, shell integration and analytics to you. Start a session with `aims claude` or `aims codex` for automatic failover.

Run the commands for your client in a terminal. Skip the first command if you already added the marketplace. Check that `aims@aims` is enabled in the list.

### Claude Code

```sh
claude plugin marketplace add doguyilmaz/aims
claude plugin install aims@aims
claude plugin list
```

Inside Claude Code, the equivalent commands are `/plugin marketplace add doguyilmaz/aims` and `/plugin install aims@aims`. See [Claude Code plugin management](https://code.claude.com/docs/en/plugins/install).

### Codex

```sh
codex plugin marketplace add doguyilmaz/aims
codex plugin add aims@aims
codex plugin list --marketplace aims
```

The Codex package loads the bundled skill and forwards the same session and profile variable names as setup. Its MCP tool timeout is 3,660 seconds. See the [Codex CLI reference](https://learn.chatgpt.com/docs/developer-commands?surface=cli).

### Update a plugin

Run the commands for your client, then restart it.

```sh
claude plugin marketplace update aims
claude plugin update aims@aims
```

```sh
codex plugin marketplace upgrade aims
```

### Local checkout

For either client, replace `doguyilmaz/aims` in the marketplace command with the absolute path to the repository root. Use a checkout containing the client's catalog, `.claude-plugin/marketplace.json` for Claude Code or `.agents/plugins/marketplace.json` for Codex. Restart the client after installation.

### Remove an integration

- **Plugin manager** — Run `claude plugin uninstall aims@aims` or `codex plugin remove aims@aims` in the same client environment used for installation.
- **Aims setup** — Run `aims setup` interactively, deselect the MCP server and skill, and leave the other integrations you want selected. Review the affected clients before confirming.
- **Full cleanup** — [`aims clean`](../commands#aims-clean) also removes other aims integrations and forgets settings and account marks. Reserve it for a full reset.

## Status line

`aims setup --statusline` also installs the skill and server. If a plugin already provides them, use `aims setup --tools claude --no-skill --no-mcp --statusline` instead. This sets aims as Claude Code's [status line](https://code.claude.com/docs/en/statusline) command. It shows the account of the running session and its plan usage in a few characters:

```text
~/src/app main  work ▰▱▱▱▱  11% · 7d 47%
~/src/app main  work ▰▰▰▰▱  82% ↻1h20m · 7d 61%
~/src/app main  work ▰▰▰▰▰  97% ↻54m · 7d 61% → personal
```

The bar is the five-hour window, then the weekly one. Numbers turn yellow at 70% and red at the [threshold](../failover#settings); from 70% on, `↻` says when the window resets. Past the threshold, or when the account is marked as limited, `→` names the account **new** sessions get instead. The running session keeps its account; aims moves a supervised session by itself, and `aims failover claude --resume` continues any other conversation on the next account (see [In an interactive session](../failover#in-an-interactive-session)).

The usage numbers come from Claude Code itself, which passes them to the status line command. aims records them, which is how it knows to skip an account before the limit hits, at no cost.

`retry in 2m` is a saved request-retry cooldown, separate from the displayed plan percentages. `pinned` keeps the session on its selected account; Claude's own "auto mode" describes tool permissions, not aims account switching.

If you already had a status line command, aims keeps it: your line is shown first, followed by aims' part. `aims clean` puts your command back.
