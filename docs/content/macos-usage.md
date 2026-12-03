---
title: Aims Usage for macOS
description: Set up the menu-bar overview and Edge Dock, choose accounts and read your limits.
weight: 9
---

Your AI limits, without opening a terminal. One native app provides a menu-bar overview and an optional Edge Dock, using the same accounts and usage data as `aims usage`.

{{< usage-preview >}}

*Illustrative preview data. Provider groups and reset inventories appear when reported.*

## Install Aims Usage

On macOS 14.0.0 or newer, a CLI built from this revision downloads the packaged menu app. Swift and Xcode are only needed for the explicit developer build.

```sh
aims app
```

The first public package is pending. Until it ships, developers can use `aims app install --build` with Swift 6.2.0 or newer. On a fresh Mac, confirm the packaged installation to open the app once it is available. Later, the same command opens it directly. For installation alone, run `aims app install`. If you already have the app bundle, use `aims app install --from '/path/to/Aims Usage.app'`. The installer verifies the signature and keeps existing installations. For the published v0.5.0 CLI, follow the [checkout build instructions](../installation#aims-usage-for-macos).

Use `aims init` to set up Claude/Codex accounts. Authenticate other providers in their own CLIs. For a custom `AIMS_HOME`, choose that folder in **Settings → General → Advanced**; files are not moved.

## Make it yours

| You want to… | Where |
| --- | --- |
| Compact or Gauges | Settings → General |
| Provider order | Settings → Providers |
| Account and limit per Dock indicator | Settings → Providers, or right-click a provider |
| Screen, edge, size and position | Settings → Edge Dock |
| Hide the Dock until needed | Edge Dock → Automatically hide |
| Used or Remaining | Edge Dock → Values, or Dock options |

The menu icon and the Dock's overview button open the same popover. Hover a Dock provider for its details; click to pin them. Account choices change what the Dock shows, not the active CLI login.

If the selected display is disconnected, the Dock moves to the primary display and returns when it reconnects.

## Understand the readings

<figure class="usage-detail-preview"><img src="/images/aims-usage-hover.png" width="400" height="250" alt="Provider details with separate accounts and reset times" loading="lazy" decoding="async"></figure>

- **Refresh** reads quotas without a model prompt. In provider details it refreshes that provider only. Automatic refresh runs every five minutes.
- **Badges** on a Dock indicator say what it needs: sign in, update the provider CLI, a failed read, or an older cached reading. A letter marks the account it shows.
- **Reset passed** means the period ended. Refresh for the new reading; the app does not assume zero.
- **Banked resets** are reported inventory. The app does not redeem them or buy credits.
- **Reminders** arrive 7, 3 and 1 days before a banked reset expires or a custom reminder (added from More) is due. The Dock shows a countdown.

If Claude access expires, use that account in Claude Code, then Refresh. [Provider sources, privacy and cache behavior →](../usage-data)

## CLI and updates

On macOS, `aims app` and the dashboard’s **m** key offer install/open controls. `init --app` and `setup --app` include the companion setup. These options do not appear on other operating systems. An absent app is informational in Doctor.

For a direct app install, **More → Terminal command…** or **Settings → General** can link the bundled command into `~/.local/bin` when no CLI exists. Existing commands and shell files are kept.

Sparkle is prepared for future signed releases. Development builds have no update feed. Once activated, it will update the app, Dock and bundled CLI together; standalone aims and provider CLIs keep their own installers. Updating or removing the app preserves accounts, history and reminders.

[Developer build options](https://github.com/doguyilmaz/aims/tree/main/macos/AimsUsage) · [Release preparation](https://github.com/doguyilmaz/aims/blob/main/docs/macos-release.md)
