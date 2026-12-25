---
title: Usage data and privacy
description: Provider sources, reset semantics, cache preservation and update ownership.
weight: 30
---

This is the technical reference. For setup and everyday controls, use the [macOS app guide](../macos-usage).

## Provider data and resets

| Provider | Data source | Scheduled reset | Banked / other resets |
| --- | --- | --- | --- |
| Claude, each configured account | Existing profile OAuth usage API on Refresh; native status-line cache also retained | Reported window timestamps, including model-scoped weekly limits such as Fable | Usable banked resets and their expiries, requested as the installed Claude Code; model limits are display-only and never drive failover |
| Codex, each configured account | Native app-server `account/rateLimits/read` | Main and additional model/feature windows | `rateLimitResetCredits` count; available details/expiries retained when supplied |
| Kiro | Native cached login and `GetUsageLimits` | Per-resource or root `nextDateReset`, seconds or milliseconds | No invented banked reset inventory; add-on credits are not resets |
| Grok, each configured account | `grok usage --json`, in each [Grok account](../commands#grok-and-opencode-accounts)'s own `GROK_HOME` | Reported `resetsAt` | Reset inventory unavailable |
| Antigravity | Native `agy usage --json` (1.5.22 or newer) | Each model group's reported `reset_time`; an unused group reports none | Unavailable |
| OpenCode, each configured account | Native `/api/experimental/usage/limits`; each [OpenCode account](../commands#grok-and-opencode-accounts) on a private `--standalone` server in its own store | Each Go meter and budget timestamp | Budget amounts and per-model limits remain distinct; no inferred banked resets |
| Custom | User-defined reminder | Explicit date with timezone | A reminder only; never changes the provider or recorded usage |

OpenCode reports Go allowances and Console spending limits separately. When a dollar budget is exceeded, the original spend and usage percentage remain visible. Capacity reports zero remaining when the amount confirms the overage. The Overview and Edge Dock show **Go + Console** when the same profile reports both. **Console** can include pay-as-you-go usage and other charges. The label identifies the limit type and does not establish a subscription tier or payment method. In `aims usage --json`, OpenCode rows can carry `limitKind` (`go` or `console`). Older readings gain it on the next successful refresh.

`agy usage` reads the quota without starting a conversation. When Antigravity is signed out or offline it reports an error instead of opening a sign-in page; sign in by running `agy`. Older versions lack the command, and aims asks you to update instead of running them. A bucket agy reports without a usable remaining fraction keeps its window and reset time with an unknown percentage; a bucket agy marks disabled is left out. A report with no buckets, or whose enabled buckets carry neither a fraction nor a reset time, is a failure, so the last good numbers stay.

Kiro has no usage command, so aims reads the login kiro-cli saved (Builder ID or IAM Identity Center) and asks the service behind its `/usage`. An access token lasts about an hour and kiro-cli renews it from its refresh token whenever it runs. When only the access token is out of date, aims runs `kiro-cli whoami --format json`, which loads the login the way kiro-cli's commands do and gives kiro-cli the chance to renew it, then reads the saved login again; it never runs `kiro-cli login` or a chat, and keeps nothing of whoami's answer. Kiro reads as signed out only when no login is saved, and as ended only when the access token expired with no refresh token beside it. If the token is still not renewed, or Kiro refuses it, the previous numbers stay with a failure note rather than a sign-in request. aims does not read social (Google, GitHub) or external IdP Kiro logins yet and says so instead of reporting a sign-out.

Grok's plan usage can provide a reset time without a usage percentage. Aims displays the reported reset and marks the percentage as unknown. Reading it starts Grok's background service when it is not running. Each Grok account's reading starts that home's service; aims reads at most two Grok accounts at once and does not stop the services. To tell accounts apart, aims reads only the `email`, `user_id` and `team_id` fields of each home's `auth.json`. It keeps the IDs only as hashes, never stores a token, and leaves the e-mail out of `aims usage --json`. OpenCode reads as signed out when it reports no Console workspace; aims keeps only a hash of the workspace ID it reports, and its name. On Grok versions without `grok usage`, use the [Grok Usage dashboard](https://grok.com/dashboard/usage).

Bulk `aims usage --refresh` checks Codex, Kiro, Grok and OpenCode at most every 2 minutes, Claude every 5 minutes per account, and Antigravity every 15 minutes. Antigravity can ask accounts that check frequently to verify with Google. The CLI shares meter intervals across the app and keepalive through `meter-claims.json`. An automatic refresh skips reads already in progress or still within their interval. A meter claim ends when the reading is saved, when the process exits, or after one minute.

For Kiro, Grok, Antigravity and OpenCode, a first sign-in error is shown as a failed refresh. The last numbers stay visible and aims retries at the provider's normal interval. Two consecutive sign-in errors show a sign-in request; aims keeps checking at the same interval, so a new sign-in shows up within one interval. Antigravity's Google verification request is shown immediately. Sign-in errors from older cache formats remain confirmed.

The app's **Refresh** button runs `aims usage --refresh --force`. It asks Codex and installed meters immediately and avoids duplicating reads already in progress. A refresh that names one of those providers also bypasses its interval; through the [MCP server](../ai-integration#mcp-server) it reuses a check from the last 2 minutes. Claude's five-minute minimum and rate-limit backoff apply to manual refreshes too.

`aims usage --refresh` and the app's automatic refresh do not send a model prompt. Claude reads the exact profile's existing OAuth access through aims and requests Anthropic's usage API with a bounded timeout and response size. It never follows redirects, renews a token, writes credentials or falls back to a paid probe. If access has expired or is rejected, use that account in Claude Code and retry Refresh; API/token overrides do not fall back to an unrelated subscription login. The menu app receives only the credential-free usage snapshot. Native status-line reports continue to update the cache independently.

The refresh timestamp of one provider never makes another provider's numbers fresh. A failure retains the original observation time and reports the reason. When the provider omits a reset time, the app shows **Not reported** with an explanatory tooltip. After a window's reset passes, the terminal and app show a missing percentage until a new reading arrives. The app's tooltip labels the previous percentage as belonging to the previous period. The Dock and menu summary exclude it. Aims displays zero only for a measured zero.

The passive `--refresh` path writes private, versioned `usage-observations.json`, separate from routing/login marks in `state.json`. It never rewrites that routing file or `config.json`. Current readers combine observations only for the matching profile registration; login, logout, removal and recreation invalidate them. Native window updates retain API-only model groups and reset inventories with a conservative timestamp for the oldest contributing data. A native check without quotas keeps the prior measurement for the same known identity; an older successful observation cannot erase a newer native failure. Native account corrections fence in-flight reads and invalidate observations for the previous email or workspace. Losing known email/workspace metadata also requires a fresh observation. New cache replacements enforce owner-private permissions and ACLs, while nonregular or symlinked cache paths are kept for inspection. Optional cache cleanup never blocks login, logout or profile removal; doctor reports ignored stale rows. Earlier unbound cache rows require a fresh free usage read and are kept until replaced. A local cache update or reminder edit does not clear a failed provider-refresh indicator. Damaged or newer observation formats are kept, reported by the app and `aims doctor --check`, and never overwritten by refresh or doctor. Credentials and history are not copied or migrated by this bookkeeping.

Finder does not load shell exports. For a custom `AIMS_HOME`, select the existing folder in the app's Settings; the selected data location stays in Settings. A custom home inherited on the first launch is remembered. Additional CLI folders can be entered one per line, including Go/Cargo/npm or version-manager paths. No shell startup script is run, and changing the data location never moves files.

The installed Codex CLI 0.177.3 protocol was inspected with `app-server generate-ts --experimental`. It documents that the reset-credit detail list may be absent or capped, and that `availableCount` is independent of the list length. Other Codex versions may not report this field. Additional quota buckets are for display and do not alter the existing main-account failover decision.

OpenAI distinguishes [banked, automatic promotional and purchased resets](https://help.openai.com/en/articles/20001498-how-resets-work-in-codex) from scheduled usage refreshes. Promotional resets have no guaranteed schedule; aims does not predict a future grant or redeem an available one. Google's [native quota command](https://antigravity.google/docs/cli/commands/usage) reports model groups that share limits. Kiro's [billing documentation](https://kiro.dev/docs/billing/) describes renewal at the next billing cycle; that URL uses the canonical trailing slash because the slashless URL redirects. OpenCode's [budget documentation](https://opencode.ai/docs/console/budgets) distinguishes overlapping budget policies, and its [API schema](https://opencode.ai/docs/api) reports their individual reset timestamps. The app uses the returned timestamp rather than constructing a billing date.

## Usage history

Claude Code's status line reports the numbers of its own session's last answer, so an idle session repeats old ones. aims keeps the higher percentage of one period, ignores a period that has ended and keeps a running window the report leaves out. A status line lifts a limit mark only with a period that ends after it.

For the app's trend lines, aims keeps the last 14 days of each window's percentage in private, versioned `AIMS_HOME/usage-history.json` (normally `~/.aims/usage-history.json`). Each point is a Unix time and a percent used, at most one per window per hour (the latest time with that hour's peak), plus a new point when the window resets. Rows are keyed by provider and profile label or meter row ID; no e-mail, tenant, credential, prompt or conversation data is stored. Status-line reports, `--refresh`, live checks and meter refreshes add points after their own cache write succeeds. A busy history file skips the point instead of delaying a launch or the status line.

Every write drops points older than 14 days, a profile's rows after it is removed, recreated or logged out, and the rows of a previous account after a login or account change. The file stays under 1 MiB by dropping the oldest points first. Damaged or newer formats are kept, never overwritten, and reported by `aims doctor --check`. `aims usage --json --history` adds a `history` object to the snapshot: `"<provider>/<rowId>": {"<window id or label>": [[unixSeconds, percent], ...]}`, oldest first; the schema version is unchanged and other output stays the same. To delete the history, remove the file; it starts again with the next reading. `aims clean` and `aims wipe` remove it.

## JSON and custom reminders

The snapshot has `schemaVersion: 1`, `generatedAt`, ordered `providers`, and `customResets`. Each provider can include `refreshInterval`, the bulk refresh minimum in seconds. Rows retain their own `observedAt`, windows, optional banked-reset balance, and errors. `ageSeconds` is how old the reading was at `generatedAt`, and `refreshDue: true` marks a row without a reading or with one older than `refreshInterval`. `loginEndsAt` is when a Claude login ends unless the account logs in again. `models` lists the models that share a row's windows; Antigravity reports them for its groups, so one model running out means the others in the list have too. `bankedResets: null` means unavailable; `{ "available": 0, "credits": null }` means a reported empty inventory without details. A detail list shorter than the reported inventory is labeled incomplete. `noExpiry: true` means the provider explicitly reported a non-expiring reset; an absent expiry alone stays unknown. `pctUnknown: true` means a numeric usage ratio is unavailable, including a zero-dollar budget. This is different from zero percent usage. A provider or row with an `error` also has an `errorKind`: `signIn` (sign in to the tool), `update` (update the tool), `unsupported` (this tool version or plan does not report usage here) or `failed` (anything else). Clients should treat an unknown or missing kind as `failed`.

```sh
aims usage --refresh --json
aims usage --refresh --force --json
aims usage agy --json
aims usage reset add codex personal --at 2026-12-01T09:00:00+03:00 --label 'Check reset'
aims usage reset remove REMINDER_ID
```

Custom reminders use a separate private file, `AIMS_HOME/usage-reminders.json`. Damaged or newer reminder formats are retained and reported; they do not suppress other usage data. To repair a malformed file, preserve a copy and correct its JSON. Removing the macOS app does not remove reminders, aims configuration, logins, sessions or history.

## Login probe resource controls

Quota Refresh sends no model prompt. An explicit Claude live login check or due-login keepalive uses the native `haiku` alias, low effort, one turn and a 64-output-token limit. It offers no tools or MCP servers, disables hooks and session persistence, and starts in a fresh temporary working directory. Automatic API retries and the retry watchdog are disabled for this check. Thinking is disabled on models that permit it; newer Haiku models still use adaptive thinking at low effort.

These controls live only in the child's environment and inline settings, including when the parent or saved settings request higher effort. The native CLI retains ownership of authentication renewal; aims does not change saved conversation models, effort or prompts. This is a small model-access check, not a measurement of every model's quota. Tests use fake providers and spend no model tokens. Codex login/limit checks use its account API without a model turn.

## CLI compatibility and update ownership

Quota refresh, authentication keepalive and software upgrades are separate operations. The login keepalive runs hourly through the native tools and renews due logins; it does not redeem a quota reset. `aims upgrade` updates the standalone aims installation through its owner. Provider CLIs keep their own installers/updaters, and a running native process keeps the version it started with.

New provider releases can change commands and data contracts. The adapters are checked with fixtures and selected installed native versions; CI does not claim live authentication/usage coverage for every future CLI release. Invalid replies retain failures or unknown data rather than creating zero usage. Codex's required `usedPercent` field is checked for presence: explicit zero is known zero, while a missing/null/renamed value is unknown, including model/feature groups.

The development app and standalone aims may be different versions. Older aims cannot read the new passive-observation cache; its whole-file state writes cannot erase the app's separate reset/group observations. Old state writers can omit identity revision fields, making the app require a fresh free usage read instead of borrowing an uncertain measurement. Old configuration writers can still omit newer registration/removal metadata, so align the standalone CLI and scheduled keepalive through their supported release paths before production use. App refresh does not rewrite or upgrade the standalone CLI, provider CLIs or existing sessions.

## Application updates

Aims Usage includes pinned Sparkle 2.10.1 support. Signed release builds with a configured HTTPS update feed and public verification key offer **Check for Updates…** in More and Settings → General. Automatic checks are on by default and still ask before installing; automatic installation and system profiling default to off. `aims upgrade` also replaces an app that has fallen behind, including copies from before the app had an updater, and any aims command run in a terminal updates an app older than aims in the background (`AIMS_NO_APP_UPDATE=1` turns that off). The menu, Edge Dock and bundled aims update together. A custom aims executable or the provider CLIs still update through their own installers.

The Homebrew cask `aims-usage` installs the same `Aims Usage.app`, with no separate command link or profile/login cleanup; an existing CLI keeps its installer ownership.

Development and fixture preview builds have no update channel. Removing or updating the app does not remove aims data, logins, reminders or history.

Failed provider commands retain the previous reading and its original observation time. Non-empty stdout from a non-zero native CLI exit is not accepted as fresh quota data. Claude status-line cache updates also recognize removed windows and changed unknown/blocked/reset metadata; a removed allowance does not linger merely because another window is unchanged.
