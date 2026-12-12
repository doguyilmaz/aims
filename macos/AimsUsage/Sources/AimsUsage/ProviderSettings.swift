import SwiftUI
import UsageCore

struct ProviderSettings: View {
    @Bindable var model: UsageModel

    @Binding var reordering: Bool

    var body: some View {
        let providers = model.orderedProviders
        let discovered = Set(providers.map(\.id))
        let missing = ProviderInstallation.supported.filter { !discovered.contains($0.id) }
        Form {
            if !providers.isEmpty { discoveredSection(providers) }
            if !missing.isEmpty { missingSection(missing) }
        }.formStyle(.grouped)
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
            Text("Add custom search folders under Terminal → CLI and data paths.")
        }
    }

    private func discoveredSection(_ providers: [UsageProvider]) -> some View {
        Section {
            ForEach(Array(providers.enumerated()), id: \.element.id) { index, provider in
                HStack(spacing: 10) {
                    let hidden = model.isProviderHidden(provider.id)
                    preview(provider, hidden: hidden)
                    Spacer(minLength: 4)
                    if reordering {
                        moveButton("chevron.up", provider: provider, to: index - 1, disabled: index == 0)
                        moveButton(
                            "chevron.down", provider: provider, to: index + 2,
                            disabled: index == providers.count - 1)
                    } else {
                        controls(provider, hidden: hidden)
                    }
                }.settingsTarget(.provider(provider.id))
            }
        } header: {
            HStack {
                Text("Menu bar & Edge Dock")
                Spacer()
                if providers.count > 1 || reordering {
                    Button { reordering.toggle() } label: {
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
                ? "Use the arrows to move a provider. Changes apply immediately."
                : "Choose the account and limit shown in Edge Dock. Auto limit follows the window closest to its limit. Hidden providers still refresh.")
                .font(.callout)
        }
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
                    Text(ProviderStyle.title(provider)).fontWeight(.medium)
                        .foregroundStyle(hidden ? .secondary : .primary)
                    Text(hidden ? "Hidden" : summary.previewLabel)
                        .font(.callout).monospacedDigit().foregroundStyle(.secondary)
                }
            }
            .accessibilityElement(children: .combine)
            .help(summary.explanation)
        }
    }

    @ViewBuilder private func controls(_ provider: UsageProvider, hidden: Bool) -> some View {
        HStack(spacing: 12) {
            if model.dockAccount(for: provider).canChoose(in: provider) {
                accountPicker(provider)
            }
            DockFocusPicker(model: model, provider: provider, title: "\(ProviderStyle.title(provider)) Dock limit")
                .labelsHidden()
        }
        .fixedSize(horizontal: false, vertical: true)
        .controlSize(.small)
        .opacity(hidden ? 0.8 : 1)
        Divider().frame(height: 20)
        Toggle(
            "Show \(ProviderStyle.title(provider))",
            isOn: Binding(
                get: { !model.isProviderHidden(provider.id) },
                set: { model.setProvider(provider.id, hidden: !$0) })
        )
        .labelsHidden().controlSize(.regular)
        .help("Show \(ProviderStyle.title(provider)) in the menu, overview and Edge Dock")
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
