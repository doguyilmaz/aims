import SwiftUI
import UsageCore

struct ProviderSettings: View {
    @Bindable var model: UsageModel

    var body: some View {
        Form {
            Section {
                let providers = model.orderedProviders
                if providers.isEmpty {
                    Text("Providers appear after usage has loaded.").foregroundStyle(.secondary)
                }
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
                        Text(ProviderStyle.title(provider)).frame(minWidth: 96, alignment: .leading)
                            .foregroundStyle(hidden ? .secondary : .primary)
                        Spacer()
                        if model.dockAccount(for: provider.id).canChoose(in: provider) {
                            accountPicker(provider).settingsPickerSizing(width: 140)
                        }
                        DockFocusPicker(model: model, provider: provider, title: "Limit")
                            .labelsHidden().settingsPickerSizing(width: 160)
                            .help("Limit window shown in Edge Dock")
                    }
                }
            } header: {
                Text("Order, visibility & Edge Dock reading")
            } footer: {
                Text(
                    "The menu, overview and Edge Dock follow this order and hide providers you switch off; aims still reads them. Automatic shows the most constrained current window; an account shows only that account's usage."
                )
            }
        }.formStyle(.grouped)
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
        let selected = model.dockAccount(for: provider.id)
        return Picker(
            "Account",
            selection: Binding(
                get: { model.dockAccount(for: provider.id) },
                set: { model.setDockAccount($0, for: provider.id) })
        ) {
            ForEach(DockAccountFocus.options(for: provider, including: selected)) { account in
                Text(account.title(in: provider)).tag(account)
            }
        }.labelsHidden().help("Account shown in Edge Dock")
    }
}
