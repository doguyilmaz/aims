import AppKit
import SwiftUI
import UsageCore

struct AccountsSettings: View {
    let model: UsageModel
    let switching: Bool
    @State private var accounts: AccountsModel
    @State private var sheet: Sheet?
    @State private var scrollerStyle = NSScroller.preferredScrollerStyle
    @Environment(\.settingsHighlight) private var highlight
    @Binding var filter: ProfileFilter

    let showProfiles: (SettingsTarget) -> Void

    init(model: UsageModel, switching: Bool, filter: Binding<ProfileFilter>, showProfiles: @escaping (SettingsTarget) -> Void) {
        self.showProfiles = showProfiles
        _filter = filter
        self.model = model
        self.switching = switching
        _accounts = State(
            initialValue: model.statusFixtureURL.map(AccountsModel.preview)
                ?? AccountsModel(
                    terminalCommand: model.terminalLoginCommand,
                    terminalDidFinish: { [weak model] in await model?.health.recheckAfterChange() },
                    run: model.runAims))
    }

    var body: some View {
        let directory = ProfileDirectory(
            tools: accounts.tools, providers: model.snapshot?.providers ?? [], filter: filter,
            verification: accounts.verification)
        GeometryReader { panel in
            // The filter and rows share the pane width even when filtering hides the scrollbar.
            let column = AccountColumn(paneWidth: panel.size.width, style: scrollerStyle)
            VStack(alignment: .leading, spacing: 0) {
                if !switching, accounts.loaded, !directory.isEmpty || filter != ProfileFilter() {
                    ProfileFilterBar(filter: $filter, attentionCount: directory.attentionCount)
                        .settingsTarget(.profileFilter)
                        .frame(width: column.width)
                        .padding(.leading, column.leading)
                        .padding(.top, 16).padding(.bottom, 10)
                }
                list(directory, column: column)
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: NSScroller.preferredScrollerStyleDidChangeNotification)) { _ in
            scrollerStyle = NSScroller.preferredScrollerStyle
        }
    }

    private func list(_ directory: ProfileDirectory, column: AccountColumn) -> some View {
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
                        AccountsAdvanced(accounts: accounts, showProfiles: showProfiles)
                    } else {
                        ForEach(directory.groups) { group in
                            managedGroup(group).settingsTarget(.provider(group.id))
                        }
                        if !directory.singles.isEmpty {
                            SingleAccountGroup(model: model, providers: directory.singles, readOnly: accounts.readOnly)
                        }
                        if accounts.loaded, directory.isEmpty, accounts.error == nil {
                            if filter != ProfileFilter() {
                                ContentUnavailableView {
                                    Label("No matching profiles", systemImage: "person.crop.circle")
                                } actions: {
                                    Button("Clear filters") { filter = ProfileFilter() }
                                }.padding(.top, 32)
                            } else {
                                Text("No accounts yet.").foregroundStyle(.secondary)
                            }
                        }
                    }
                }
                .frame(width: column.width)
                .padding(.leading, column.leading)
                .padding(.bottom, 20).padding(.top, switching ? 20 : 8)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .id(switching)
            .onChange(of: accounts.loaded) {
                // The first search jump can precede the asynchronous profile list.
                if accounts.loaded, let highlight { scroll.scrollTo(highlight, anchor: .center) }
            }
        }
        .task { await accounts.load() }
        .task(id: switching) {
            if switching { await accounts.loadOnwardTools() }
        }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            Task { await accounts.load() }
            if switching { Task { await accounts.loadOnwardTools() } }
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

    private func managedGroup(_ group: ProfileDirectory.Group) -> some View {
        let tool = group.tool
        let title = tool.tool == "claude" ? "Claude" : tool.title
        let capabilities = AccountCapabilities(tool)
        return AccountProviderGroup(id: tool.tool, title: title) {
            if capabilities.hasNativeAccount {
                NativeAccountRow(
                    model: model, provider: ProfileDirectory.nativeUsage(tool.id, in: model.snapshot?.providers ?? []), id: tool.id, cli: tool.id, title: title,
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
            ForEach(group.profiles) { account in
                if account.id != group.profiles.first?.id { Divider().padding(.horizontal, 12) }
                AccountRow(tool: tool, account: account, accounts: accounts) {
                    accounts.clearError(tool.tool, account.name)
                    sheet = .remove(tool, title, account)
                }
                .settingsTarget(.profile(tool.id, account.id))
            }
        } headerAction: {
            if capabilities.allows(.login), !filter.onlyAttention {
                Button { sheet = .add(tool, title, adopt: false) } label: {
                    Label("Add account", systemImage: "plus")
                }
                .controlSize(.small)
                .disabled(accounts.readOnly || !tool.installed || accounts.isBusy(tool.id))
                .accessibilityLabel("Add \(title) account")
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
}

struct AccountColumn {
    let width: CGFloat
    let leading: CGFloat

    init(paneWidth: CGFloat, style: NSScroller.Style) {
        let gutter = style == .legacy ? NSScroller.scrollerWidth(for: .regular, scrollerStyle: style) : 0
        let available = max(0, paneWidth - gutter)
        width = min(704, max(0, available - 40))
        leading = floor((available - width) / 2)
    }
}
