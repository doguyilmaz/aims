---
title: Local analytics
description: Token history, account capacity, reference pricing and budgets on this machine.
weight: 29
---

Open **Settings → Analytics → Activity** and choose **Enable local analytics**, or run `aims tokens enable`. Collection starts off. Enabling imports available local logs. It never starts a chat or requests provider usage. Existing quota Refresh has its own [sources and schedule](../usage-data).

## Explore activity

The timeline uses local calendar days. **Month** starts on the first of the month. **30d** includes today and 29 previous days. **90d** and **1y** (365 days) use a calendar with Monday at the top and one column per week. The color scale runs up to the busiest day in that selection. Gray means no measurement for the selected unit. Blank corners fall outside the chosen range. Hover over a day for a floating tooltip with recorded tokens, cache share and estimated API equivalent when available. The date range and color scale stay in place. Moving away hides the tooltip. Clicking a day does not pin it. The green strip combines all providers. A provider filter uses that provider’s chart color. Hover a share bar for the percentage of the selected total. Select a provider, choose a grouping and expand a row for the breakdown.

Choose **Kiro** to see recorded credits used, the average per measured day and the number of days covered. Expand **Daily breakdown** for individual dates. Days without positive metering are excluded from the average. If both units are recorded, switch between **Credits** and **Tokens**. In a mixed report, All providers keeps token totals separate from Kiro credits in Token details. Local records may cover only part of plan usage. In Capacity, select Kiro to see the last provider reading above local usage for today, the last 14 days and the month so far. Hover over the daily strip in Activity or Capacity for the date and recorded credits. Conflicting credit amounts for the same turn are excluded and flagged as skipped.

The menu overview links to Analytics. **Edge Dock → Behavior → Show tokens and credits in Dock details** is on by default. Before local analytics is enabled, a chart shortcut opens Activity without enabling collection. Turning it off hides the entire row in both hover and pinned details without changing collection. For tools with token support the row opens Activity for that provider across all accounts. Hover and pinned details show the same **14d** total and daily strip through today. Pinning keeps the panel open. The last tile is today. Point at a tile for the exact date and count in the footer. The row opens the same period in Activity. A retained report from a previous day shows its end date. A star marks partial coverage. Kiro prioritizes recorded credit usage for the same 14 days. The optional JSON field `DockKiroCredits` follows local days from oldest to newest regardless of the Activity filter. Older CLI versions may provide only today’s credits. With no recent data the shortcut stays available. Mini shows only the compact row. Quota charts in the overview and standard details show sample time and percentage on hover.

```sh
aims tokens enable
aims tokens today
aims tokens --days 14 --provider kiro
aims tokens week --group account
aims tokens month --group model
aims tokens --days 30 --provider codex --group session --json
aims tokens --days 90 --group project --cached
aims tokens --health
```

The service returns version 1 JSON. Days, Groups and Total follow the requested activity selection. Today, Month, Dock, alerts, plans, live sessions and capacity are global. Use Records to distinguish missing data. A null APIUSD or Hit means no usable estimate. Partial pricing covers only measured, priced records. Stats exposes changed files, skipped records, duplicates, unavailable sources and whether the report was reused. LastRecord is the latest measured event for the selected provider in Unix milliseconds. It can predate the selected range. Zero means no observation. The scan time tells you when the app checked, even if there was no new activity. `--cached` skips provider log scans. `Stats.Retained` counts sources that disappeared after import, separately from unreadable files. Import progress is saved across completed files and at complete record boundaries in large append-only logs. An interrupted scan resumes on refresh.

The account timeline returns up to 200 recent changes within the selected days, including verified sessions still running from earlier days. The provider filter applies before this limit. Use `--event-provider` to select a separate timeline provider, or `--event-provider all` to show every provider alongside filtered activity. `EventsOmitted` counts earlier changes in that period. Use `--event-limit 0` for the entire range, or `--event-limit -1` for the full retained journal. These limits affect only the displayed timeline.

The input total includes cache reads and writes exactly once. Reasoning is a reported subset of output. Aims never turns token counts into subscription quota. Local usage can miss other machines, deleted logs, unsupported formats or records written without counters. Claude and Codex logs are the main sources. Grok needs completed turn counters. Kiro needs measured CLI session turns. `KiroCredits` in the total, daily and monthly summaries is the sum of explicitly metered credit entries. Credits can exist without tokens. No API cost or token count is inferred from them. Empty counters appear separately under `Stats.UnmeasuredKiro` and never count as zero usage. OpenCode reads legacy JSON and checkpointed local databases when the system SQLite client is available. Antigravity reads checkpointed CLI conversation databases under `~/.gemini/antigravity-cli/conversations` using system SQLite. Records need an individual event timestamp and response ID. `Stats.UnverifiedAgy` counts excluded metadata entries, some of which can overlap measured steps. It is not a count of missing requests. The model and price can be unknown even for a measured response.

Capacity counts ready Claude and Codex accounts across providers, combining matching identities. Within a single provider it counts ready profiles. Limited readings can reflect a threshold or cooldown. Other providers report measurements without participating in automatic switching.

Live entries in `aims tokens --json` include PID, Started, a hashed Session identifier, nullable Tokens, LastTokenAt and Partial. These counters cover direct records from this launch and conversation with unambiguous ownership. They span verified account switches. The process ID alone cannot establish ownership. The Overview and Capacity views use this data without contacting the provider.

## Capacity

Quota rows show the tightest reported window, reset, source and observation age. The provider filter scopes quota readings, ready count, live sessions and the account timeline together. Integration checks still cover all providers. Expand the first four readings to see every row. Choose a provider in Activity and select **View capacity** to jump to its quota rows. Stale readings cannot make a profile ready. The ready count describes eligible Claude and Codex profiles from the cache and can differ from a new login check. Usage speed and projected exhaustion appear only with enough recent data. These estimates have no effect on failover. Live output rate includes pauses between completed records. The context estimate uses the last measured request against a known window. Agent records count observed requests, not unique agents.

Aims records the profile and transition time when a supervised session identifies its conversation. The timeline distinguishes starts, resumes, requested moves, policy moves and limit handling. For Claude and Codex, a shared folder cannot prove ownership. Grok and OpenCode can attribute usage to an isolated Aims profile after its current registration or login began. When OpenCode records both start and completion times, both must fall after the latest profile login. Older registrations without a login timestamp start at the first verified scan. A profile identifies where the turn was recorded. It cannot confirm which payment method was charged. Native or shared stores, ambiguous copies and unverified older activity stay unassigned. Kiro and Antigravity records currently lack individual account proof. `UnassignedTokens` is included in the selected total. Plans with uncertain evidence appear in `UncertainPlans` instead of `Idle`. Static integration checks cover CLI discovery, cached access errors, sharing, T3 routing, MCP registration and plugin paths. They never repair settings.

## Budgets

Set the daily token budget, monthly API reference budget and long-turn duration under **Analytics → Budgets**. Zero disables that threshold. Enable notifications separately to receive budget alerts and quota recovery for a matching observed registration while the app runs. A recovery requires the same registration and a complete, unchanged set of quota windows. If a Codex reset is unclear, Aims waits for a second fresh positive observation. A spike compares an hour against the prior six hours. A cache drop needs a 25-point decrease. Both require at least three recent and twelve earlier records.

```sh
aims tokens settings --daily 300000 --monthly 75 --long 120
aims tokens plan --account claude/work --fee 20 --extra 5 --renewal 2027-01-01
aims tokens plan --account claude/work --remove
```

Fees, credit purchases and renewal dates are manual entries. The app does not purchase, renew, redeem or cancel anything. A plan with no matched activity in 30 days may have unassigned usage. Missing sources and skipped records affect the provider they belong to. Records without a usable date use the source modification time when available. API equivalent is an estimate at reference rates for supported models. An asterisk marks partial pricing. A budget alert can be late or absent when prices are missing. Aims uses only verified snapshot aliases, including [Haiku 4.5](https://platform.claude.com/docs/en/models/haiku-4-5/overview). Activity shows how many records have a price. A dash means the estimate is unavailable. This is independent of your bill and provider-reported credits. If macOS rejects a notification, active alerts are retried on the next scan.

## Privacy and removal

The private `analytics` directory inside the Aims data folder holds settings, the token index and a separate account timeline. No prompt or answer text is saved. Only counters, timestamps, model and profile labels, opaque identifiers and optional project labels are retained. Project names are hidden initially. Turning them on stores the folder basename with a short hash. The scanner reads changed source records and rebuilds the index when privacy settings change. Changed files update only their index partitions. Repeated identical queries can reuse an activity summary. Account evidence, new source stamps, calendar and alert boundaries expire it. Quota status is evaluated separately on each read. The app checks approximately every five minutes. While the overview is open it checks sessions every 15 seconds and can scan local usage once a minute during activity. Active Analytics views and wake events can also request local updates. Capacity checks every 30 seconds while visible and active. Interrupt a terminal scan with Control-C. Aims saves completed work on a best-effort basis, including complete records in long JSONL files on systems with stable file identities. During a rebuild the previous complete reading stays available until its replacement is ready. Changing project visibility keeps account registration evidence. Clearing history removes that evidence.

```sh
aims tokens settings --hide-projects=false
aims tokens settings --hide-projects=true
aims tokens disable
aims tokens clear
```

Disable pauses collection. Clear stops it and removes indexed history and account intervals. It leaves original logs, plans, budgets and provider accounts untouched. Enabling again imports available logs, without reconstructing missing account evidence. Use **Providers → Request a provider** to review a prefilled GitHub issue. You decide whether to submit it.
