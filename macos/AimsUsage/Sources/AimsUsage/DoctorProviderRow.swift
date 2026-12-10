import SwiftUI

struct DoctorProviderRow: View {
    let provider: DoctorReport.Provider
    let model: UsageModel
    @State private var accounts: AccountsModel
    @State private var isAdding = false

    init(provider: DoctorReport.Provider, model: UsageModel) {
        self.provider = provider
        self.model = model
        _accounts = State(initialValue: AccountsModel(
            terminalCommand: model.terminalLoginCommand,
            terminalDidFinish: { [weak model] in await model?.health.recheckAfterChange() },
            run: model.runAims))
    }

    var body: some View {
        HStack(spacing: 10) {
            HStack(spacing: 10) {
                ProviderMark(id: provider.id, size: 20)
                VStack(alignment: .leading, spacing: 3) {
                    Text(provider.title)
                    Label {
                        Text(provider.summary)
                    } icon: {
                        HealthStatusIcon(status: provider.status)
                    }
                    .font(.caption).foregroundStyle(.secondary)
                }
            }
            .help(provider.installationDetail)
            Spacer(minLength: 8)
            if let nativeAccount = provider.nativeAccount {
                HealthActionButton(check: nativeAccount, health: model.health)
            } else if provider.accountNames != nil, AccountCapabilities(provider.tool).allows(.login) {
                Button("Add account") { isAdding = true }
                    .controlSize(.small)
                    .disabled(model.health.isBusy || accounts.isBusy(provider.id))
                    .accessibilityLabel("Add \(provider.title) account")
                    .help(AccountCommand.help(AccountCommand.login(provider.id, "<name>")))
            }
        }
        .sheet(isPresented: $isAdding) {
            AddAccountSheet(
                tool: provider.tool, title: provider.title, accounts: accounts, adopt: false,
                knownAccountNames: provider.accountNames) {}
        }
    }
}
