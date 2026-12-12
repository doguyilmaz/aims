import SwiftUI
import UsageCore

struct ProviderSettings: View {
    @Bindable var model: UsageModel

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
                    VStack(spacing: 0) {
                        moveButton("chevron.up", provider: provider, to: index - 1, disabled: index == 0)
                        moveButton(
                            "chevron.down", provider: provider, to: index + 2,
                            disabled: index == providers.count - 1)
                    }
                    let hidden = model.isProviderHidden(provider.id)
                    ProviderMark(id: provider.id, size: 22).opacity(hidden ? 0.45 : 1)
                    Text(ProviderStyle.title(provider)).fontWeight(.medium)
                        .foregroundStyle(hidden ? .secondary : .primary)
                    Spacer(minLength: 4)
                    HStack(spacing: 12) {
                        if model.dockAccount(for: provider).canChoose(in: provider) {
                            accountPicker(provider)
                        }
                        DockFocusPicker(model: model, provider: provider, title: "Dock limit")
                            .labelsHidden()
                    }
                    .fixedSize(horizontal: false, vertical: true)
                    .controlSize(.small)
                    .opacity(hidden ? 0.65 : 1)
                    Divider().frame(height: 20)
                    Toggle(
                        "Show \(ProviderStyle.title(provider))",
                        isOn: Binding(
                            get: { !model.isProviderHidden(provider.id) },
                            set: { model.setProvider(provider.id, hidden: !$0) })
                    )
                    .labelsHidden().controlSize(.regular)
                    .help("Show \(ProviderStyle.title(provider)) in the menu, overview and Edge Dock")
                }.settingsTarget(.provider(provider.id))
            }
        } header: {
            Text("Menu bar & Edge Dock")
        } footer: {
            Text("Choose which account and limit to show in Edge Dock. Auto limit picks the window closest to its limit. Hidden providers still refresh.")
                .font(.callout)
        }
    }

    private func moveButton(_ symbol: String, provider: UsageProvider, to destination: Int, disabled: Bool)
        -> some View
    {
        Button {
            guard let source = model.orderedProviders.firstIndex(where: { $0.id == provider.id }) else { return }
            model.moveProviders(from: IndexSet(integer: source), to: destination)
        } label: {
            Image(systemName: symbol).font(.system(size: 9, weight: .semibold)).frame(width: 18, height: 15)
        }
        .buttonStyle(.borderless).disabled(disabled)
        .help("Move \(ProviderStyle.title(provider)) \(symbol == "chevron.up" ? "up" : "down")")
        .accessibilityLabel("Move \(ProviderStyle.title(provider)) \(symbol == "chevron.up" ? "up" : "down")")
    }

    private func accountPicker(_ provider: UsageProvider) -> some View {
        let selected = model.dockAccount(for: provider)
        return Picker(
            "Account",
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
