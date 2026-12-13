<p align="center">
  <img src="assets/logo.svg" width="80" height="80" alt="aims">
</p>

<h1 align="center">aims</h1>

<p align="center">
  AI Account &amp; Usage Manager<br>
  Several Claude Code and Codex accounts on one machine.<br>
  Resume a session on another account at a limit when both accounts share history.
</p>

<p align="center">
  <a href="https://github.com/doguyilmaz/aims/releases/latest"><img src="https://img.shields.io/github/v/release/doguyilmaz/aims" alt="Latest release"></a>
  <a href="https://github.com/doguyilmaz/aims/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/doguyilmaz/aims/ci.yml?branch=main&label=CI" alt="CI status"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/doguyilmaz/aims" alt="MIT license"></a>
</p>

<p align="center">
  <a href="https://aims.doguyilmaz.com">Docs</a> ·
  <a href="https://aims.doguyilmaz.com/installation">Install</a> ·
  <a href="#skill-mcp-and-plugins">Skill, MCP &amp; plugins</a> ·
  <a href="https://aims.doguyilmaz.com/macos-usage">macOS app</a>
</p>

<p align="center"><sub>Accounts and failover: Claude Code · Codex. Usage: also Antigravity · Kiro · Grok · OpenCode.</sub></p>

## What it does

- **Sessions keep going.** At a limit, a supervised Claude Code or Codex session continues on the next account and returns once the first one recovers. With shared history, the conversation picks up where it left off.
- **Separate logins.** Each account logs in once, into its own folder. Share history and settings, or keep them private.
- **Your thresholds.** Switch before a window is full: `aims failover threshold --5h 90 --7d 98`, or per account with `aims failover threshold claude work --7d 80` (95% by default).
- **Pin or hold.** `aims claude@work` keeps one session on work. `aims hold claude work` keeps an account out of automatic choices; starting it by name still works.
- **Inside the tools.** `aims setup` adds a skill and an MCP server so Claude Code and Codex can check and switch accounts themselves, with an optional Claude Code status line. Both tools also offer [client-managed plugins](docs/content/ai-integration.md#optional-plugins).
- **Logins that last.** `aims keepalive on` renews logins hourly before an unused account loses them.
- **Editors and SDKs.** `aims bridge install` creates dedicated CLI launchers so other coding apps run on your aims accounts; `aims bridge` shows what they share.
- **See your limits.** `aims usage` shows quotas, reset times and banked resets, in the terminal, the macOS menu bar and the Edge Dock.

## Get started

On macOS:

```sh
brew install --cask doguyilmaz/tap/aims
aims init
claude                     # or codex
```

The setup connects your accounts and offers shell integration. Without it, use `aims claude` or `aims codex`.

[Linux, Windows, npm and Go installation →](https://aims.doguyilmaz.com/installation)

```sh
aims                       # interactive dashboard
aims usage                 # quotas and resets
aims failover threshold    # thresholds in effect
aims doctor --check        # inspect setup and recovery needs
```

## Skill, MCP and plugins

Already selected the **MCP server and skill** in `aims init`? Restart the client and you're ready. Otherwise, [install the CLI](https://aims.doguyilmaz.com/installation) first and **choose one method per client**.

**Recommended for multiple accounts** — Run `aims setup` in a terminal and select the option to let the tools check and switch accounts. For a single client, pick one command below.

| Client | Install the skill and local MCP server |
| --- | --- |
| Claude Code | `aims setup --tools claude` |
| Codex | `aims setup --tools codex` |

The CLI includes the server. You can run `aims mcp` over stdio without a checkout or a skill. For MCP alone use `aims setup --tools codex --no-skill` (or replace `codex` with `claude`). Run `aims update` to upgrade and refresh existing integrations, or `aims setup --refresh` for local maintenance only.

Restart the client and run `aims doctor --check` to inspect the configuration. The [skill](skills/aims/SKILL.md) explains when to use the tools. The [MCP server](docs/content/ai-integration.md#mcp-server) lets the client check account status, switch profiles and run tasks that can consume quota.

<details>
<summary>Install through the Claude Code or Codex plugin manager instead</summary>

Both plugins include the skill and an MCP configuration that starts the installed CLI. The client must be able to find `aims` on its PATH. Skip these steps if you already use the setup method above. Run the commands for your client in a terminal.

### Claude Code

```sh
claude plugin marketplace add doguyilmaz/aims
claude plugin install aims@aims
claude plugin list
```

### Codex

```sh
codex plugin marketplace add doguyilmaz/aims
codex plugin add aims@aims
codex plugin list --marketplace aims
```

Restart the client and verify that only one aims server is enabled. [Local checkout, verification and removal](docs/content/ai-integration.md#optional-plugins)

</details>

## Aims Usage for macOS

Run `aims app` to install or open the signed app. The menu bar shows quotas and reset times. Hover over a provider in the Edge Dock for details, click to pin the panel or right-click to choose an account and usage window.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/static/images/aims-usage-hover-dark.png">
    <img src="docs/static/images/aims-usage-hover.png" width="400" alt="Pinned Claude panel with two sample accounts and 14 days of token usage">
  </picture>
</p>

Choose one of ten layouts in **Settings → Edge Dock → Appearance**. Ribbon, shown below, can float anywhere on the display. Dock selections leave your CLI login unchanged.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/static/images/dock-layouts/ribbon-dark.png">
    <img src="docs/static/images/dock-layouts/ribbon.png" width="640" alt="Ribbon layout showing six sample provider percentages">
  </picture>
</p>

[Compare all ten layouts](https://aims.doguyilmaz.com/macos-usage/#choose-an-edge-dock-layout) · [Menu bar overview and Dock options](https://aims.doguyilmaz.com/macos-usage/#menu-bar-and-provider-details)

## Local analytics

Open **Settings → Analytics** or run `aims tokens enable` to opt in. Explore daily tokens, account capacity and budgets with `aims tokens --days 30 --group model`. [Local analytics](docs/content/analytics.md) explains ownership, coverage and removal.

## FAQ

**How do I switch accounts in Claude Code?** Not with `/logout`: it ends that profile's login for good. Use `aims login` to add or replace an account, and let aims pick or pin one.

**Is this allowed?** aims means **AI multi-session**. It runs your own accounts through the official tools; it does not pool or resell access. Keep each account within its provider’s terms. Unaffiliated with the providers.

## Go further

[Quick start](https://aims.doguyilmaz.com/quick-start) ·
[Failover](https://aims.doguyilmaz.com/failover) ·
[Sharing](https://aims.doguyilmaz.com/sharing) ·
[Editors and SDKs](https://aims.doguyilmaz.com/other-apps) ·
[Recovery](https://aims.doguyilmaz.com/troubleshooting) ·
[Commands](https://aims.doguyilmaz.com/commands)

For contributors: [how it works](https://aims.doguyilmaz.com/how-it-works), [macOS development](macos/AimsUsage/README.md) and [releases](docs/macos-release.md). License: [MIT](LICENSE).
