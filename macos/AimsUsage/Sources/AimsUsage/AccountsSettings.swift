import AppKit
import SwiftUI
import UsageCore

struct AccountsSettings: View {
    let model: UsageModel
    let switching: Bool
    @State private var accounts: AccountsModel
    @State private var sheet: Sheet?
    @Environment(\.settingsHighlight) private var highlight
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(model: UsageModel, switching: Bool) {
        self.model = model
        self.switching = switching
        _accounts = State(
            initialValue: model.statusFixtureURL.map(AccountsModel.preview)
                ?? AccountsModel(
                    terminalCommand: model.terminalLoginCommand,
                    terminalDidFinish: { [weak model] in await model?.health.recheckAfterChange() },
                    run: model.runAims))
    }

    private var singleAccountProviders: [UsageProvider] {
        let managed = Set(accounts.tools.map(\.tool)).union(["claude", "codex"])
        return (model.snapshot?.providers ?? []).filter { $0.isDiscovered && !managed.contains($0.id) }
    }

    var body: some View {
        ScrollViewReader { scroll in
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    if let error = accounts.error {
                        Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
                    }
                    if !accounts.loaded {
                        ProgressView().frame(maxWidth: .infinity)
                    }
                    if switching {
                        AccountsAdvanced(accounts: accounts)
                    } else {
                        healthBanner(scroll)
                        ForEach(accounts.tools) { tool in
                            managedGroup(tool).settingsTarget(.provider(tool.id))
                        }
                        ForEach(singleAccountProviders) { provider in
                            SingleAccountGroup(model: model, provider: provider, readOnly: accounts.readOnly)
                                .settingsTarget(.provider(provider.id))
                        }
                        if accounts.loaded, accounts.tools.isEmpty, singleAccountProviders.isEmpty, accounts.error == nil {
                            Text("No accounts yet.").foregroundStyle(.secondary)
                        }
                    }
                }
                .frame(maxWidth: 704)
                .padding(20)
                .frame(maxWidth: .infinity, alignment: .center)
            }
            .id(switching)
            .onChange(of: accounts.loaded) {
                // The first search jump can precede the asynchronous profile list.
                if accounts.loaded, let highlight { scroll.scrollTo(highlight, anchor: .center) }
            }
        }
        .task { await accounts.load() }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            Task { await accounts.load() }
        }
        .sheet(item: $sheet) { sheet in
            switch sheet {
            case .add(let tool, let title, let adopt):
                AddAccountSheet(tool: tool, title: title, accounts: accounts, adopt: adopt) {
                    await model.reloadAccountUsage()
                    await model.health.recheckAfterChange()
                }
            case .remove(let tool, let title, let account):
                RemoveAccountSheet(
                    tool: tool.id, title: title, name: account.name, email: account.email, adopted: account.existing,
                    accounts: accounts) {
                    if tool.kind == "meter" { await model.reloadAccountUsage() }
                    await model.health.recheckAfterChange()
                }
            }
        }
    }

    private func managedGroup(_ tool: ToolAccounts) -> some View {
        let title = tool.tool == "claude" ? "Claude" : tool.title
        let capabilities = AccountCapabilities(tool)
        return AccountProviderGroup(id: tool.tool, title: title) {
            if capabilities.hasNativeAccount {
                NativeAccountRow(
                    model: model, provider: nativeUsage(tool.id), id: tool.id, cli: tool.id, title: title,
                    readOnly: accounts.readOnly || accounts.isBusy(tool.id),
                    keepLogin: capabilities.canKeepNativeLogin && tool.installed
                        ? { sheet = .add(tool, title, adopt: true) } : nil)
            } else if tool.profiles.isEmpty {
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
                AccountRow(tool: tool, account: account, accounts: accounts) {
                    accounts.clearError(tool.tool, account.name)
                    sheet = .remove(tool, title, account)
                }
                .id("\(tool.id)/\(account.id)")
            }
        } headerAction: {
            if capabilities.allows(.login) {
                Button { sheet = .add(tool, title, adopt: false) } label: {
                    Label("Add account", systemImage: "plus")
                }
                .controlSize(.small)
                .disabled(accounts.readOnly || !tool.installed || accounts.isBusy(tool.id))
                .help(tool.installed ? "aims login \(tool.id) <profile>" : "Install \(title) to add an account.")
            }
        }
    }

    private enum Sheet: Identifiable {
        case add(ToolAccounts, String, adopt: Bool)
        case remove(ToolAccounts, String, AccountStatus)

        var id: String {
            switch self {
            case .add(let tool, _, let adopt): "\(adopt ? "adopt" : "add")/\(tool.id)"
            case .remove(let tool, _, let account): "remove/\(tool.id)/\(account.name)"
            }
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
        let native = accounts.tools.filter { AccountCapabilities($0).hasNativeAccount }.compactMap { nativeUsage($0.id) }
        let single = (singleAccountProviders + native).map {
            Attention(id: $0.id, name: ProviderStyle.title($0), status: AccountAvailability($0))
        }
        return (managed + single).filter { $0.status.needsAttention }
    }

    private func nativeUsage(_ id: String) -> UsageProvider? {
        model.snapshot?.providers.first { $0.id == id && !$0.rows.contains { $0.profile != nil } }
    }

    @ViewBuilder private func healthBanner(_ scroll: ScrollViewProxy) -> some View {
        let allIssues = attention
        let logins = allIssues.filter { $0.status == .needsLogin }
        let issues = logins.isEmpty ? allIssues : logins
        if let first = issues.first {
            let subject = issues.count == 1 ? "1 account needs" : "\(issues.count) accounts need"
            let message = logins.isEmpty ? "\(subject) attention" : "\(subject) a new login"
            HStack(spacing: 8) {
                Label(issues.count == 1 ? "\(message) · \(first.name)" : message, systemImage: "exclamationmark.circle.fill")
                    .foregroundStyle(.orange)
                Spacer()
                Button(issues.count == 1 ? "Show" : "Show first") {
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
