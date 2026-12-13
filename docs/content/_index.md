---
title: Aims – Claude Code and Codex Account Switcher
linkTitle: Start here
description: Switch accounts automatically when you hit a limit in Claude Code or Codex. Track token usage, quotas and resets from the CLI or macOS menu bar.
type: docs
cascade:
  type: docs
aliases: ["/docs/"]
---

Manage work and personal accounts for Claude Code and Codex. When an account reaches its limit, aims can resume the conversation on another account that shares its history. Each login stays separate.

## Start in the terminal

```sh
brew install --cask doguyilmaz/tap/aims
aims init
aims claude    # or aims codex
```

Run `aims` to open the [dashboard](dashboard), `aims usage` for quotas and resets, or `aims doctor --check` to check your setup.

[Other install methods](installation) · [Set up two accounts](quick-start) · [How switching works](failover)

## Check usage on your Mac

Run `aims app` to install or open Aims Usage. The menu bar and optional Edge Dock show Claude Code, Codex, Kiro, Grok, Antigravity and OpenCode. Select a view below to explore sample data.

{{< usage-preview >}}

[Compare all ten Dock layouts](macos-usage#choose-an-edge-dock-layout) · [Explore local analytics](analytics)

## Find what you need

{{< cards >}}
  {{< card link="macos-usage" title="Menu bar & Edge Dock" icon="desktop-computer" >}}
  {{< card link="analytics" title="Tokens & budgets" icon="chart-bar" >}}
  {{< card link="sharing" title="Share or isolate history" icon="folder" >}}
  {{< card link="ai-integration" title="Skill, MCP & plugins" icon="code" >}}
  {{< card link="other-apps" title="Editors & SDKs" icon="terminal" >}}
  {{< card link="troubleshooting" title="Fix a problem" icon="cog" >}}
  {{< card link="commands" title="Command reference" icon="book-open" >}}
{{< /cards >}}
