import SwiftUI
import UsageCore

struct ProviderSettings: View {
    @Bindable var model: UsageModel

    @Binding var reordering: Bool
    @State private var rows: [String: CGRect] = [:]
    @GestureState private var drag: ProviderDrag?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let providers = model.presentedProviders
        let discovered = Set(providers.map(\.id))
        let missing = ProviderInstallation.supported.filter { !discovered.contains($0.id) }
        Form {
            if !providers.isEmpty {
                Section {
                    QuotaOrderPicker(model: model).disabled(reordering)
                } footer: {
                    if model.quotaOrder != .manual {
                        Text("Uses your Dock account or the best match across all accounts. Manual restores your order. Switching stays unchanged.")
                    }
                }
                discoveredSection(providers)
            }
            if !missing.isEmpty { missingSection(missing) }
            Section {
                if let link = URL(string: "https://github.com/doguyilmaz/aims/issues/new?title=Provider%20request%3A%20&body=Provider%20and%20CLI%3A%20%0AOfficial%20docs%3A%20%0AUsage%20or%20account%20needs%3A%20%0A%0APlease%20omit%20credentials%2C%20logs%20and%20account%20details.") {
                    Link(destination: link) { Label("Request a provider", systemImage: "arrow.up.right.square") }
                        .help("Review and submit a draft on GitHub. No account data is included.")
                }
            }
        }.formStyle(.grouped)
        .onHover { model.holdOrder(.providers, $0) }
        .onDisappear { model.holdOrder(.providers, false) }
        .onChange(of: model.quotaOrder) { reordering = false }
        .animation(reduceMotion ? nil : .easeInOut(duration: 0.16), value: providers.map(\.id))
    }

    private func missingSection(_ missing: [ProviderInstallation]) -> some View {
        Section {
            ForEach(missing) { installation in
                HStack(spacing: 10) {
                    ProviderMark(id: installation.id, size: 20).opacity(0.4)
                    VStack(alignment: .leading, spacing: 4) {
                        Text(installation.name).foregroundStyle(.secondary)
                        Text(installation.command).font(.system(.caption, design: .monospaced))
                            .foregroundStyle(.secondary).lineLimit(1).textSelection(.enabled)
                    }
                    Spacer(minLength: 8)
                    if let website = URL(string: installation.website) {
                        Link("Website", destination: website)
                            .accessibilityLabel("\(installation.name) website")
                    }
                }.settingsTarget(.provider(installation.id))
            }
            Button("Search again") { Task { await model.refresh() } }
                .disabled(model.isRefreshing)
        } header: {
            Text("Not installed")
        } footer: {
            if !model.isDemo { Text("Add custom search folders under Terminal → CLI and data paths.") }
        }
    }

    private func discoveredSection(_ providers: [UsageProvider]) -> some View {
        Section {
            ForEach(Array(providers.enumerated()), id: \.element.id) { index, provider in
                let hidden = model.isProviderHidden(provider.id)
                if reordering && model.quotaOrder == .manual {
                    HStack(spacing: 10) {
                        HStack(spacing: 10) {
                            Image(systemName: "line.3.horizontal").foregroundStyle(.secondary)
                            preview(provider, hidden: hidden)
                        }
                        .contentShape(Rectangle())
                        .gesture(
                            DragGesture(minimumDistance: 4, coordinateSpace: .global)
                                .updating($drag) { value, state, _ in
                                    state = ProviderDrag(source: provider.id, location: value.location)
                                }
                                .onEnded { value in
                                    let drop = ProviderDrag(source: provider.id, location: value.location)
                                    guard let move = drop.move(in: model.orderedProviders.map(\.id), rows: rows)
                                    else { return }
                                    model.moveProviders(from: IndexSet(integer: move.from), to: move.to)
                                }
                        )
                        .help("Drag to move \(ProviderStyle.title(provider))")
                        Spacer(minLength: 4)
                        moveButton("chevron.up", provider: provider, to: index - 1, disabled: index == 0)
                        moveButton(
                            "chevron.down", provider: provider, to: index + 2,
                            disabled: index == providers.count - 1)
                    }
                    .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { frame in
                        rows[provider.id] = frame
                    }
                    .onDisappear { rows.removeValue(forKey: provider.id) }
                    .opacity(drag?.source == provider.id ? 0.55 : 1)
                    .background {
                        if let drag, drag.source != provider.id, drag.hits(rows[provider.id]) {
                            RoundedRectangle(cornerRadius: 7)
                                .fill(Color.accentColor.opacity(0.12))
                                .strokeBorder(.tint, lineWidth: 1.5)
                                .padding(-5)
                        }
                    }
                    .settingsTarget(.provider(provider.id))
                } else {
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 10) {
                            preview(provider, hidden: hidden).frame(minWidth: 200, alignment: .leading)
                            Spacer(minLength: 4)
                            choices(provider, hidden: hidden)
                            Divider().frame(height: 20)
                            visibility(provider)
                        }
                        VStack(alignment: .leading, spacing: 6) {
                            HStack {
                                preview(provider, hidden: hidden)
                                Spacer()
                                visibility(provider)
                            }
                            choices(provider, hidden: hidden).padding(.leading, 38)
                        }
                    }.settingsTarget(.provider(provider.id))
                }
            }
        } header: {
            HStack {
                Text("Menu bar & Edge Dock")
                Text("\(providers.filter { !model.isProviderHidden($0.id) }.count) of \(providers.count) visible")
                    .font(.callout).foregroundStyle(.secondary)
                Spacer()
                if model.quotaOrder == .manual && (providers.count > 1 || reordering) {
                    Button {
                        reordering.toggle()
                    } label: {
                        if reordering {
                            Text("Done").fontWeight(.semibold).foregroundStyle(.tint)
                        } else {
                            Label("Reorder", systemImage: "arrow.up.arrow.down")
                        }
                    }
                    .buttonStyle(.borderless).foregroundStyle(.tint)
                    .help("Change the order in the overview and Edge Dock")
                }
            }
        } footer: {
            Text(reordering
                ? "Drag a provider onto another row or use the arrows. Changes apply immediately."
                : "Auto limit shows the quota closest to its limit. Hiding a provider keeps refreshes, history and alerts active.")
                .font(.callout)
        }
    }

    private func detail(_ provider: UsageProvider, summary: DockSummary) -> String {
        guard model.quotaOrder != .manual else { return summary.previewLabel }
        guard let (row, point) = model.orderingBasis(provider) else {
            let rows = model.dockAccount(for: provider).rows(in: provider)
            if !rows.isEmpty && rows.allSatisfy({ $0.amount?.unit == "USD" }) { return "Budget · not ranked" }
            return "Not ranked"
        }
        let value: String
        if model.quotaOrder == .reset, let reset = point.reset {
            value = reset.formatted(.relative(presentation: .numeric, unitsStyle: .abbreviated))
        } else {
            value = AnalyticsLabel.remaining(point.remaining)
        }
        let name = provider.rows.count > 1 ? ProviderStyle.accountName(row) + " · " : ""
        let window = point.label == "month" ? "Monthly" : point.label
        return name + window + " · " + value
    }

    private func preview(_ provider: UsageProvider, hidden: Bool) -> some View {
        TimelineView(.periodic(from: .now, by: 60)) { context in
            let account = model.dockAccount(for: provider)
            let summary = DockSummary(
                provider: provider, now: context.date, globalError: model.error,
                focus: model.dockFocus(for: provider.id), valueMode: model.edgeDockValueMode,
                account: account, deadlines: model.snapshot?.resetDeadlines ?? [],
                resetThresholds: model.edgeDockResetThresholds)
            HStack(spacing: 12) {
                EdgeDockRing(provider: provider, summary: summary, account: account, size: .mini)
                    .dial.accessibilityHidden(true).opacity(hidden ? 0.45 : 1)
                VStack(alignment: .leading, spacing: 2) {
                    Text(ProviderStyle.title(provider)).fontWeight(.medium).lineLimit(1)
                        .foregroundStyle(hidden ? .secondary : .primary)
                    Text(hidden ? "Hidden" : detail(provider, summary: summary)).lineLimit(1).truncationMode(.middle)
                        .font(.callout).monospacedDigit().foregroundStyle(.secondary)
                }
            }
            .accessibilityElement(children: .combine)
            .help(hidden || model.quotaOrder == .manual ? summary.explanation :
                model.orderingBasis(provider) == nil
                    ? "Only available quotas with a fresh reading for this period can be ranked. Reset soonest also needs a reset date. Spending budgets stay separate."
                    : detail(provider, summary: summary) + " · Dock shows " + summary.explanation)
        }
    }

    @ViewBuilder private func choices(_ provider: UsageProvider, hidden: Bool) -> some View {
        HStack(spacing: 12) {
            if model.dockAccount(for: provider).canChoose(in: provider) {
                accountPicker(provider)
            }
            DockFocusPicker(model: model, provider: provider, title: "\(ProviderStyle.title(provider)) Dock limit")
                .labelsHidden()
        }
        .fixedSize(horizontal: false, vertical: true)
        .controlSize(.regular)
        .opacity(hidden ? 0.8 : 1)
    }

    private func visibility(_ provider: UsageProvider) -> some View {
        Toggle(
            "Show \(ProviderStyle.title(provider))",
            isOn: Binding(
                get: { !model.isProviderHidden(provider.id) },
                set: { model.setProvider(provider.id, hidden: !$0) })
        )
        .labelsHidden().controlSize(.regular)
        .help("Show \(ProviderStyle.title(provider)) in the menu, overview and Edge Dock. Analytics and account settings stay available.")
    }

    private func moveButton(_ symbol: String, provider: UsageProvider, to destination: Int, disabled: Bool)
        -> some View
    {
        Button {
            guard let source = model.orderedProviders.firstIndex(where: { $0.id == provider.id }) else { return }
            model.moveProviders(from: IndexSet(integer: source), to: destination)
        } label: {
            Image(systemName: symbol).font(.system(size: 11, weight: .semibold))
                .frame(width: 26, height: 24).contentShape(Rectangle())
        }
        .buttonStyle(.bordered).controlSize(.small).disabled(disabled)
        .help("Move \(ProviderStyle.title(provider)) \(symbol == "chevron.up" ? "up" : "down")")
        .accessibilityLabel("Move \(ProviderStyle.title(provider)) \(symbol == "chevron.up" ? "up" : "down")")
    }

    private func accountPicker(_ provider: UsageProvider) -> some View {
        let selected = model.dockAccount(for: provider)
        return Picker(
            "\(ProviderStyle.title(provider)) Dock account",
            selection: Binding(
                get: { model.dockAccount(for: provider) },
                set: { model.setDockAccount($0, for: provider) })
        ) {
            ForEach(DockAccountFocus.options(for: provider, including: selected)) { account in
                Label(account == .all ? "All accounts" : account.title(in: provider), systemImage: "person").tag(account)
            }
        }.labelsHidden().help("Account shown in Edge Dock").settingsControlSizing(width: 132)
    }
}

/// A local gesture keeps the drag inside this list. Resolve both indices at
/// release in case a refresh changed the list while the pointer was moving.
struct ProviderDrag: Equatable {
    let source: String
    let location: CGPoint

    func hits(_ frame: CGRect?) -> Bool {
        frame?.insetBy(dx: -4, dy: -5).contains(location) == true
    }

    func move(in ids: [String], rows: [String: CGRect]) -> (from: Int, to: Int)? {
        guard let from = ids.firstIndex(of: source),
            let destination = ids.firstIndex(where: { hits(rows[$0]) }), from != destination else { return nil }
        return (from, destination + (from < destination ? 1 : 0))
    }
}
