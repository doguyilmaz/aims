import SwiftUI

struct TokenStrip: View {
    let values: [Int]
    var dates: [String] = []
    var tint: Color = .teal
    var body: some View {
        let peak = max(1, values.max() ?? 1)
        HStack(spacing: values.count > 50 ? 2 : 3) {
            ForEach(values.indices, id: \.self) { i in
                let n = values[i]
                let date =
                    dates.indices.contains(i)
                    ? dates[i] : (i == values.count - 1 ? "Today" : "\(values.count - 1 - i)d ago")
                let caption = date + (n > 0 ? " · \(n.formatted()) tokens" : " · no measurements")
                RoundedRectangle(cornerRadius: 3)
                    .fill(n == 0 ? Color.secondary.opacity(0.12) : tint.opacity(0.2 + 0.8 * Double(n) / Double(peak)))
                    .help(caption).accessibilityLabel(caption)
            }
        }
    }
}

struct AnalyticsView: View {
    let model: UsageModel
    let page: SettingsPage
    @State private var showClear = false
    @State private var showSettings = false
    @State private var showPlan = false
    @State private var plan = TokenReport.Plan()
    @State private var limit = 10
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
        }.formStyle(.grouped).disabled(store.busy)
            .toolbar {
                ToolbarItem {
                    Button {
                        run()
                    } label: {
                        if store.busy {
                            ProgressView().controlSize(.small)
                        } else {
                            Image(systemName: "arrow.clockwise")
                        }
                    }.disabled(store.busy).help("Read new local records without contacting providers")
                }
            }
            .task(id: page) {
                if page == .capacity || store.report?.Settings.Enabled != true {
                    await store.load(model, cached: store.report != nil, health: page == .capacity)
                }
                guard page == .capacity, !sample else { return }
                while !Task.isCancelled {
                    do { try await Task.sleep(for: .seconds(30)) } catch { return }
                    guard NSApp.isActive, NSApp.keyWindow != nil, store.report?.Settings.Enabled == true,
                          !store.busy else { continue }
                    let active = store.report?.Live.contains { $0.State == "running" } == true
                    await store.load(model, cached: !active, health: true)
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

    @ViewBuilder private func activity(_ r: TokenReport) -> some View {
        Section {
            VStack(alignment: .leading, spacing: 16) {
                HStack {
                    Picker(
                        "Provider",
                        selection: Binding(
                            get: { store.provider },
                            set: {
                                store.provider = $0
                                run(cached: true)
                            })
                    ) {
                        Text("All providers").tag("")
                        ForEach(["claude", "codex", "grok", "kiro", "opencode", "agy"], id: \.self) { id in
                            Text(id == "agy" ? "Antigravity" : id == "opencode" ? "OpenCode" : id.capitalized).tag(id)
                        }
                    }.labelsHidden().fixedSize()
                    Spacer(minLength: 4)
                    Picker(
                        "Period",
                        selection: Binding(
                            get: { store.days },
                            set: {
                                store.days = $0
                                run(cached: true)
                            })
                    ) {
                        Text("Today").tag(1)
                        Text("7d").tag(7)
                        Text("30d").tag(30)
                        Text("90d").tag(90)
                        Text("Month").tag(0)
                    }.pickerStyle(.segmented).labelsHidden().frame(maxWidth: 264).help("Month starts on the first day of this calendar month.")
                }
                if let stats = r.Stats, stats.partial {
                    Label("Partial history · \(stats.Skipped) skipped · \(stats.Unavailable) unavailable", systemImage: "exclamationmark.triangle")
                        .font(.callout).foregroundStyle(.orange)
                        .help("Totals can include previous readings from sources that could not be updated.")
                }
                if r.Total.Records > 0 {
                    HStack(spacing: 12) {
                        stat(
                            "Tokens", r.Total.amount,
                            "\(r.Total.Tokens.formatted()) total, including cache reads and writes")
                        stat(
                            "Cache hit", r.Total.Hit.map { String(format: "%.1f%%", $0) } ?? "—",
                            "Cache reads as a share of all input, including writes.")
                        stat(
                            "API equivalent", r.Total.price,
                            "Estimated USD at reference API rates. Excludes unknown rates. Actual charges depend on your plan."
                        )
                    }
                    if r.Days.count > 1 {
                        VStack(spacing: 6) {
                            TokenStrip(values: r.Days.map(\.Tokens), dates: r.Days.map(\.Name)).frame(height: 24)
                            HStack {
                                Text(r.From)
                                Spacer()
                                Text("Daily tokens").help(
                                    "Stronger color means more tokens. Hover for the daily total.")
                                Spacer()
                                Text(r.Through)
                            }.font(.caption).foregroundStyle(.secondary)
                        }
                    }
                } else {
                    Label("No measured tokens for this selection", systemImage: "chart.bar.xaxis")
                        .foregroundStyle(.secondary)
                }
            }.padding(.vertical, 6)
            if r.Total.Records > 0 {
                DisclosureGroup("Token details · \(r.Total.Records.formatted()) records") {
                    tokenDetails(r.Total)
                }
            }
        } footer: {
            if let stats = r.Stats, stats.LastRecord > 0 {
                Text("Last local record \(age(stats.LastRecord))")
                    .help("\(date(stats.LastRecord)) · \(stats.Duplicates.formatted()) duplicates removed across all local sources.")
            }
            if sample {
                Text(r.Total.Unpriced > 0 ? "Preview · synthetic usage · * excludes \(r.Total.Unpriced.formatted()) unpriced records" : "Preview · synthetic usage")
            } else {
                Text(
                    "Local scan \(store.measuredAt?.formatted(.dateTime.hour().minute()) ?? "—") · API estimates exclude unpriced records. Actual charges depend on the plan."
                )
                if r.Total.Unpriced > 0 { Text("* Excludes \(r.Total.Unpriced.formatted()) unpriced records") }
            }
        }
        Section {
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
                ForEach(["provider", "model", "project", "session", "account"], id: \.self) { id in
                    Text(id.capitalized).tag(id)
                }
            }
            ForEach(Array(r.Groups.prefix(limit)), id: \.Name) { item in
                DisclosureGroup {
                    tokenDetails(item)
                } label: {
                    HStack(spacing: 10) {
                        if r.Group == "provider" { ProviderMark(id: item.Name, size: 16) }
                        Text(
                            r.Group == "provider"
                                ? (item.Name == "opencode" ? "OpenCode" : item.Name.capitalized) : item.Name
                        )
                        .lineLimit(1).truncationMode(.middle).help(item.Name)
                        Spacer()
                        ProgressView(value: Double(item.Tokens) / Double(max(1, r.Total.Tokens)))
                            .tint(.teal).frame(width: 68).accessibilityLabel("Share of tokens")
                        Text(item.amount).monospacedDigit().frame(minWidth: 52, alignment: .trailing)
                        Text(item.price).monospacedDigit().foregroundStyle(.secondary).frame(
                            minWidth: 65, alignment: .trailing)
                    }
                }
            }
            if r.Groups.count > limit { Button("Show more") { limit += 20 } }
        } footer: {
            if r.Group == "account" {
                Text(
                    "Unassigned means there is no unique, verified account interval. Shared folders are never used to guess ownership."
                )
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
        Section {
            ForEach(Array(r.Capacity.enumerated()), id: \.offset) { _, row in
                VStack(alignment: .leading, spacing: 5) {
                    HStack {
                        Text(row.Account).fontWeight(.medium).lineLimit(1).truncationMode(.middle)
                        Spacer()
                        Text(row.State.capitalized).foregroundStyle(
                            row.State == "ready" ? Color.green : Color.secondary)
                        if let n = row.Remaining { Text(String(format: "%.0f%% left", n)).monospacedDigit() }
                    }
                    Text([row.Window, row.Source, age(row.Observed), row.Reset > 0 && row.Remaining == nil ? "Reset \(date(row.Reset))" : ""].filter { !$0.isEmpty }.joined(separator: " · "))
                        .font(.callout).foregroundStyle(.secondary).help("Reset \(date(row.Reset))")
                    if let balance = row.Balance, !balance.isEmpty { Text(balance).font(.callout) }
                    if let pace = row.Pace {
                        Text(
                            String(format: "~%.1f points/h", pace)
                                + (row.Limit > 0 ? " · projected limit \(date(row.Limit))" : "")
                        )
                        .font(.callout).foregroundStyle(.secondary)
                    }
                }.padding(.vertical, 2)
            }
            if r.Capacity.isEmpty { Text("No cached quota readings").foregroundStyle(.secondary) }
        } header: {
            Text("\(r.Ready) ready · account capacity")
        } footer: {
            Text(
                "Tightest measured window per row. Forecasts need three rising samples and never change account routing."
            )
        }
        Section("Live sessions") {
            if r.Live.isEmpty { Text("No active Aims sessions").foregroundStyle(.secondary) }
            ForEach(Array(r.Live.enumerated()), id: \.offset) { _, v in
                VStack(alignment: .leading, spacing: 5) {
                    Text("\(v.Provider)/\(v.Account) · \(v.State) · \(age(v.Started))")
                    HStack {
                        if v.Window > 0 {
                            Text("Context ~\(v.Context.formatted()) / \(v.Window.formatted())").help(
                                "Last measured request size and reported context window. Context may change after compaction."
                            )
                        }
                        if let rate = v.Rate {
                            Text(String(format: "~%.1f tok/s", rate)).help(
                                "Output across recent completed records, including pauses.")
                        }
                        Text("\(v.Agents) agent records")
                    }.font(.callout).foregroundStyle(.secondary)
                }
            }
        }
        Section("Account timeline") {
            if r.Events.isEmpty { Text("No observed account changes").foregroundStyle(.secondary) }
            ForEach(Array(r.Events.prefix(limit).enumerated()), id: \.offset) { _, e in
                LabeledContent("\(e.Provider)/\(e.Account) · \(e.Reason)", value: date(e.From))
                    .help("Session \(e.Session.prefix(12)) · end \(date(e.Until))")
            }
            if r.Events.count > limit { Button("Show more") { limit += 20 } }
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
        Section("All providers") {
            LabeledContent(
                "Tokens today", value: r.Today.amount + (p.DailyTokens > 0 ? " / \(p.DailyTokens.formatted())" : ""))
            LabeledContent(
                "Monthly API equivalent",
                value: r.Month.price + (p.MonthlyUSD > 0 ? " / \(p.MonthlyUSD.formatted(.currency(code: "USD")))" : ""))
            if r.Month.Unpriced > 0 {
                Text("* Excludes \(r.Month.Unpriced.formatted()) records without a reliable price.")
                    .font(.callout).foregroundStyle(.secondary)
            }
            Button("Edit budgets and alerts…") { showSettings = true }
            Toggle(
                "Notify on alerts and quota recovery",
                isOn: Binding(
                    get: { store.notify },
                    set: { flag in
                        Task { await store.notifications(flag) }
                    })
            ).disabled(sample)
            ForEach(r.Alerts, id: \.self) { alert in Label(alert, systemImage: "bell.badge").foregroundStyle(.orange) }
        }
        Section {
            ForEach(p.Plans, id: \.Account) { item in
                HStack {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(item.Account).fontWeight(.medium)
                        if !item.Renewal.isEmpty { Text("Renews \(item.Renewal)").foregroundStyle(.secondary) }
                        if r.Idle.contains(item.Account) {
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
