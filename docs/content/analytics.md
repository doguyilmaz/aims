---
title: Local analytics
description: Track token usage by model, project, session, account or app. Check cache hit rates, estimated API costs and budgets using local logs.
weight: 29
---

Open **Settings → Analytics → Activity** and choose **Enable local analytics**, or run `aims tokens enable`. Aims reads existing logs on this computer. It saves counters without prompts or replies. Enabling analytics makes no model or quota requests.

Select a page below to see sample data. Open any image at full size.

{{< usage-preview "analytics" >}}

## Explore activity

Choose a provider and a date range, then group by model, project, session, account or app. Expand a row for details. **30d** includes today and the previous 29 local days. **Month** starts on the first of this month.

- **90d** and **1y** show a calendar. Each column starts on Monday. Darker cells mean more usage relative to the busiest day in the selection. Gray means no measurement. Blank corners fall outside the range.
- **Kiro** shows measured credits, the average per measured day and days covered. **Daily breakdown** lists dates. Switch to **Tokens** when both units are available. An empty credit reading never counts as zero.
- **Unassigned** means Aims couldn’t prove which account used the tokens. These records still count toward the total.
- **App** shows what each app or orchestrator used, with Claude Code and Codex together. **Terminal** is `claude` or `codex` run by hand, **Headless** is `claude -p` or `codex exec`, and **Agent SDK** is an app that gave no name of its own. A Codex conversation counts for the app it was started in. Other tools do not record an app and stay **Unknown**.
- **API equivalent** estimates what the measured usage would cost at reference prices. Your actual bill depends on your plan. A star indicates incomplete pricing. A dash means no estimate is available.

### Dock details

Hover over a provider or click to pin it. The **14d** strip includes today, at the right. Hover over a cell for its date and value. Select the strip to open Activity for that provider across accounts. Kiro shows credits first. Mini keeps the compact total.

To hide the strip and shortcut, turn off **Edge Dock → Behavior → Show tokens and credits in Dock details**. Collection continues. The shortcut can also open Activity before you enable collection.

### Terminal reports

```sh
aims tokens enable
aims tokens today
aims tokens --days 14 --provider kiro
aims tokens week --group account
aims tokens month --group model
aims tokens month --group app
aims tokens --session <conversation id>
aims tokens --days 30 --provider codex --group session --json
aims tokens --days 90 --group project --cached
aims tokens --health
```

`--session` reports one conversation and the agents it started, by the ID its own tool gives it or the short one from `--group session`. It covers the whole conversation unless you choose a period. To show these numbers in another app, see [Show tokens and cost in an app](../other-apps#show-tokens-and-cost-in-an-app).

## Capacity

Use **View capacity** in Activity to check the selected provider. Each row shows its tightest quota, reset time, data source and age. Expand the first four readings to see every account. The filter also applies to live sessions and the account timeline.

**Ready** counts eligible Claude and Codex accounts from current readings. The combined view counts matching identities once. A single provider view counts profiles. Other tools show usage only. Use **Health → Check sign-ins** for a fresh login check.

Aims estimates time to the limit only with enough recent data. Forecasts never trigger a switch. Output speed includes pauses. Context uses the last measured request and a known window size. Agent counts represent requests.

### Which account gets the tokens?

The timeline records starts, resumes and account changes once Aims identifies a supervised conversation. It shows when the session moved and whether a user request, a rule or a limit triggered the move.

| Provider | Evidence for an account |
| --- | --- |
| Claude Code and Codex | A supervised session links a conversation to a profile for a specific time interval. A shared folder alone is insufficient. |
| Grok and OpenCode | A turn belongs to an isolated Aims profile after registration or login. If OpenCode records both start and finish times, both must follow that login. For older profiles with no timestamp, evidence starts at the first verified scan. |
| Kiro and Antigravity | The local counters lack account evidence. Their usage stays **Unassigned**. |

Shared stores without session evidence, conflicting copies and unverified older records also stay **Unassigned**. The total includes `UnassignedTokens`. A profile identifies where a turn ran, but cannot confirm who paid. If evidence is incomplete, Aims lists a plan under `UncertainPlans` instead of `Idle`.

Use `aims tokens --health` to inspect CLI discovery, cached access errors, sharing, T3 routing, MCP registration and plugin paths. This check leaves settings unchanged.

## Budgets

Set a daily token limit, a monthly API estimate or a long-turn duration under **Analytics → Budgets**. Set a threshold to zero to turn it off. Enable notifications separately. Aims checks alerts while the app runs and retries active alerts on the next scan if macOS rejects delivery.

- **Quota recovery** requires the same account registration and a complete, unchanged set of quota windows. After an unclear Codex reset, Aims waits for a second fresh reading with capacity.
- **Usage spike** compares the last hour with the previous six hours.
- **Cache drop** requires a decrease of 25 percentage points. Both spike and cache alerts need at least three recent and twelve earlier measurements.

```sh
aims tokens settings --daily 300000 --monthly 75 --long 120
aims tokens plan --account claude/work --fee 20 --extra 5 --renewal 2027-01-01
aims tokens plan --account claude/work --remove
```

Enter fees, extra credits and renewal dates manually. Aims never buys credits or changes a subscription. A plan with no matched activity in 30 days may still have unassigned usage.

**Check pricing coverage before relying on a budget alert.** Activity shows the number of priced records. Missing prices can delay or prevent an alert. Only supported models and verified aliases such as [Haiku 4.5](https://platform.claude.com/docs/en/models/haiku-4-5/overview) contribute to the estimate. Provider credits and your actual bill are separate.

## Privacy and removal

Aims keeps settings, the token index and an account timeline in the private `analytics` directory inside its data folder. It stores counters, timestamps, model and profile labels and opaque identifiers. Project names start hidden. Showing them saves the folder name and a short hash.

- **Scanning** updates only changed parts of the index. Changing project visibility rebuilds it and keeps account evidence. The previous complete reading stays available during a rebuild.
- **Refresh** normally runs about every five minutes. With the overview open, sessions update every 15 seconds and local activity can update once a minute. Capacity checks every 30 seconds while active. Opening Analytics or waking the Mac can trigger a scan.
- **Cache** reuse ends when account evidence, source files, calendar periods or alert windows change. Aims evaluates quotas separately on each read.
- **Cancel** a terminal scan with Control-C. Aims tries to save progress, including complete records in long JSONL files on systems with stable file identities.

```sh
aims tokens settings --hide-projects=false
aims tokens settings --hide-projects=true
aims tokens disable
aims tokens clear
```

Disable pauses collection. Clear stops it and removes indexed history and account intervals. It leaves original logs, plans, budgets and provider accounts untouched. Enabling again imports available logs, without reconstructing missing account evidence. Use **Providers → Request a provider** to review a prefilled GitHub issue. You decide whether to submit it.

## Reading the JSON

Use `aims tokens --json` for the version 1 report. Add `--cached` to skip log scans.

| Field | Meaning |
| --- | --- |
| `Days`, `Groups`, `Total` | Selected period and provider. Today, month, Dock, alerts, plans, live sessions and capacity stay global. |
| `Session` | Set with `--session`: the hashed identifier of the conversation. `Provider` is then its tool, every number is about that conversation, and capacity, plans and alerts are left out. |
| `Records` | Number of measurements. An empty selection does not prove zero usage. |
| `APIUSD`, `Hit` | Estimated API equivalent and cache hit rate. A null value means unavailable. |
| `LastRecord` | Most recent event for this provider in Unix milliseconds, possibly before the selected range. Zero means none. The scan time records when Aims checked. |
| `Stats` | Changed, skipped, duplicate and unavailable sources, plus cache reuse. `Retained` counts missing sources whose history is still available. |
| `DockKiroCredits` | Daily credits from oldest to newest, independent of Activity filters. Older versions may report only today. |

The account timeline returns up to 200 recent changes within the selected days, including verified sessions still running from earlier days. The provider filter applies before this limit. Use `--event-provider` to select a separate timeline provider, or `--event-provider all` to show every provider alongside filtered activity. `EventsOmitted` counts earlier changes in that period. Use `--event-limit 0` for the entire range, or `--event-limit -1` for the full retained journal. These limits affect only the displayed timeline.

### What counts as usage?

Input includes cache reads and writes once. Reasoning is a subset of output. The history that a fork copies counts once, for the conversation it came from. When Claude consults a second model inside a reply, those tokens count for that model at its own price. Tokens never determine subscription quota. Other machines, deleted logs and unsupported formats can leave gaps. Missing sources and skipped records affect their own provider. For records without usable dates, Aims uses the source modification time when available.

| Provider | Local source and limits |
| --- | --- |
| Claude Code and Codex | Session logs with token counters, including older Codex conversations that Codex has compressed (`.jsonl.zst`). |
| Grok | Completed turns with counters, in `sessions` and, since Grok 2, `agent-host/sessions` below `~/.grok` or `GROK_HOME`. Turns without an ID are skipped, because an older log can have them too. |
| Kiro | Measured CLI turns in `~/.kiro/sessions`, and in `KIRO_HOME` when it is set. Sessions of Kiro CLI 3 record credits without tokens. `KiroCredits` sums explicit credits in total, daily and monthly reports. Aims never converts credits to tokens or API cost. Empty counters appear under `Stats.UnmeasuredKiro`. |
| OpenCode | Legacy JSON and databases, also while OpenCode is running. Aims opens a database read-only and changes none of its files. Database reads require the system SQLite client. |
| Antigravity | Checkpointed CLI databases in `~/.gemini/antigravity-cli/conversations`, read with system SQLite. Each record needs an event timestamp and response ID. Model and price may be unknown. |

`Stats.UnverifiedAgy` counts excluded metadata entries. Some overlap measured steps, so the number cannot tell you how many requests are missing.

### Live sessions

Live entries in `aims tokens --json` include PID, Started, a hashed Session identifier, nullable Tokens, LastTokenAt and Partial. These counters cover direct records from this launch and conversation with unambiguous ownership. They span verified account switches. The process ID alone cannot establish ownership. The Overview and Capacity views use this data without contacting the provider.
