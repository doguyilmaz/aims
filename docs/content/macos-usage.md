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

## First launch

Aims opens **Get started** on the first launch if it needs help finding a provider or account, or if the local check fails. Open the guide anytime in **Settings → Get started**, or press **⌘F** and search for `onboarding` or `ilk kurulum`. **Skip setup** hides the setup card in the overview. The guide stays in the sidebar.

1. **Find a provider.** Choose **View providers** for installation commands and official instructions. If your tool is already installed, check **Terminal → CLI and data paths**. Use that page for a custom `AIMS_HOME` too. Return to the guide and choose **Recheck**.
2. **Connect an account.** Select a provider. **Add account** opens a profile sheet. Review sharing before you continue in Terminal. By default, Claude and Codex share settings and conversations between profiles. Choose **Settings only** or **Keep separate** to keep conversations private. Provider logins stay separate. For a tool that manages its own login, use **Sign in** and refresh usage from the menu bar. If you already have a login, check **Manage profiles** for supported options.
3. **Verify access.** A saved profile alone does not establish a valid login. **Recheck** reads local setup information. **Health → Check sign-ins** explicitly verifies accounts and may access the keychain.
4. **Choose optional features.** **Local token history** opens Analytics, where you can enable local indexing. **General** controls opening at login. **Edge Dock** controls placement. Shell integration and sign-in renewal live under **Health → Checks**.

The overview keeps available readings visible during setup. A cached native sign-in for Kiro or Antigravity can satisfy setup even with zero managed profiles.

## Find a setting

Open Settings from the gear in the overview. The window keeps the same size as you switch pages. All navigation items fit at the standard size. On smaller desktops, Aims reduces the window to fit the available space and allows scrolling as needed. The sidebar lists every page, including the options under **Edge Dock**, **Accounts** and **Health**. Select a page directly or press **⌘F** to search by task, provider or command. Try `AIMS_HOME`, `Claude interval`, `failover` or `keepalive`. Use **↑** and **↓** to select a result, then press **Return** to open it. Search also recognizes common Turkish terms such as `başlangıç` and `kota`. Press **Esc** to close search without leaving your current page.

## macOS Dock icon

Enable **Settings → General → Show Aims in the macOS Dock** to switch to Aims with ⌘Tab and open Settings by clicking the icon. This option starts off. The menu bar and Edge Dock work independently. Closing Settings keeps Aims running. Quit stops the app's refresh tasks. The app invokes short-lived CLI commands for usage and analytics. Sessions launched in Terminal keep their own processes.

## Open at login

Turn on **Settings → General → Open Aims Usage at login** to start the menu app when you sign in to your Mac. If macOS asks for approval, choose **Open Login Items…** and allow Aims Usage in System Settings. The switch follows the macOS setting. Quitting the app stops it until you open it again or sign in next time.

**Settings → Health → Checks → Provider sign-in renewal** runs `aims keepalive` at login and hourly to renew expiring provider sessions. Renewing a Claude Code sign-in can use a small amount of quota for a short Haiku request. The command exits after each check. You can enable either feature independently.

## Make it yours

| You want to… | Where |
| --- | --- |
| Provider order | Settings → Providers → Order |
| Account and limit per Dock indicator | Settings → Providers, or right-click a provider |
| Screen, edge, size and position | Settings → Edge Dock → Placement |
| Layout, opacity and motion | Edge Dock → Appearance |
| Hide the Dock until needed | Edge Dock → Behavior → Automatically hide |
| Used or Remaining | Edge Dock → Behavior, or Dock options |
| Yellow and red reset warnings | Edge Dock → Behavior → Reset alerts |
| Add a Claude or Codex account | Settings → Accounts → Profiles → Add account |
| Check which login an account uses | Settings → Accounts → Profiles → account menu → Verify |
| Choose the account for new sessions | Settings → Accounts → Profiles → account menu → Make default |
| Keep an account out of automatic switching | Settings → Accounts → Profiles → account menu → Pause rotation |
| Change account choice or order | Settings → Accounts → Switching |
| Set when aims switches accounts | Settings → Accounts → Switching → Every account, or account menu → Limits |
| Update a provider CLI | Settings → Health → CLI updates |
| Check shared folders and integrations | Settings → Health → Checks |
| Change the aims executable, data folder or CLI search paths | Settings → Terminal |

In **Settings → Providers**, each ring previews the Dock value for the selected account and limit. The limit menu lists windows reported by that account. A saved window that is missing shows a warning beside its name until you change the selection or the window returns. In **Manual**, use **Reorder** to move a provider with the arrows or by dragging.

### Choose an Edge Dock layout

Open **Settings → Edge Dock → Appearance** to preview and select a layout. For the narrowest Dock, choose **Silk**, then **Placement → Mini** (40 pt wide, or 48 pt in Standard). **Orbit** is the default.

| Layout | What you see |
| --- | --- |
| Orbit | A ring and percentage for each provider |
| Silk | Icons and thin bars, with the exact readings on hover |
| Pulse | Percentages alongside icons, with a bar below each pair |
| Tempo | A percentage and the time until that limit resets |
| Bloom | A narrow column of rings that expands on hover or click |
| Mosaic | Two columns of rings for shorter screens |
| Spotlight | A larger reading above the list for the hovered or pinned provider |
| Duo | A short and a longer limit from the same account when both are available |
| Ribbon | A horizontal strip of rings and percentages |
| Horizon | One detailed reading next to a horizontal row of rings |

**Keep Bloom expanded** keeps values visible without hovering. **Opaque surface** gives the Dock and its details a solid background. **Reduce motion** turns off the Dock’s animated transitions. macOS accessibility preferences take priority.

**Orbit**, **Tempo** and **Duo** start attached to the screen edge. The other layouts float with a small gap. Change **Attached** or **Floating** in Appearance for any layout. Aims remembers each choice separately.

When **Floating** is selected, **Edge spacing** sets the gap for all floating layouts. **Balanced** is the default (16 pt in Standard, 12 pt in Mini). Choose **Compact** (10 pt or 8 pt) or **Spacious** (20 pt or 16 pt) to adjust it. Attached layouts stay flush with the edge.

Drag the grip on the left of **Ribbon** or **Horizon** to place the strip anywhere on the selected display. In Attached mode, the strip slides along the bottom edge. **Placement** has position sliders and a **Bottom** button to return a floating strip to the bottom. The two strips share their position. A raised strip hides to a short marker at its saved location.

**Placement** remembers the side Dock’s vertical position separately. Switching layouts keeps your chosen side, provider order, accounts and refresh schedule. Duo pairs current limits from one account. If two windows tie, the tooltip shows each reset separately. A single countdown requires an unambiguous match. A dash means the reset time is unavailable.

### Order providers by quota

Choose **Least remaining**, **Most remaining** or **Reset soonest** in **Providers → Order**. The overview and Edge Dock follow this order. **Manual** restores your saved positions. The setting only changes presentation. It makes no provider requests and leaves account switching and the menu bar warning unchanged.

- **Weekly or monthly** uses each account's weekly window first and falls back to monthly when there is no weekly window. You can also choose a single period. With **Auto limit**, the Dock ring and its preview use the account and window that determine the rank. In manual order or without an eligible reading, they show the tightest available window. An explicit Dock limit always takes priority.
- With **All accounts**, the best matching account determines the provider's position. Select an account to use only its reading. Equal percentages favor earlier resets, then your manual order.
- Missing, stale, paused and exhausted readings go last. A blocked five-hour window still excludes an account from weekly ranking. After a reset, Aims waits for a fresh reading. Dollar budgets stay separate. **Reset soonest** requires a future reset date. While you inspect the Dock or overview, readings update in place.
- With local analytics enabled, **Analytics → Capacity** shares the order and period settings and ranks accounts individually, including hidden providers. Unranked rows keep their tightest reading. A forecast appears only with the window it describes.

In **Settings → Accounts → Profiles**, filter the list by provider, name or email. For example, type `codex work` to find the work profile under Codex. **Needs attention** narrows the results to sign-in, identity, verification and update issues. Filtering only affects which rows you see.

**Add account** and **Log in** open Terminal for the provider’s sign-in. The page reloads when you return. To remove an account, use **Remove…** in its menu. You can keep the login and folder or delete the folder aims created for that account. **CLI accounts** groups providers that use their own CLI login.

A paused account stays available for an explicit `@profile` start. In **Switching**, choose **In order** or **Soonest reset first**. The first account in the order becomes the default for folders without their own order. The **5h** and **7d** limits set when an account counts as near its limit. **Use global** restores the values under **Every account**.

The menu icon and the Dock's overview button open the same popover. Hover a Dock provider for its details; click to pin them. Account choices change what the Dock shows, not the active CLI login. To hide a provider from the menu, overview and Dock, switch it off in **Settings → Providers** or choose **Hide** in its Dock options; aims keeps reading it, and the switch brings it back.

Choose **Follow primary** or select a specific display in **Edge Dock → Placement**. If the selected display is disconnected, the Dock moves to the primary display and returns when it reconnects.

## Health

**Settings → Health → Checks** shows `aims doctor` checks and available fixes. A warning or failure puts a dot on the menu bar icon and in **More**. The app can repair shared links, enable shell integration and turn on provider sign-in renewal directly. Actions that need input open in Terminal.

Choose **Check sign-ins** to inspect local provider logins. This can access the keychain. The checks that run when you open the app or the overview leave login inspection off.

## Sessions

When a session started with `aims claude` or `aims codex` is running, the overview lists it under **Sessions**: the tool, account and folder, when it started and last did something, and a chip with its state (Running, Idle, Waits until a reset, Moving, Pinned or Auto off). The list comes from `aims sessions --json`, read when the overview opens and every 15 seconds while it shows; it asks no provider and shows nothing you typed.

With more than four sessions, the arrows page through up to four at a time, oldest first. When the overview needs scrolling, the terminal icon in its header jumps to the list. A failed refresh marks the retained list and disables moves until a successful read.

With local Analytics enabled, a row can show verified tokens for the current conversation since this Aims launch, across account switches. Point at the count for the exact total and last record. Child agents are separate. A star marks partial attribution. Aims omits the number when there is no verified measurement. The figure can be smaller than the conversation's full history, especially after resuming in a new process.

Each row's menu can **Reveal Folder**, **Copy Resume Command** (`aims claude --resume <id>` or `aims codex resume <id>`, once the conversation is known) and, for sessions aims moves between accounts, **Move to…** another account. Moving asks first: aims restarts the tool on that account and resumes the conversation as soon as the session is idle, and text typed but not sent yet is lost. The app cannot stop or kill a session.

## Understand the readings

<figure class="usage-detail-preview"><img class="hx:block hx:dark:hidden" src="/images/aims-usage-hover.png" width="400" height="240" alt="Provider details with separate accounts and reset times" loading="lazy" decoding="async"><img class="hx:hidden hx:dark:block" src="/images/aims-usage-hover-dark.png" width="400" height="240" alt="Provider details with separate accounts and reset times" loading="lazy" decoding="async"></figure>

- **Refresh** reads quotas without a model prompt. In provider details it refreshes that provider only.
- **Badges** on a Dock indicator say what it needs: sign in, update the provider CLI, a failed read, an older cached reading, or a banked reset or reminder that is close. A letter marks the account it shows. See [Dock badges](#dock-badges).
- **Reset passed** means the period ended. The old percentage is replaced by “—” until a new reading arrives; the app does not assume zero.
- **Banked resets** are reported inventory. The app does not redeem them or buy credits.
- **Reminders** arrive 7, 3 and 1 days before a banked reset expires or a custom reminder (added from More) is due. The Dock flags them on the indicator once they are close.
- **Trend lines** show the last 14 days once a window has two readings in the [local usage history](../usage-data#usage-history). In the overview, they wrap below the percentage in narrow columns. Pin a provider in the Standard Dock to see trends where they fit beside the percentage. Move the pointer along a line to see a recorded date, time and percentage in the footer. Move away to see the data age again. Mini and unpinned panels keep the simpler layout.

With automatic refresh on, the app reloads the local cache every minute and asks aims to check providers that are due. Aims checks Codex, Kiro, Grok and OpenCode at most every 2 minutes, each Claude account every 5 minutes, and Antigravity every 15 minutes. Live Claude sessions also update the cache as you work. Failed bulk refreshes back off up to 10 minutes. Settings shows the intervals for installed providers and lets you switch to manual refresh only.

A reading older than 45 minutes is dimmed and marked “Stale” with its age, and a failed read keeps the last good value marked “Couldn't read” with its age. Neither, nor a passed reset, turns a bar red, shows Blocked or counts toward the menu-bar percentage.

If Claude access expires, use that account in Claude Code, then Refresh. [Provider sources, privacy and cache behavior →](../usage-data)

## Dock badges

A reset icon sits at the top left of an indicator, the account letter at the top right and a status badge at the bottom right. An account at its limit gets no badge of its own; hover for reset times.

| Badge | Colour | Meaning | What to do |
| --- | --- | --- | --- |
| {{< dock-badge normal "Ring with a percentage" >}} | Provider colour | Current usage of the chosen window, used or remaining. | Nothing. |
| {{< dock-badge reset-credit-yellow "Yellow banked reset icon at the top left" >}} | Yellow | A banked reset credit expires in less than the yellow threshold (7 days by default). | Use the credit before it expires. Hover for the account and expiry. |
| {{< dock-badge reset-credit-red "Red banked reset icon at the top left" >}} | Red | A banked reset credit expires in less than the red threshold (3 days by default). | Use it soon or it is lost. |
| {{< dock-badge reminder-yellow "Yellow bell at the top left" >}} | Yellow | A custom reset reminder is due in less than the yellow threshold. | Check the reminder in More. |
| {{< dock-badge reminder-red "Red bell at the top left" >}} | Red | A custom reset reminder is due in less than the red threshold. | Act on it or remove it in More. |
| {{< dock-badge account "Letter W at the top right" >}} | Provider colour ring | The indicator shows one account, marked by its first letter, instead of all accounts. | Right-click to choose another account or All. |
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

Sparkle checks every hour and installs a new release without asking, which reopens the app; it updates the app, Dock and bundled CLI together. Development builds have no update feed. While automatic checks are on, the app also looks every hour at the `aims` on your PATH: an older release installed by Homebrew, npm or the install script is upgraded in the background with its own installer, logged to `cli-update.log` in the aims cache folder. For Homebrew that is `brew update` and an upgrade of the aims cask alone, without cleanup or autoremove, so no other package changes. Provider CLIs keep their own installers. Updating or removing the app preserves accounts, history and reminders.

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
