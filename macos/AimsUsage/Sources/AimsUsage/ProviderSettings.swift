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
                    Toggle(
                        "Show \(ProviderStyle.title(provider))",
                        isOn: Binding(
                            get: { !model.isProviderHidden(provider.id) },
                            set: { model.setProvider(provider.id, hidden: !$0) })
                    )
                    .labelsHidden().controlSize(.mini)
                    .help("Show \(ProviderStyle.title(provider)) in the menu, overview and Edge Dock")
                    let hidden = model.isProviderHidden(provider.id)
                    ProviderMark(id: provider.id, size: 20).opacity(hidden ? 0.4 : 1)
                    Text(ProviderStyle.title(provider)).frame(minWidth: 84, alignment: .leading)
                        .foregroundStyle(hidden ? .secondary : .primary)
                    Spacer()
                    if model.dockAccount(for: provider).canChoose(in: provider) {
                        accountPicker(provider).settingsPickerSizing(width: 126)
                    }
                    DockFocusPicker(model: model, provider: provider, title: "Limit")
                        .labelsHidden().settingsPickerSizing(width: 144)
                        .help("Limit window shown in Edge Dock")
                }.settingsTarget(.provider(provider.id))
            }
        } header: {
            HStack(spacing: 10) {
                Text("Show & reorder")
                Spacer()
                Text("Dock account").frame(width: 126)
                Text("Dock limit").frame(width: 144)
            }
        } footer: {
            Text(
                "Hidden providers still refresh. Automatic shows the most constrained window."
            )
        }
    }

    private func moveButton(_ symbol: String, provider: UsageProvider, to destination: Int, disabled: Bool)
        -> some View
    {
        Button {
            guard let source = model.orderedProviders.firstIndex(where: { $0.id == provider.id }) else { return }
            model.moveProviders(from: IndexSet(integer: source), to: destination)
        } label: {
            Image(systemName: symbol).font(.system(size: 9, weight: .semibold)).frame(width: 18, height: 11)
        }
        .buttonStyle(.borderless).disabled(disabled)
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
                Text(account.title(in: provider)).tag(account)
            }
        }.labelsHidden().help("Account shown in Edge Dock")
    }
}
