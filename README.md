<p align="center">
  <img src="assets/logo.svg" width="80" height="80" alt="aims">
</p>

<h1 align="center">aims</h1>

<p align="center">
  <strong>AI Account &amp; Usage Manager</strong><br>
  Use work and personal accounts side by side in Claude Code and Codex.<br>
  When you hit a limit, Aims can continue the conversation on another account that shares its history.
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

<p align="center"><sub>Usage tracking also supports Antigravity, Kiro, Grok and OpenCode.</sub></p>

## What it does

- **Choose what to share.** Each account has its own login. Share settings and history, share only settings, or keep everything separate.
- **Switch automatically.** Start with `aims claude` or `aims codex`. Aims can move a shared session to the next available account and return when your first account recovers.
- **Set limits.** The default threshold is 95%. Use `aims failover threshold --5h 90 --7d 98` to change it globally or `aims failover threshold claude work --7d 80` for one account.
- **Stay on one account.** `aims claude@work` pins a session to work. `aims hold claude work` skips work during automatic switching but keeps it available by name.
- **Check usage.** `aims usage` shows quotas, resets and credits. Enable [local analytics](#local-analytics) to see token counts by model, project or account.
- **Connect other apps.** `aims bridge install` creates launchers for editors and SDKs. Run `aims bridge` to check what they share.
- **Renew sign-ins.** `aims keepalive on` checks hourly for expiring logins. Claude renewal can use a small amount of quota.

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

Run `aims setup` to connect both clients. You can also enable the Claude Code status line during setup. To connect just one client, use its command below.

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

Open **Settings → Analytics** or run `aims tokens enable` to opt in. See tokens and their API price by model, account, project or app with `aims tokens --days 30 --group app`, along with account capacity and budgets. An app or orchestrator can [show what one conversation used](docs/content/other-apps.md#show-tokens-and-cost-in-an-app). [Local analytics](docs/content/analytics.md) explains ownership, coverage and removal.

## FAQ

**How do I switch accounts in Claude Code?** Not with `/logout`: it ends that profile's login for good. Use `aims login` to add or replace an account, and let aims pick or pin one.

**Which accounts can I use?** Use accounts you control and follow each provider’s terms. Aims keeps each login and its limits separate. It is unaffiliated with the providers.

## Go further

[Quick start](https://aims.doguyilmaz.com/quick-start) ·
[Failover](https://aims.doguyilmaz.com/failover) ·
[Sharing](https://aims.doguyilmaz.com/sharing) ·
[Editors and SDKs](https://aims.doguyilmaz.com/other-apps) ·
[Recovery](https://aims.doguyilmaz.com/troubleshooting) ·
[Commands](https://aims.doguyilmaz.com/commands)

For contributors: [how it works](https://aims.doguyilmaz.com/how-it-works), [macOS development](macos/AimsUsage/README.md) and [releases](docs/macos-release.md). License: [MIT](LICENSE).
