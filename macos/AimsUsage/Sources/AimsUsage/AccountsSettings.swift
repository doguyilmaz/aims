import SwiftUI
import UsageCore

struct AccountsSettings: View {
    let model: UsageModel
    @State private var accounts: AccountsModel
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(model: UsageModel) {
        self.model = model
        _accounts = State(
            initialValue: model.statusFixtureURL.map(AccountsModel.preview)
                ?? AccountsModel(run: { try await model.runAims($0) }))
    }

    private var singleAccountProviders: [UsageProvider] {
        let managed = Set(accounts.tools.map(\.tool)).union(["claude", "codex"])
        return (model.snapshot?.providers ?? []).filter { $0.isDiscovered && !managed.contains($0.id) }
    }

    var body: some View {
        ScrollViewReader { scroll in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 18) {
                    if let error = accounts.error {
                        Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
                    }
                    if !attention.isEmpty { healthBanner(scroll) }
                    if !accounts.loaded {
                        ProgressView().frame(maxWidth: .infinity)
                    }
                    ForEach(accounts.tools) { tool in
                        managedGroup(tool)
                    }
                    ForEach(singleAccountProviders) { provider in
                        SingleAccountGroup(model: model, provider: provider)
                    }
                    if !accounts.tools.isEmpty || accounts.globalThresholds != nil {
                        AccountsAdvanced(accounts: accounts)
                    }
                    if accounts.loaded, accounts.tools.isEmpty, singleAccountProviders.isEmpty, accounts.error == nil {
                        Text("No accounts yet.").foregroundStyle(.secondary)
                    }
                }
                .padding(.horizontal, 24).padding(.vertical, 8)
            }
        }
        .task { await accounts.load() }
    }

    private func managedGroup(_ tool: ToolAccounts) -> some View {
        AccountProviderGroup(id: tool.tool, title: tool.tool == "claude" ? "Claude" : tool.title) {
            if tool.profiles.isEmpty {
                Text("No accounts yet.").foregroundStyle(.secondary).padding(12)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if let error = accounts.changeErrors[tool.tool] {
                Label(error, systemImage: "exclamationmark.triangle")
                    .font(.caption).foregroundStyle(.orange).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading).padding(12)
            }
            ForEach(tool.profiles) { account in
                if account.id != tool.profiles.first?.id { Divider().padding(.horizontal, 12) }
                AccountRow(tool: tool, account: account, accounts: accounts).id("\(tool.id)/\(account.id)")
            }
        } headerAction: {
            EmptyView()
        }
    }

    private struct Attention {
        let id: String
        let name: String
        let status: AccountAvailability
    }

    private var attention: [Attention] {
        let managed = accounts.tools.flatMap { tool in
            tool.profiles.map {
                Attention(
                    id: "\(tool.id)/\($0.id)", name: "\(tool.tool == "claude" ? "Claude" : tool.title) “\($0.name)”",
                    status: AccountAvailability($0))
            }
        }
        let single = singleAccountProviders.map {
            Attention(id: $0.id, name: ProviderStyle.title($0), status: AccountAvailability($0))
        }
        return (managed + single).filter { $0.status.needsAttention }
    }

    @ViewBuilder private func healthBanner(_ scroll: ScrollViewProxy) -> some View {
        let logins = attention.filter { $0.status == .needsLogin }
        let issues = logins.isEmpty ? attention : logins
        if let first = issues.first {
            let subject = issues.count == 1 ? "1 account needs" : "\(issues.count) accounts need"
            let message = logins.isEmpty ? "\(subject) attention" : "\(subject) a new login"
            HStack(spacing: 8) {
                Label("\(message) · \(first.name)", systemImage: "exclamationmark.circle.fill")
                    .foregroundStyle(.orange)
                Spacer()
                Button("Show") {
                    withAnimation(reduceMotion ? nil : .easeInOut(duration: 0.2)) {
                        scroll.scrollTo(first.id, anchor: .center)
                    }
                }.controlSize(.small)
            }
            .padding(10)
            .background(.orange.opacity(0.09), in: RoundedRectangle(cornerRadius: 8))
        }
    }
}
