import AppKit
import SwiftUI
import UsageCore

struct AccountRow: View {
    let tool: ToolAccounts
    let account: AccountStatus
    let accounts: AccountsModel
    let remove: () -> Void
    @State private var showsLimits = false
    @State private var confirmsLogout = false

    private var key: String { accounts.key(tool.tool, account.name) }
    private var title: String { tool.tool == "claude" ? "Claude" : tool.title }
    private var status: AccountAvailability { AccountAvailability(account) }
    private var capabilities: AccountCapabilities { AccountCapabilities(tool) }
    var body: some View {
        let verified = accounts.verification(tool.tool, account)
        let loginEnd = account.loginEnd(at: .now)
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 10) {
                identity(confirmed: verified?.match == true && verified?.error == nil)
                Spacer(minLength: 4)
                AccountStatusLabel(status: status)
                if status == .needsLogin || loginEnd != nil, capabilities.allows(.login) {
                    Button("Log in") {
                        Task { _ = await accounts.openLogin(tool.tool, account.name) }
                    }
                    .controlSize(.small)
                    .disabled(accounts.readOnly)
                    .help(AccountCommand.help(AccountCommand.login(tool.tool, account.name)))
                }
                actions
            }
            .disabled(accounts.isBusy(tool.tool, account.name))
            if let loginEnd {
                Label(
                    "Login ends \(loginEnd.formatted(.dateTime.day().month(.abbreviated).hour().minute()))",
                    systemImage: "key.fill"
                )
                .font(.callout).foregroundStyle(.orange)
                .help("Only a new login extends it.")
            }
            ForEach(account.modelLimits(at: .now), id: \.model) { limit in
                Label(
                    limit.readyAt.map {
                        "\(limit.model) limited until \($0.formatted(.dateTime.day().month(.abbreviated).hour().minute()))"
                    } ?? "\(limit.model) limited",
                    systemImage: "clock.fill"
                )
                .font(.callout).foregroundStyle(.orange)
                .help(["Other models still work.", limit.detail].compactMap { $0 }.joined(separator: "\n"))
            }
            if let verified, !verified.match || verified.error != nil { verificationWarning(verified) }
            if let error = accounts.changeErrors[key] {
                Label(error, systemImage: "exclamationmark.triangle")
                    .font(.caption).foregroundStyle(.orange).textSelection(.enabled)
            }
        }
        .padding(.horizontal, 12).padding(.vertical, 9)
        .confirmationDialog("Log \(account.name) out?", isPresented: $confirmsLogout) {
            Button("Log out", role: .destructive) { Task { await accounts.logout(tool.tool, account.name) } }
        } message: {
            Text("Logging in again needs a browser.")
        }
        .sheet(isPresented: $showsLimits) {
            AccountLimitsSheet(tool: tool.tool, name: account.name, accounts: accounts)
        }
    }

    private func identity(confirmed: Bool) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                Text(account.name).fontWeight(.semibold).lineLimit(1).truncationMode(.middle).help(account.name)
                if account.active {
                    DefaultProfileBadge()
                }
            }
            let plan = account.plan.flatMap { $0.isEmpty ? nil : ProviderStyle.planLabel(AccountStatus.shortPlan($0)) }
            let subtitle = ([account.email ?? "Email unknown"] + [plan].compactMap { $0 }).joined(separator: " · ")
            HStack(spacing: 4) {
                Text(subtitle).font(.callout).foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.middle).help(subtitle)
                if confirmed {
                    Image(systemName: "checkmark.seal.fill").font(.callout).foregroundStyle(.green)
                        .accessibilityLabel("Sign-in confirmed").help("Sign-in confirmed")
                }
            }
        }
    }

    private var actions: some View {
        Menu {
            if capabilities.allows(.use) {
                Button("Make default") { Task { await accounts.use(tool, account.name) } }
                    .disabled(account.active || accounts.readOnly || accounts.isBusy(tool.tool))
                    .help(AccountCommand.help(AccountCommand.makeDefault(tool.id, account.name, global: tool.kind != "meter")))
            }
            if capabilities.allows(.hold), let held = account.held {
                Button(held ? "Resume rotation" : "Pause rotation") {
                    Task { await accounts.setInRotation(tool.tool, account.name, held) }
                }
                .disabled(accounts.readOnly)
                .help(AccountCommand.help(AccountCommand.rotation(tool.tool, account.name, resume: held)))
            }
            if capabilities.allows(.limits) {
                Button("Limits…") { showsLimits = true }
                    .disabled(account.thresholds == nil)
                    .help("aims failover threshold \(tool.tool) \(account.name)")
            }
            if capabilities.allows(.verify) {
                Button("Verify") { Task { await accounts.verify(tool.tool) } }
                    .disabled(accounts.isBusy(tool.tool))
                    .help(AccountCommand.help(AccountCommand.verify(tool.tool)))
            }
            if capabilities.allows(.clear) {
                Button("Clear limit marks") { Task { await accounts.clear(tool.tool, account.name) } }
                    .disabled(accounts.readOnly)
                    .help(AccountCommand.help(AccountCommand.clear(tool.tool, account.name)))
            }
            if !account.dir.isEmpty {
                Button("Show folder") {
                    NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: account.dir)])
                }
                .disabled(accounts.readOnly)
            }
            if capabilities.allows(.logout) || capabilities.allows(.remove) { Divider() }
            if capabilities.allows(.logout) {
                Button("Log out…", role: .destructive) { confirmsLogout = true }
                    .disabled(accounts.readOnly || account.loggedIn == false)
                    .help(AccountCommand.help(AccountCommand.logout(tool.tool, account.name)))
            }
            if capabilities.allows(.remove) {
                Button("Remove…", role: .destructive, action: remove)
                    .disabled(accounts.readOnly)
                    .help(AccountCommand.help(AccountCommand.remove(tool.tool, account.name, purge: false)))
            }
        } label: {
            Image(systemName: "ellipsis.circle")
        }
        .menuStyle(.borderlessButton).menuIndicator(.hidden).frame(width: 24)
        .help("Account actions").accessibilityLabel("\(title) \(account.name) account actions")
    }

    private func verificationWarning(_ verified: VerifiedAccount) -> some View {
        let text = if verified.error != nil {
            "Couldn’t verify"
        } else {
            "\(title) says \(verified.email ?? "another account")"
        }
        return Label(text, systemImage: "exclamationmark.circle.fill")
            .foregroundStyle(.red)
            .font(.callout).lineLimit(2).fixedSize(horizontal: false, vertical: true).help(verified.error ?? text).textSelection(.enabled)
    }
}
