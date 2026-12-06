---
title: Aims Usage for macOS
description: Set up the menu-bar overview and Edge Dock, choose accounts and read your limits.
weight: 9
---

Your AI limits, without opening a terminal. One native app provides a menu-bar overview and an optional Edge Dock, using the same accounts and usage data as `aims usage`.

{{< usage-preview >}}

*Illustrative preview data. Provider groups and reset inventories appear when reported.*

## Install Aims Usage

On macOS 14.0.0 or newer, aims downloads the signed app published with its release. Swift and Xcode are only needed for the explicit developer build.

```sh
aims app
```

On a fresh Mac, confirm the installation to open the app. Later, the same command opens it directly. Developers can build it with `aims app install --build` and Swift 6.2.0 or newer. For installation alone, run `aims app install`. If you already have the app bundle, use `aims app install --from '/path/to/Aims Usage.app'`. The installer verifies the signature and keeps existing installations. aims v0.7.0 and older cannot download the app; upgrade aims first.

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
| Check each login is the right account | Settings → Accounts → Verify |
| Account new sessions start on | Settings → Accounts → Use for new sessions |
| Keep an account out of automatic switching | Settings → Accounts → In rotation |
| Spend the account that resets first | Settings → Accounts → the menu next to Verify (`aims failover strategy`) |
| When aims switches accounts | Settings → Accounts → Every account, or an account's 5h / 7d |

On Settings → Accounts, turning **In rotation** off runs `aims hold <tool> <profile>`: the account stays available for an explicit `@profile` start but is skipped by automatic choices, and its row is dimmed with an On hold badge. The 5h and 7d steppers set the usage at which an account counts as near its limit (`aims failover threshold`); a value marked global follows **Every account**, and **Use global** drops an account's own.

The menu icon and the Dock's overview button open the same popover. Hover a Dock provider for its details; click to pin them. Account choices change what the Dock shows, not the active CLI login. To hide a provider from the menu, overview and Dock, switch it off in **Settings → Providers** or choose **Hide** in its Dock options; aims keeps reading it, and the switch brings it back.

If the selected display is disconnected, the Dock moves to the primary display and returns when it reconnects.

## Sessions

When a session started with `aims claude` or `aims codex` is running, the overview lists it under **Sessions**: the tool, account and folder, when it started and last did something, and a chip with its state (Running, Idle, Waits until a reset, Moving, Pinned or Auto off). The list comes from `aims sessions --json`, read when the overview opens and every 15 seconds while it shows; it asks no provider and shows nothing you typed.

Each row's menu can **Reveal Folder**, **Copy Resume Command** (`aims claude --resume <id>` or `aims codex resume <id>`, once the conversation is known) and, for sessions aims moves between accounts, **Move to…** another account. Moving asks first: aims restarts the tool on that account and resumes the conversation as soon as the session is idle, and text typed but not sent yet is lost. The app cannot stop or kill a session.

## Understand the readings

<figure class="usage-detail-preview"><img src="/images/aims-usage-hover.png" width="400" height="250" alt="Provider details with separate accounts and reset times" loading="lazy" decoding="async"></figure>

- **Refresh** reads quotas without a model prompt. In provider details it refreshes that provider only.
- **Badges** on a Dock indicator say what it needs: sign in, update the provider CLI, a failed read, an older cached reading, or a banked reset or reminder that is close. A letter marks the account it shows. See [Dock badges](#dock-badges).
- **Reset passed** means the period ended. The old percentage is replaced by “—” until a new reading arrives; the app does not assume zero.
- **Banked resets** are reported inventory. The app does not redeem them or buy credits.
- **Reminders** arrive 7, 3 and 1 days before a banked reset expires or a custom reminder (added from More) is due. The Dock flags them on the indicator once they are close.
- **Trend lines** under each window in the overview show its usage over the last 14 days, from the [local usage history](../usage-data#usage-history) aims keeps; they appear once a window has two readings.

The app rereads the local cache every minute and asks providers on a schedule that follows your use: every 2.5 minutes while an account in use is within 15 points of the limit, every 5 minutes otherwise, and every 20 minutes after half an hour without use. Failed refreshes back off up to 20 minutes; Refresh always runs at once. A reading older than 45 minutes is dimmed and marked “Stale” with its age, and a failed read keeps the last good value marked “Couldn't read” with its age. Neither, nor a passed reset, turns a bar red, shows Blocked or counts toward the menu-bar percentage.

If Claude access expires, use that account in Claude Code, then Refresh. [Provider sources, privacy and cache behavior →](../usage-data)

## Dock badges

A reset icon sits at the top left of an indicator, the account letter at the top right and a status badge at the bottom right. An account at its limit gets no badge of its own; hover for reset times.

| Badge | Colour | Meaning | What to do |
| --- | --- | --- | --- |
| <img src="/images/dock-badges/normal.png" width="62" height="68" alt="Ring with a percentage" loading="lazy" decoding="async"> | Provider colour | Current usage of the chosen window, used or remaining. | Nothing. |
| <img src="/images/dock-badges/reset-credit-yellow.png" width="62" height="68" alt="Yellow banked reset icon at the top left" loading="lazy" decoding="async"> | Yellow | A banked reset credit expires in less than the yellow threshold (7 days by default). | Use the credit before it expires. Hover for the account and expiry. |
| <img src="/images/dock-badges/reset-credit-red.png" width="62" height="68" alt="Red banked reset icon at the top left" loading="lazy" decoding="async"> | Red | A banked reset credit expires in less than the red threshold (3 days by default). | Use it soon or it is lost. |
| <img src="/images/dock-badges/reminder-yellow.png" width="62" height="68" alt="Yellow bell at the top left" loading="lazy" decoding="async"> | Yellow | A custom reset reminder is due in less than the yellow threshold. | Check the reminder in More. |
| <img src="/images/dock-badges/reminder-red.png" width="62" height="68" alt="Red bell at the top left" loading="lazy" decoding="async"> | Red | A custom reset reminder is due in less than the red threshold. | Act on it or remove it in More. |
| <img src="/images/dock-badges/account.png" width="62" height="68" alt="Letter W at the top right" loading="lazy" decoding="async"> | Provider colour ring | The indicator shows one account, marked by its first letter, instead of all accounts. | Right-click to choose another account or All. |
| <img src="/images/dock-badges/sign-in.png" width="62" height="68" alt="Red person badge at the bottom right" loading="lazy" decoding="async"> | Red | An account's login expired. | Sign in again in the provider's CLI, then Refresh. |
| <img src="/images/dock-badges/update.png" width="62" height="68" alt="Blue arrow badge at the bottom right" loading="lazy" decoding="async"> | Blue | The provider CLI is too old to report usage. | Update the provider CLI. |
| <img src="/images/dock-badges/unsupported.png" width="62" height="68" alt="Grey minus badge at the bottom right" loading="lazy" decoding="async"> | Grey | The provider does not report usage for this account, and there is no value to show. | Nothing to fix; choose another account or window if one reports. |
| <img src="/images/dock-badges/failed.png" width="62" height="68" alt="Orange exclamation badge at the bottom right" loading="lazy" decoding="async"> | Orange | The last read failed. A last known value is dimmed. | Hover for the error, then Refresh. |
| <img src="/images/dock-badges/cached.png" width="62" height="68" alt="Yellow clock badge, dimmed ring" loading="lazy" decoding="async"> | Yellow badge, dimmed ring | No current reading; the dimmed ring and grey value are the last known usage. | Refresh, or wait for the next scheduled read. |
| <img src="/images/dock-badges/blocked.png" width="62" height="68" alt="Full ring with Blocked in orange" loading="lazy" decoding="async"> | Orange text | An account in this indicator is at its limit. | Hover for when it resets, or switch accounts. |
| <img src="/images/dock-badges/blocked-mini.png" width="42" height="48" alt="Mini ring with an orange exclamation mark" loading="lazy" decoding="async"> | Orange text | Blocked, at the Mini size. | As for Blocked. |
| <img src="/images/dock-badges/no-reading.png" width="62" height="68" alt="Empty ring with a dash" loading="lazy" decoding="async"> | Empty ring | No usage reported for the chosen window and account. | Hover for the reason, or pick another window in Dock options. |

The reset icon follows the soonest banked reset or reminder for the provider, or for the chosen account. In provider details, the account that holds it shows a matching exclamation mark; hover it for the expiry. Change both thresholds (1–30 days, red at or below yellow) under **Reset alerts** in Dock options. Notifications still arrive 7, 3 and 1 days ahead.

## CLI and updates

On macOS, `aims app` and the dashboard’s **m** key offer install/open controls. `init --app` and `setup --app` include the companion setup. These options do not appear on other operating systems. An absent app is informational in Doctor.

For a direct app install, **More → Terminal command…** or **Settings → General** can link the bundled command into `~/.local/bin` when no CLI exists. Existing commands and shell files are kept.

Sparkle updates the app, Dock and bundled CLI together; development builds have no update feed. Standalone aims and provider CLIs keep their own installers. Updating or removing the app preserves accounts, history and reminders.

[Developer build options](https://github.com/doguyilmaz/aims/tree/main/macos/AimsUsage) · [Releases](https://github.com/doguyilmaz/aims/blob/main/docs/macos-release.md)
