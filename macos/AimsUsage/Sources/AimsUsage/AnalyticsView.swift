import SwiftUI

struct AnalyticsView: View {
    let model: UsageModel
    let page: SettingsPage
    var openCapacity: (() -> Void)?
    var openActivity: (() -> Void)?
    var showingSearchResults = false
    @State private var showClear = false
    @State private var showSettings = false
    @State private var showPlan = false
    @State private var plan = TokenReport.Plan()
    @State private var limit = 10
    @State private var creditLimit = 14
    @State private var expandedQuota = false
    @State private var liveLimit = 4
    @State private var eventLimit = 5
    private var store: AnalyticsStore { model.analytics }
    private var sample: Bool { model.fixtureURL != nil || model.isDemo }

    private func run(_ args: [String] = [], cached: Bool = false) {
        Task { await store.load(model, args, cached: cached, health: page == .capacity) }
    }
    private func date(_ at: Int64) -> String {
        guard at > 0 else { return "—" }
        return Date(timeIntervalSince1970: Double(at) / 1000).formatted(date: .abbreviated, time: .shortened)
    }
    private func age(_ at: Int64) -> String {
        guard at > 0 else { return "No reading" }
        return Date(timeIntervalSince1970: Double(at) / 1000).formatted(.relative(presentation: .numeric))
    }

    var body: some View {
        Form {
            if let error = store.error {
                Section { Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.orange) }
            }
            if let r = store.report, r.Settings.Enabled {
                switch page {
                case .capacity: capacity(r)
                case .budgets: budgets(r)
                default: activity(r)
                }
            } else if store.busy {
                Section {
                    HStack {
                        ProgressView().controlSize(.small)
                        Text("Reading local usage…")
                    }
                }
            } else {
                Section {
                    VStack(alignment: .leading, spacing: 10) {
                        Label("Local token history", systemImage: "chart.bar.xaxis").font(.title3.bold())
                        Text(
                            "Measure usage from existing local logs. Aims stores counters, model names and hashed session IDs on this Mac. Project names are hidden by default. No model requests or sign-ins."
                        )
                        .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                        Button("Enable local analytics") { run(["enable"]) }.buttonStyle(.borderedProminent)
                    }.padding(.vertical, 8)
                    Button("Clear local history…", role: .destructive) { showClear = true }
                }
            }
        }.formStyle(.grouped).activityTooltips().disabled(store.busy)
            .toolbar {
                if #available(macOS 26, *) {
                    ToolbarItem { refreshButton }
                        .sharedBackgroundVisibility(.hidden)
                } else {
                    ToolbarItem { refreshButton }
                }
            }
            .onChange(of: store.days) { creditLimit = 14 }
            .task(id: page == .capacity ? "capacity/" + store.capacityFilter : page.rawValue) {
                if page == .capacity {
                    expandedQuota = false
                    liveLimit = 4
                    eventLimit = 5
                    await store.loadCapacity(model)
                } else if store.report?.Settings.Enabled != true {
                    await store.load(model, cached: store.report != nil)
                }
                guard !sample else { return }
                while !Task.isCancelled {
                    do { try await Task.sleep(for: .seconds(30)) } catch { return }
                    guard NSApp.isActive, NSApp.keyWindow != nil, store.report?.Settings.Enabled == true,
                          !store.busy else { continue }
                    if page == .capacity {
                        let active = store.report?.Live.contains { $0.State == "running" } == true
                        await store.load(model, cached: !active, health: true)
                    } else if store.report?.Live.contains(where: { $0.State == "running" }) == true {
                        await store.refreshVisible(model)
                    }
                }
            }
            .alert("Clear local analytics?", isPresented: $showClear) {
                Button("Cancel", role: .cancel) {}
                Button("Clear history", role: .destructive) { run(["clear"]) }
            } message: {
                Text(
                    "Stops collection and removes the index and account timeline. Plans, budgets and original provider logs remain. Enabling again imports available logs."
                )
            }
            .sheet(isPresented: $showSettings) {
                if let prefs = store.report?.Settings { BudgetEditor(prefs: prefs) { run($0) } }
            }
            .sheet(isPresented: $showPlan) { PlanEditor(plan: plan) { run($0) } }
    }

    private var refreshButton: some View {
        let size = SettingsWindowMetrics.toolbarControlHeight
        return Button { run() } label: {
            ZStack {
                if store.busy {
                    ProgressView().controlSize(.small)
                } else {
                    Image(systemName: "arrow.clockwise")
                }
            }
            .frame(width: size, height: size)
            .modifier(SettingsToolbarSurface(shape: Circle(), interactive: true))
        }
        .buttonStyle(.plain)
        // Preserve the search field's position while the results cover this page.
        .disabled(store.busy || showingSearchResults)
        .opacity(showingSearchResults ? 0 : 1)
        .accessibilityHidden(showingSearchResults)
        .accessibilityLabel(store.busy ? "Refreshing" : "Refresh")
        .help("Read new local records without contacting providers")
    }

    @ViewBuilder private func activity(_ r: TokenReport) -> some View {
        @Bindable var store = store
        let credits = r.prefersCredits && (!store.preferTokens || r.Total.Records == 0)
        Section {
            VStack(alignment: .leading, spacing: 16) {
                HStack {
                    Picker(
                        "Provider",
                        selection: Binding(
                            get: { store.provider },
                            set: {
                                store.preferTokens = false
                                store.provider = $0
                                run(cached: true)
                            })
                    ) {
                        Text("All providers").tag("")
                        ForEach(["claude", "codex", "grok", "kiro", "opencode", "agy"], id: \.self) { id in
                            Text(AnalyticsLabel.provider(id)).tag(id)
                        }
                    }.labelsHidden().fixedSize()
                    if r.prefersCredits && r.Total.Records > 0 {
                        Picker("Measurement", selection: $store.preferTokens) {
                            Text("Credits").tag(false)
                            Text("Tokens").tag(true)
                        }.labelsHidden().fixedSize().help("Choose local credit usage or measured tokens.")
                    }
                    Spacer(minLength: 4)
                    ActivityPeriodPicker(days: store.days, provider: store.provider) {
                        store.days = $0
                        run(cached: true)
                    }
                }
                if credits, let amount = r.Total.creditText {
                    HStack(spacing: 12) {
                        stat("Kiro credits used", amount, "Local metering only. Your plan balance and bill are separate.")
                        if r.Days.count > 1 {
                            stat("Per measured day", r.averageCreditText ?? "—", "Average across days with recorded credit usage.")
                            stat("Days measured", "\(r.measuredCreditDays.count) / \(r.Days.count)", "Days without metering are excluded from the average.")
                        } else {
                            Text("Recorded locally · \(r.Through)").font(.callout).foregroundStyle(.secondary)
                        }
                    }
                    if r.Days.count > 1 { TokenTimeline(report: r, unit: .credits) }
                } else if r.Total.Records > 0 {
                    HStack(spacing: 12) {
                        stat(
                            "Tokens", r.Total.amount,
                            "\(r.Total.Tokens.formatted()) total, including cache reads and writes")
                        stat(
                            "Cache hit", r.Total.hitText ?? "—",
                            "Cache reads as a share of all input, including writes.")
                        stat(
                            "API equivalent", r.Total.price,
                            r.Total.priceHint
                        )
                    }
                    if r.Days.count > 1 {
                        TokenTimeline(report: r, unit: .tokens)
                    }
                } else {
                    Label(r.emptyReason, systemImage: "chart.bar.xaxis")
                        .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                }
            }.padding(.vertical, 6)
            if credits && r.Days.count > 1 {
                DisclosureGroup("Daily breakdown") {
                    let days = r.measuredCreditDays
                    let peak = days.compactMap(\.KiroCredits).max() ?? 0
                    ForEach(Array(days.reversed().prefix(creditLimit)), id: \.Name) { day in
                        HStack(spacing: 18) {
                            Text(day.Name)
                            if let value = day.KiroCredits, peak > 0 {
                                UsageTrack(fraction: value / peak, color: AnalyticsPalette.tint("kiro"))
                                    .accessibilityHidden(true).help("Relative to the highest measured day in this period.")
                            }
                            Text(day.creditText ?? "—").frame(minWidth: 66, alignment: .trailing)
                        }.monospacedDigit()
                    }
                    if days.count > creditLimit { Button("Show older days") { creditLimit += 14 } }
                }
            }
            if !credits && r.Total.Records > 0 {
                DisclosureGroup {
                    tokenDetails(r.Total)
                    if r.Provider.isEmpty, let credits = r.Total.creditText {
                        LabeledContent("Kiro credits used", value: credits)
                            .help("Kiro credits are separate from tokens and API estimates.")
                    }
                } label: {
                    HStack {
                        Text("Token details")
                        Spacer()
                        Text("\(r.Total.Records.formatted()) records").foregroundStyle(.secondary).monospacedDigit()
                    }
                }
            }
            if !credits && !r.Provider.isEmpty, let credits = r.Total.creditText {
                LabeledContent("Kiro credits used", value: credits)
                    .help("Kiro credits recorded during this period, separate from API estimates.")
            }
        } footer: {
            HStack(spacing: 6) {
                if let stats = r.Stats, stats.LastRecord > 0 {
                    Text("Last local record \(age(stats.LastRecord))" + (sample ? " · Preview" : ""))
                        .lineLimit(1)
                        .help("\(date(stats.LastRecord)) · \(stats.Duplicates.formatted()) duplicates removed across all local sources.")
                }
                if !sample, let time = store.measuredAt {
                    Text((r.Stats?.LastRecord ?? 0 > 0 ? "· " : "") + "Local scan \(time.formatted(.dateTime.hour().minute()))")
                }
                Spacer(minLength: 0)
                if !r.Provider.isEmpty, let openCapacity {
                    Button("View capacity →") {
                        store.capacityFilter = r.Provider
                        openCapacity()
                    }.buttonStyle(.link)
                }
            }
            if let stats = r.Stats, stats.partial {
                Label("Across all sources · \(stats.Skipped.formatted()) skipped · \(stats.Unavailable.formatted()) unavailable",
                      systemImage: "exclamationmark.triangle")
                    .help("Some measurements could not be read. These counts cover all sources and dates.")
            }
            if let summary = r.Stats?.retentionSummary {
                Text(summary)
                    .help("Only records read before the files disappeared are included. They stay in totals until they expire.")
            }
            if (r.Provider.isEmpty || r.Provider == "agy"), (r.Stats?.UnverifiedAgy ?? 0) > 0 {
                Text("Partial Antigravity history · only timed responses with verified IDs are included.")
            }
            if credits {
                Text("Only days with recorded credit usage are included. Plan totals can differ.")
            } else if (r.Provider.isEmpty || r.Provider == "kiro"), (r.Stats?.UnmeasuredKiro ?? 0) > 0 {
                Text("Kiro · Some local records have credits or activity without token counts.")
                    .help("Coverage across all indexed dates. Missing token counts are excluded.")
            }
            if !credits && r.Total.Unpriced > 0 {
                Text(r.Total.APIUSD == nil ? "API equivalent unavailable for this selection." :
                    "* API estimate covers \((r.Total.Records - r.Total.Unpriced).formatted()) of \(r.Total.Records.formatted()) records.")
                    .help(r.Total.priceHint + " Group by Model to see which entries have no verified price.")
            }
        }
        let tokenGroups = credits ? [] : r.Groups.filter { $0.Records > 0 }
        if !credits && !tokenGroups.isEmpty {
            Section {
                HStack(spacing: 10) {
                    Picker(
                        "Group by",
                        selection: Binding(
                            get: { store.group },
                            set: {
                                store.group = $0
                                limit = 10
                                run(cached: true)
                            })
                    ) {
                        ForEach(["provider", "model", "project", "session", "account", "app"], id: \.self) { id in
                            Text(id.capitalized).tag(id)
                        }
                    }
                    .labelsHidden().fixedSize().accessibilityLabel("Group by")
                    Spacer(minLength: 0)
                    Group {
                        Text("Share").frame(width: 68)
                        Text("Tokens").frame(width: 52, alignment: .trailing)
                        Text("Est. API").frame(width: 65, alignment: .trailing)
                            .help("Estimated API equivalent in USD. Actual charges depend on your plan.")
                    }.font(.caption).foregroundStyle(.secondary)
                }
                ForEach(Array(tokenGroups.prefix(limit)), id: \.Name) { item in
                    DisclosureGroup {
                        tokenDetails(item)
                    } label: {
                        HStack(spacing: 10) {
                            if r.Group == "provider" { ProviderMark(id: item.Name, size: 16) }
                            Text(AnalyticsLabel.group(item.Name, by: r.Group))
                                .lineLimit(1).truncationMode(.middle).help(item.Name)
                            Spacer()
                            TokenShare(item: item, report: r)
                            Text(item.amount).monospacedDigit().frame(minWidth: 52, alignment: .trailing)
                            Text(item.price).help(item.priceHint).monospacedDigit().foregroundStyle(.secondary).frame(
                                minWidth: 65, alignment: .trailing)
                        }
                    }
                }
                if tokenGroups.count > limit { Button("Show more") { limit += 20 } }
            } footer: {
                if r.Group == "account" {
                    Text(r.assignmentSummary ?? "Only activity with verified profile evidence is attributed.")
                        .help("Claude and Codex use supervised session times. Grok and OpenCode use isolated profile stores and login dates. Shared or ambiguous records stay unassigned.")
                } else if r.Group == "app" {
                    Text("Claude Code and Codex record the app a conversation was started in. Other tools stay Unknown.")
                        .help("Terminal is claude or codex run by hand. Headless is claude -p and codex exec. Agent SDK is an app that gave no name of its own.")
                }
            }
        }
        Section {
            Toggle(
                "Hide project names",
                isOn: Binding(get: { r.Settings.HideProjects }, set: { run(["settings", "--hide-projects=\($0)"]) })
            )
            .help("Rebuilds the index. When visible, only the folder name and a short identifier are stored.")
            HStack {
                Button("Pause analytics") { run(["disable"]) }
                Spacer()
                Button("Clear local history…", role: .destructive) { showClear = true }
            }
        } header: {
            Text("Local data")
        } footer: {
            Text(r.Notes.joined(separator: " ")).fixedSize(horizontal: false, vertical: true)
        }
    }

    private func stat(_ title: String, _ value: String, _ hint: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).foregroundStyle(.secondary).font(.callout)
            Text(value).font(.system(size: 23, weight: .semibold, design: .rounded)).monospacedDigit()
                .lineLimit(1).minimumScaleFactor(0.7)
        }.frame(maxWidth: .infinity, alignment: .leading).help(hint)
    }

    @ViewBuilder private func tokenDetails(_ m: TokenReport.Metric) -> some View {
        if (m.MissingCache ?? 0) > 0 {
            LabeledContent("Combined input", value: (m.Input + m.Read + m.Write).formatted())
            LabeledContent("Cache breakdown", value: "Incomplete")
        } else {
            LabeledContent("Uncached input", value: m.Input.formatted())
            LabeledContent("Cache read / write", value: "\(m.Read.formatted()) / \(m.Write.formatted())")
        }
        LabeledContent("Output", value: m.Output.formatted())
        LabeledContent("Of which reasoning", value: m.Reasoning > 0 ? m.Reasoning.formatted() : "—")
        LabeledContent("Subagent records", value: m.Agents.formatted())
        LabeledContent("Unpriced records", value: m.Unpriced.formatted())
    }

    @ViewBuilder private func capacity(_ r: TokenReport) -> some View {
        let filter = store.capacityFilter
        let rows = r.capacityRows(for: filter)
        let readings = model.capacityReadings(rows)
        let sessions = r.sessions(for: filter)
        let events = r.timeline(for: filter)
        Section {
            QuotaOrderPicker(model: model)
            if !rows.isEmpty && (filter.isEmpty || filter == "claude" || filter == "codex" || rows.count > 1) {
                CapacityOverview(report: r, filter: filter, rows: rows, live: sessions.count)
            }
            ForEach(Array(readings.prefix(expandedQuota ? rows.count : 4).enumerated()), id: \.offset) { i, item in
                if model.quotaOrder != .manual && !item.ranked && (i == 0 || readings[i - 1].ranked) {
                    Text("Not ranked · tightest limit shown").font(.caption).foregroundStyle(.secondary)
                }
                CapacitySummary(row: item.row, age: age(item.row.Observed))
            }
            if rows.count > 4 {
                Button(expandedQuota ? "Show fewer readings" : "Show all \(rows.count) readings") { expandedQuota.toggle() }
                    .buttonStyle(.link)
            }
            if rows.isEmpty { Text("No cached quota readings").foregroundStyle(.secondary) }
        } header: {
            HStack {
                Text("Quota readings")
                Spacer()
                capacityPicker
            }
        } footer: {
            if model.quotaOrder != .manual {
                Text("Sorts all accounts individually. Only current, available quotas in this period are ranked. Display order also applies to the Dock and overview.")
            } else if rows.count > 1 {
                Text("Each row shows the lowest remaining quota across measured windows.").font(.caption)
            }
        }
        if filter == "kiro" { kiroUsage(r) }
        liveSections(r, sessions: sessions, events: events)
    }

    @ViewBuilder private func kiroUsage(_ r: TokenReport) -> some View {
        let recent = DockTokenSummary(report: r, provider: "kiro", visible: true)
        let current = r.coversToday()
        Section {
            if r.Today.creditText != nil || r.Month.creditText != nil || recent?.credits != nil {
                VStack(spacing: 13) {
                    HStack(spacing: 12) {
                        stat(current ? "Today" : r.Through, r.Today.creditText ?? "—", "Recorded credits on the last report day.")
                        stat("Last 14 days", recent?.period == 14 ? recent?.credits ?? "—" : "—", "Recorded credits through \(r.Through).")
                        stat("Month to date", r.Month.creditText ?? "—", "Since the first of the month through \(r.Through).")
                    }
                    if let recent, recent.showsCredits, recent.period == 14 {
                        TokenStrip(days: recent.days, unit: .credits, tint: AnalyticsPalette.tint("kiro"), floating: true)
                            .frame(height: 22)
                    }
                }.padding(.vertical, 6)
            } else {
                Text("No recent credit measurements in local Kiro logs.").foregroundStyle(.secondary)
            }
        } header: {
            HStack {
                Text("Credits used on this Mac")
                Spacer()
                if let openActivity {
                    Button("View activity →") {
                        Task { await store.focus("kiro", in: model, period: 14) }
                        openActivity()
                    }.buttonStyle(.link)
                }
            }
        } footer: {
            Text("Through \(r.Through) · Local logs may cover only part of your plan usage.")
                .monospacedDigit()
        }
    }

    private var capacityPicker: some View {
        Picker("Provider", selection: Binding(get: { store.capacityFilter }, set: {
            store.capacityFilter = $0
        })) {
            Text("All providers").tag("")
            ForEach(["claude", "codex", "grok", "kiro", "opencode", "agy"], id: \.self) { id in
                Text(AnalyticsLabel.provider(id)).tag(id)
            }
        }.labelsHidden().fixedSize().disabled(store.busy)
    }

    @ViewBuilder private func liveSections(_ r: TokenReport, sessions: [TokenReport.Session], events: [TokenReport.Event]) -> some View {
        let routed = ["", "claude", "codex"].contains(store.capacityFilter)
        if routed || !sessions.isEmpty {
            Section("Live sessions") {
                if sessions.isEmpty { Text("No active Aims sessions in this selection").foregroundStyle(.secondary) }
                ForEach(Array(sessions.prefix(liveLimit).enumerated()), id: \.offset) { _, v in
                    VStack(alignment: .leading, spacing: 5) {
                        HStack {
                            ProviderMark(id: v.Provider, size: 16)
                            Text(AnalyticsLabel.account("\(v.Provider)/\(v.Account)")).fontWeight(.medium).lineLimit(1).truncationMode(.middle)
                                .help("\(v.Provider)/\(v.Account) · PID \(v.PID.map(String.init) ?? "—")")
                            Spacer()
                            Text("\(v.State.capitalized) · started \(age(v.Started))").foregroundStyle(.secondary)
                        }
                        HStack(spacing: 10) {
                            if let label = v.tokenLabel {
                                Text(label).fontWeight(.medium).monospacedDigit().help(v.tokenHelp)
                            }
                            if v.Window > 0 {
                                Text("Context ~\(v.Context.formatted(.number.notation(.compactName))) / \(v.Window.formatted(.number.notation(.compactName)))").help(
                                    "Last measured request size and reported context window. Context may change after compaction."
                                )
                            }
                            if let rate = v.Rate {
                                Text(String(format: "~%.1f tok/s", rate)).help(
                                    "Output across recent completed records, including pauses.")
                            }
                            if v.Agents > 0 { Text("\(v.Agents) agent records") }
                        }.font(.callout).foregroundStyle(.secondary)
                    }
                }
                if sessions.count > liveLimit { Button("Show more sessions") { liveLimit += 10 } }
            }
        }
        if store.timelineProvider != store.capacityFilter && routed {
            Section("Account timeline") {
                Text(store.error == nil ? "Loading account changes…" : "Account changes unavailable")
                    .foregroundStyle(.secondary)
            }
        } else if routed || !events.isEmpty {
            Section("Account timeline") {
                if events.isEmpty { Text("No observed account changes").foregroundStyle(.secondary) }
                ForEach(Array(events.prefix(eventLimit).enumerated()), id: \.offset) { _, e in
                    LabeledContent("\(AnalyticsLabel.account(e.Provider + "/" + e.Account)) · \(e.Reason)", value: date(e.From))
                        .help("Session \(e.Session.prefix(12)) · end \(date(e.Until))")
                }
                if events.count > eventLimit {
                    Button("Show more changes") { eventLimit += 20 }
                } else if (r.EventsOmitted ?? 0) > 0 && store.timelineLimit < 10_000 {
                    Button("Load earlier changes") {
                        eventLimit += 20
                        store.expandTimeline()
                        run(cached: true)
                    }.disabled(store.busy)
                }
            }
        }
        Section {
            DisclosureGroup("Integration checks") {
                if r.Health.isEmpty { Button("Run local checks") { run(cached: true) } }
                ForEach(Array(r.Health.enumerated()), id: \.offset) { _, text in Text(text) }
            }
        }
    }

    @ViewBuilder private func budgets(_ r: TokenReport) -> some View {
        let p = r.Settings
        Section {
            BudgetMeter(title: "Tokens today", amount: r.Today.amount, limit: p.DailyTokens.formatted(.number.notation(.compactName)),
                        value: r.Today.Records > 0 ? Double(r.Today.Tokens) : nil, maximum: Double(p.DailyTokens))
                .help(r.Today.Records > 0 ? "\(r.Today.Tokens.formatted()) measured tokens today" + (p.DailyTokens > 0 ? " · Budget \(p.DailyTokens.formatted())" : "") : "No measured tokens today")
            BudgetMeter(title: "Monthly API equivalent", amount: r.Month.price, limit: p.MonthlyUSD.formatted(.currency(code: "USD")),
                        value: r.Month.APIUSD, maximum: p.MonthlyUSD)
                .help(r.Month.priceHint)
            if let coverage = r.monthlyCoverage {
                Text(coverage).font(.callout).foregroundStyle(.secondary)
            }
        } header: {
            HStack {
                Text("Budgets · All providers")
                Spacer()
                Button("Edit budgets and alerts…") { showSettings = true }.buttonStyle(.link)
            }
        }
        Section("Notifications") {
            Toggle(
                "Notify on alerts and quota recovery",
                isOn: Binding(
                    get: { store.notify },
                    set: { flag in
                        Task { await store.notifications(flag) }
                    })
            ).disabled(sample)
            if let issue = store.notificationIssue {
                Label(issue, systemImage: "bell.slash").font(.callout).foregroundStyle(.orange)
            }
            ForEach(r.Alerts, id: \.self) { alert in Label(alert, systemImage: "bell.badge").foregroundStyle(.orange) }
        }
        Section {
            ForEach(p.Plans, id: \.Account) { item in
                HStack(spacing: 10) {
                    ProviderMark(id: String(item.Account.prefix { $0 != "/" }), size: 18)
                    VStack(alignment: .leading, spacing: 4) {
                        Text(AnalyticsLabel.account(item.Account)).fontWeight(.medium).help(item.Account)
                        if !item.Renewal.isEmpty { Text("Renews \(item.Renewal)").foregroundStyle(.secondary) }
                        if r.UncertainPlans?.contains(item.Account) == true {
                            Text("Activity unverified").foregroundStyle(.secondary)
                                .help("Local usage may belong to this plan. It is excluded from inactivity checks.")
                        } else if r.Idle.contains(item.Account) {
                            Text("No attributed activity in 30 days").foregroundStyle(.secondary)
                        }
                    }
                    Spacer()
                    VStack(alignment: .trailing, spacing: 4) {
                        Text(item.Monthly.formatted(.currency(code: "USD")) + " / mo")
                        if item.Extra > 0 { Text("+ " + item.Extra.formatted(.currency(code: "USD")) + " credits") }
                    }
                    Menu {
                        Button("Edit…") {
                            plan = item
                            showPlan = true
                        }
                        Button("Remove", role: .destructive) { run(["plan", "--account", item.Account, "--remove"]) }
                    } label: {
                        Image(systemName: "ellipsis.circle")
                    }.menuStyle(.borderlessButton).fixedSize()
                }
            }
            Button("Add subscription…") {
                plan = .init()
                showPlan = true
            }
        } header: {
            Text("Subscriptions")
        } footer: {
            Text(
                "Fees and extra credit purchases are entered manually in USD. API equivalent is an estimate. Unassigned tokens can hide plan activity."
            )
        }
    }
}

/// Keep one stable set of buttons while the provider and chart height change.
/// Swapping AppKit segmented controls mid-press can leave a tracking loop active.
private struct ActivityPeriodPicker: View {
    let days: Int
    let provider: String
    let select: (Int) -> Void
    @State private var hovered: Int?

    private let periods = [
        (1, "Today", "Today in local time"),
        (7, "7d", "Last 7 days"),
        (14, "14d", "Last 14 days, matching Dock details"),
        (30, "30d", "Last 30 days"),
        (90, "90d", "Daily calendar for the last 90 days"),
        (365, "1y", "Daily calendar for the last 365 days"),
        (0, "Month", "From the first day of this month through today")
    ]

    var body: some View {
        let tint = AnalyticsPalette.tint(provider)
        HStack(spacing: 2) {
            ForEach(periods, id: \.0) { count, title, hint in
                let active = days == count
                Button {
                    if !active { select(count) }
                } label: {
                    Text(title).font(.system(size: 12, weight: active ? .semibold : .regular))
                        .lineLimit(1).fixedSize()
                        .frame(minWidth: title.count > 3 ? 46 : 30, maxWidth: .infinity, minHeight: 24)
                        .background(active ? tint.opacity(0.22) : Color.primary.opacity(hovered == count ? 0.08 : 0),
                                    in: RoundedRectangle(cornerRadius: 6))
                        .overlay {
                            if active { RoundedRectangle(cornerRadius: 6).strokeBorder(tint.opacity(0.45)) }
                        }
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(active ? .isSelected : [])
                .help(hint)
                .onHover { inside in hovered = inside ? count : nil }
            }
        }
        .padding(2).background(.primary.opacity(0.045), in: RoundedRectangle(cornerRadius: 8))
        .frame(maxWidth: 350)
        .accessibilityElement(children: .contain).accessibilityLabel("Period")
    }
}
