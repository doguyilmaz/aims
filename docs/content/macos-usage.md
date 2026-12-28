---
title: Aims Usage for macOS
description: Monitor Claude Code, Codex, Kiro, Grok, Antigravity and OpenCode usage in the macOS menu bar. Compare ten Edge Dock layouts and choose which limits to show.
weight: 9
---

Check quotas, reset times and credits from the menu bar. The optional Edge Dock keeps selected limits visible while you work. Both use the same readings as `aims usage`.

## Install Aims Usage

On macOS 14.0.0 or later, run this with the [aims CLI](../installation).

```sh
aims app
```

Confirm the installation on first use. Later, the command opens the installed app. You can also [download the signed DMG](https://github.com/doguyilmaz/aims/releases/latest) and open **Aims Usage.app**. See [installation options](../installation#aims-usage-for-macos) for Homebrew, local bundles and source builds.

## Menu bar and provider details

Open the menu bar icon or the Dock’s overview button to compare accounts. Hover over a Dock provider for details, click to pin the panel or right-click for options. Select a view below. All screenshots use sample data. Open an image for a full-size view.

{{< usage-preview >}}

The Dock’s account and time window control what you see. To change the login for a new CLI session, use [Accounts](#accounts). To see the daily token strip, enable [local analytics](../analytics).

## First launch

**Get started** opens if Aims needs help finding a provider or account. You can reopen it in Settings after choosing **Skip setup**.

1. **View providers** lists install commands. If a CLI is missing from the list, check **Terminal → CLI and data paths**, then choose **Recheck**.
2. **Add account** opens a profile sheet. Claude and Codex share settings and conversations by default. Choose **Settings only** or **Keep separate** to keep conversations private. Each profile keeps its own login.
3. For providers that manage their own logins, choose **Sign in** and refresh the overview. **Health → Check sign-ins** verifies access and may open a keychain prompt.

{{< usage-welcome >}}

## Find a setting

Click the gear in the overview and press **⌘F**. Search for a task such as `failover`, `keepalive` or `AIMS_HOME`. Use the arrow keys and **Return** to open a result. **Esc** closes search. Turkish terms such as `ilk kurulum` also work.

## macOS Dock icon

Enable **Settings → General → Show Aims in the macOS Dock** to switch to Aims with ⌘Tab and open Settings by clicking the icon. This option starts off. The menu bar and Edge Dock work independently. Closing Settings keeps Aims running. Quit stops the app's refresh tasks. The app invokes short-lived CLI commands for usage and analytics. Sessions launched in Terminal keep their own processes.

## Open at login

Turn on **Settings → General → Open Aims Usage at login** to start the menu app when you sign in to your Mac. If macOS asks for approval, choose **Open Login Items…** and allow Aims Usage in System Settings. The switch follows the macOS setting. Quitting the app stops it until you open it again or sign in next time.

**Settings → Health → Checks → Provider sign-in renewal** runs `aims keepalive` at login and hourly to renew expiring provider sessions. Renewing a Claude Code sign-in can use a small amount of quota for a short Haiku request. The command exits after each check. You can enable either feature independently.

## Make it yours

### Choose an Edge Dock layout

Open **Settings → Edge Dock → Appearance**. Select a layout below to see its Standard size and default placement.

- **Orbit**, **Tempo** and **Duo** sit against the edge. They show percentages, time to reset or two limits side by side.
- **Silk**, **Pulse**, **Bloom**, **Mosaic** and **Spotlight** float vertically. Try Silk for a narrow strip or Mosaic for a short display.
- **Ribbon** and **Horizon** float horizontally. Drag the grip to move them.

{{< usage-preview "layouts" >}}

### Adjust the Dock

{{< usage-preview "settings" >}}

- **Appearance** remembers **Attached** or **Floating** for each layout. **Opaque surface** uses a solid background. **Reduce motion** stops Dock transitions. macOS accessibility settings take priority.
- **Edge spacing** applies to every floating layout. **Balanced** leaves 16 pt in Standard and 12 pt in Mini. **Compact** uses 10 and 8 pt. **Spacious** uses 20 and 16 pt.
- **Placement** sets the display, size and position. Choose **Follow primary** or pick a display. If you disconnect it, Aims uses the primary display until it returns.
- **Ribbon and Horizon** share a position. Drag the left grip anywhere on the selected display when floating or along the bottom when attached. Choose **Bottom** to lower the strip. A hidden strip leaves a marker at its saved position. Vertical layouts remember their position separately.
- **Appearance → Second limit** starts **Off**. Choose **Bar** or **Inner ring** to show both limits for the same account under **Auto limit**. The main ring and percentage show five-hour or daily usage. The second gauge shows weekly or monthly usage and turns orange when exhausted. An account with only a weekly or monthly limit shows just the second gauge. Silk, Pulse and Spotlight stack two bars. Duo keeps its own layout. Picking a specific window hides the second gauge.
- **Behavior** controls automatic hiding (a hidden Dock opens only when you point at its marker), pinning, used or remaining percentages, the 14-day token or credit strip and reset warnings. Unpin the Dock to let it hide. **Used** and **Remaining** apply to the menu bar, Overview, Dock and account details. Trend lines always show usage, and warning colours still reflect how close you are to the limit.
- **Providers** lets you hide a provider from the menu, overview and Dock. Refreshes, history and alerts continue. Turn the provider back on to restore it.

### Select an account and limit

Right-click a provider or open **Settings → Providers** to pick an account and a usage window. When the account picker is available, Option-click the indicator to cycle from **All** through each account and back to **All**.

Choose **Split** to give each account, profile or Antigravity pool its own indicator. The group keeps the order the provider reports. Hover an indicator to see only its account. Option-click it to focus that account and leave Split. If only one account remains, Aims shows **All** until another returns.

With **All** and **Auto limit**, the indicator shows the available account or pool with the most quota left for the selected period. If none qualify, it shows the tightest reported limit across accounts. If you pick a window, **All** shows the tightest limit for that window across accounts. If a saved window disappears, Aims shows a warning until it returns or you choose another.

**Duo** only pairs readings from the same account. If the percentages match, the tooltip lists both resets. **Tempo** shows a dash when a reading has no unique reset time.

### Order providers by quota

In **Providers → Order**, choose **Least remaining**, **Most remaining** or **Reset soonest**. The overview and Dock use the same order. Choose **Manual** to restore the order you saved with **Reorder**. Sorting never changes CLI routing.

- **Weekly or monthly** prefers a weekly window and uses a monthly one if no weekly limit exists.
- Sorting does not change which account **All** picks. For a single gauge on a specific account, **Auto limit** follows the ranked period when available and otherwise shows the tightest window.
- Accounts with stale, missing, paused or exhausted readings go last. A blocked five-hour window also rules out weekly ranking. Equal percentages favor earlier resets, then manual order.
- **Reset soonest** needs a future reset. Readings update in place while you inspect the panel. Dollar budgets stay separate.

[Analytics → Capacity](../analytics#capacity) uses the same order and period but ranks individual accounts, including hidden providers.

## Accounts

In **Settings → Accounts → Profiles**, search by provider, name or email. **Needs attention** filters for sign-in, identity, verification and update issues, and for logins that end within 3 days.

| Task | Control |
| --- | --- |
| Connect another account | **Add account** |
| Check the login behind a profile | Account menu → **Verify** |
| Choose the first account for new sessions | Account menu → **Make default** |
| Skip an account during automatic switching | Account menu → **Pause rotation** |
| Change one account’s thresholds | Account menu → **Limits** |
| Restore the shared thresholds | **Use global** |

An account can be **Ready** while one of its models is out. A line such as **Fable limited until Jan 3 at 07:00** then names the model and its reset; the account’s other models still work. See [One model’s limit](../failover#one-models-limit).

**Add account** and **Log in** open Terminal. The list reloads when you return. **Remove…** lets you keep the login and folder or delete the folder aims created. A paused account can still start an explicit `@profile` session.

Under **Accounts → Switching**, choose **In order** or **Soonest reset first**. **Every account** sets the default five-hour and weekly thresholds. **When every account is limited** picks the tools a conversation [goes on in](../failover#go-on-in-another-tool) instead of waiting for the reset; none is on by default. A project order takes priority over the global order.

## Health

**Settings → Health → Checks** shows `aims doctor` checks and available fixes. A warning or failure puts a dot on the menu bar icon and in **More**. The app can repair shared links, enable shell integration and turn on provider sign-in renewal directly. Actions that need input open in Terminal.

Choose **Check sign-ins** to inspect local provider logins. This can access the keychain. The checks that run when you open the app or the overview leave login inspection off.

## Sessions

The overview lists sessions launched with `aims claude` or `aims codex`. Click the terminal icon to jump to **Sessions**. Use the arrows to browse four sessions at a time, oldest first.

- **Status** shows the account, folder, start time, last activity and whether the session is running, idle, waiting for a reset, moving, pinned or using **Auto off**.
- **Tokens** cover verified activity since this launch in the tool the session is in, including account switches. Resuming in a new process starts a new count. Child agents count separately. A star marks partial attribution. Hover for the exact count and last record. Aims hides the count without verified data.
- **Session menu** offers **Reveal Folder** and, once Aims knows the conversation, **Copy Resume Command**. For supervised sessions, **Move to…** asks for confirmation and restarts the tool on another account when idle, or goes on with the conversation in another tool, whose provider then reads it. **Move to Folder…** continues the conversation in another project: choose the folder, check which instructions, settings, MCP servers and memory notes change, and pick the notes to copy. **Send or save any draft first. Moving loses unsent text.**

The app reads `aims sessions --json` locally on open and every 15 seconds while visible, every second while a session moves. A failed refresh keeps the previous list and disables moves until the next successful read. The app cannot terminate sessions.

## Understand the readings

See the [overview and provider panels](#menu-bar-and-provider-details) for examples.

- **Refresh** reads quotas without a model prompt. In provider details it refreshes that provider only.
- **Badges** on a Dock indicator say what it needs: sign in, update the provider CLI, a failed read, an older cached reading, or a banked reset, reminder or login end that is close. A letter marks the account it shows. See [Dock badges](#dock-badges).
- **12 min ago** beside a provider in the Overview, and at the bottom of its Dock panel, is the age of its oldest reading. It turns orange when a check is overdue.
- **Shared limits**: hover over an Antigravity group's name, or select its ⓘ, to see which models draw from it.
- **Reset passed** means the period ended. The old percentage is replaced by “—” until a new reading arrives; the app does not assume zero.
- **Banked resets** are reported inventory. The app does not redeem them or buy credits.
- **Reminders** arrive 7, 3 and 1 days before a banked reset expires or a custom reminder (added from More) is due, and 3 days and 1 day before a Claude login ends. The Dock flags them on the indicator once they are close.
- **Trend lines** show the last 14 days once a window has two readings in the [local usage history](../usage-data#usage-history). Pin a provider in the Standard Dock to see trends beside the percentage when space allows. Move the pointer along a line to see a recorded date, time and percentage in the footer. Move away to see the data age again. Mini and unpinned panels keep the simpler layout.

With automatic refresh on, the app reloads the local cache every minute and asks aims to check providers that are due. Aims checks Codex, Kiro and OpenCode at most every 2 minutes, each Claude account every 5 minutes, and Antigravity every 15 minutes. Grok is checked every 2 minutes while you use it and every 30 minutes otherwise. Live Claude sessions also update the cache as you work. Failed bulk refreshes back off up to 10 minutes. Settings shows the intervals for installed providers and lets you switch to manual refresh only.

A reading older than 45 minutes is dimmed and marked “Stale” with its age, and a failed read keeps the last good value marked “Couldn't read” with its age. Neither, nor a passed reset, turns a bar red, shows Blocked or counts toward the menu-bar percentage.

If Claude access expires, use that account in Claude Code, then Refresh. [Provider sources, privacy and cache behavior →](../usage-data)

## Dock badges

In the Orbit layout, a reset icon sits at the top left of an indicator, the account letter at the top right and a status badge at the bottom right. A small orange dot at the bottom left means another account or pool has reached a limit. Hover to see which one. **Split** replaces this dot with separate indicators. Initials distinguish accounts in the group.

| Badge | Colour | Meaning | What to do |
| --- | --- | --- | --- |
| {{< dock-badge normal "Ring with a percentage" >}} | Provider colour | Current usage of the chosen window, used or remaining. | Nothing. |
| {{< dock-badge reset-credit-yellow "Yellow banked reset icon at the top left" >}} | Yellow | A banked reset credit expires in less than the yellow threshold (7 days by default). | Use the credit before it expires. Hover for the account and expiry. |
| {{< dock-badge reset-credit-red "Red banked reset icon at the top left" >}} | Red | A banked reset credit expires in less than the red threshold (3 days by default). | Use it soon or it is lost. |
| {{< dock-badge reminder-yellow "Yellow bell at the top left" >}} | Yellow | A custom reset reminder is due in less than the yellow threshold. | Check the reminder in More. |
| {{< dock-badge reminder-red "Red bell at the top left" >}} | Red | A custom reset reminder is due in less than the red threshold. | Act on it or remove it in More. |
| {{< dock-badge sign-in-ends-yellow "Yellow key at the top left" >}} | Yellow | An account's login ends in less than 3 days. | Log in again in **Settings → Accounts**. |
| {{< dock-badge sign-in-ends-red "Red key at the top left" >}} | Red | An account's login ends in less than a day. | Log in again now to keep using the account. |
| {{< dock-badge account "Letter W at the top right" >}} | Provider colour ring | The letter identifies the account or pool shown, including one Aims picks under **All**. | Right-click to choose another account or All. |
| {{< dock-badge sign-in "Red person badge at the bottom right" >}} | Red | An account's login expired. | Sign in again in the provider's CLI, then Refresh. |
| {{< dock-badge update "Blue arrow badge at the bottom right" >}} | Blue | The provider CLI is too old to report usage. | Update the provider CLI. |
| {{< dock-badge unsupported "Grey minus badge at the bottom right" >}} | Grey | The provider does not report usage for this account, and there is no value to show. | Nothing to fix; choose another account or window if one reports. |
| {{< dock-badge failed "Orange exclamation badge at the bottom right" >}} | Orange | The last read failed. A last known value is dimmed. | Hover for the error, then Refresh. |
| {{< dock-badge cached "Yellow clock badge, dimmed ring" >}} | Yellow badge, dimmed ring | No current reading; the dimmed ring and grey value are the last known usage. | Refresh, or wait for the next scheduled read. |
| {{< dock-badge blocked "Full ring with Blocked in orange" >}} | Orange text | An account in this indicator is at its limit. | Hover for when it resets, or switch accounts. |
| {{< dock-badge blocked-mini "Mini ring with an orange exclamation mark" 42 52 >}} | Orange text | Blocked, at the Mini size. | As for Blocked. |
| {{< dock-badge no-reading "Empty ring with a dash" >}} | Empty ring | No usage reported for the chosen window and account. | Hover for the reason, or pick another window in Dock options. |

The reset icon follows the soonest banked reset or reminder for the provider, or for the chosen account. In provider details, the account that holds it shows a matching exclamation mark; hover it for the expiry. Change both thresholds (1–30 days, red at or below yellow) under **Reset alerts** in Dock options. Notifications still arrive 7, 3 and 1 days ahead.

## CLI and updates

On macOS, `aims app` and the dashboard’s **m** key offer install/open controls. `init --app` and `setup --app` include the companion setup. These options do not appear on other operating systems. An absent app is informational in Doctor.

For a direct app install, **More → Terminal command…** or **Settings → Terminal** can link the bundled command into `~/.local/bin` when no CLI exists. Existing commands and shell files are kept.

**App updates** run hourly through Sparkle. Installing an update reopens the app and updates the Edge Dock and bundled CLI. Development builds have no update feed. Updating or removing the app preserves accounts, history and reminders.

**Terminal updates** also run hourly when automatic checks are on. If the `aims` command on your PATH is older, the app runs its original installer and records the result in `cli-update.log` in the Aims cache. Homebrew runs `brew update` and upgrades only the Aims cask, with cleanup and autoremove disabled. Provider CLIs use their own installers.

[Developer build options](https://github.com/doguyilmaz/aims/tree/main/macos/AimsUsage) · [Releases](https://github.com/doguyilmaz/aims/blob/main/docs/macos-release.md)

## Preview usage with sample data

From a source checkout on macOS, run the following to see six providers with example usage, credits, budgets and reset countdowns.

```sh
AIMS_USAGE_PREVIEW=1 scripts/build-macos-app.sh
open 'dist/Aims Usage Preview.app'
```

The preview uses separate preferences and sample accounts. Its Health pages show sample reports with live checks and changes disabled. It shifts the bundled dates to the present so the example limits stay visible. Close the regular app first if its Dock overlaps the preview.

## Try the setup and health demo

From a source checkout, run `scripts/demo-app.sh` for a fresh setup or `scripts/demo-app.sh --with-accounts` for example profiles with a repairable Health check. These profiles have no usage readings. Add `--build-only` to build without launching. The script prints the app and a matching CLI command. The demo uses a separate preferences domain, scratch data and simulated providers and keepalive. Updates are disabled.
