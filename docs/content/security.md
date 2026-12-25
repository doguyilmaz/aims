---
title: Security and privacy
weight: 14
aliases: ["/docs/security/"]
---

Use Aims only with accounts you control, within each provider’s terms. Each account keeps its own login and limits.


## Logins

- **Never copied.** Each account logs in once, with the tool's own login, into its own folder. Claude Code and Codex rotate refresh tokens, so a copied login would also log the original out; aims refuses to do it and the skill tells the model not to.
- **Read locally when needed.** Account inspection reads local login files and, for Claude Code on macOS, its keychain entry to identify login state and plan. Live checks run through the native CLIs: Codex's app-server account API and a one-word Claude Code prompt. Credential contents are not printed by bridge inspection or the default doctor check, and login files are never copied between profiles.
- **Removed through the tool.** `aims rm --purge` requires the tool's own logout before deleting the folder. If logout fails or the executable is unavailable, registration and remaining files stay for retry, including when the folder is already missing but a keychain/keyring entry may remain.
- **Kept apart.** Variables that would override a profile's login (such as `ANTHROPIC_API_KEY`, `ANTHROPIC_PROFILE`, `CLAUDE_CODE_OAUTH_TOKEN` and `CODEX_API_KEY`) are removed from the tool's environment, and aims tells you when it does, unless the profile sets them itself.

## Network

Local token analytics reads files on this computer. It does not send transcripts to a server. Live quota and account checks can contact providers, even when token analytics is off.

| Destination | When | Data sent |
| --- | --- | --- |
| Anthropic (`api.anthropic.com`) | Claude OAuth usage and profile checks | Aims sends the login's bearer token directly to the usage or profile endpoint, with client headers. No prompt is needed for these requests. |
| AWS (`q.<region>.amazonaws.com` or `codewhisperer.us-east-1.amazonaws.com`), and Kiro (`management.<region>.kiro.dev`) when that AWS host is gone | Kiro usage checks for supported logins | Aims sends the bearer token and profile ARN to GetUsageLimits. |
| Provider services through the installed CLIs | Live usage, login, identity and session operations | Each CLI uses its own account and service configuration. See [provider sources and refresh intervals](../usage-data). |
| Anthropic through Claude Code | `aims status --live` and other explicit model-access checks | A short test prompt can consume usage. Ordinary quota refreshes use the usage endpoint. |
| Provider services during keepalive | When enabled, for expired or nearly expired logins | The tool may renew credentials. Claude renewal can involve a short model prompt. |
| npm registry and Homebrew formula API | Provider version checks | Package or cask name and standard HTTPS request metadata. |
| GitHub releases, raw GitHub files, the Sparkle feed and package registries | Release checks, installation and upgrades | Release, platform and package requests. Script upgrades fetch the installer from the selected release tag. Set `AIMS_NO_UPDATE_CHECK=1` to disable terminal background release checks. The app has separate update settings. |

Aims has no central collection service. The tools send prompts and conversations to the services you configure. A conversation goes to another tool, and so to its provider, only when you ask for it or list that tool in [`failover.tools`](../failover#go-on-in-another-tool), which is empty by default. What aims writes down for that tool stays in `~/.aims/handoffs`, readable by you only, for 30 days. Custom gateways and cloud backends can use a different account from the one shown by a quota check. Doctor reports relevant environment variable names without their values.

## Files

- `~/.aims`, its `config.json` and `state.json`, and the profile folders are created readable by you only. If you put an API key in a profile's `env`, it is stored in `config.json` in plain text, as the tools store their own.
- Writes use a private temporary file and a rename. Existing file access controls are retained, including Unix ACLs/group ownership and Windows DACLs. A file you keep as a symlink (dotfiles) is written through, not replaced.
- Directory adoption preserves Unix ACLs, ownership, group/setgid and Windows DACLs. Copies are populated privately before their final access controls are restored; if aims cannot preserve those controls, it reports a conflict. T3 exports and recovery files are created privately even in a directory with inherited read grants.
- aims deletes only what it created: `--purge` refuses folders outside `~/.aims/profiles` and folders with a git worktree in them, and shared content is moved to the hub before a profile folder goes. When it repairs a link it never overwrites: the other version is kept under a new name.
- A custom profile folder (`--dir`) must be new, empty or a config folder of that tool, and may not overlap your home folder, `~/.aims` or the tool's folder, also through a symlink or a different letter case.

## Sessions and the model

The MCP server lets the model see your account names, the e-mail addresses of your logins and their usage, choose the account for new sessions, request a conversation move in a supervised session, and run a prompt with another account. It exposes no login or raw-credential-reading tool. By default, `aims_run` requests Claude Code's plan mode or Codex's read-only sandbox; aims does not add operating-system isolation. The installed CLI's permission, trust and hook settings enforce those controls, and your MCP client controls call approval. With `write: true`, the run uses the CLI's normal settings. See [AI integration](../ai-integration#mcp-server).

Codex reviews new or changed hooks before they run. aims skips that review only on the restarts it makes itself, and only when you turn on `failover.trustHooks` (`aims setup --trust-hooks`). A folder's own hooks are still reviewed the first time a session comes there; see [Failover](../failover#codex-hooks).

On those restarts, and when a conversation comes from another tool, aims also answers Codex's "Trust this folder?" for that start only, unless the folder has Codex settings of its own; see [Failover](../failover#codex-folder-trust).

If one account must never see another's conversations, give it `share: settings` or `none`. See [What accounts share](../sharing).

## Reporting a problem

Please report security issues privately through [GitHub security advisories](https://github.com/doguyilmaz/aims/security/advisories/new) rather than in a public issue.

Integration changes preserve MCP settings in private, content-addressed files under `~/.aims/recovery/mcp`. Skill updates retain previous text beside the installed skill directory. These recovery copies survive clean; MCP settings can contain inline secrets, so they should remain private. The mechanism never copies `auth.json`, `.credentials.json` or keychain credentials. A failed clean retains aims configuration and account marks for retry.
