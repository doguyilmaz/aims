import AppKit
import SwiftUI
import UsageCore

struct AccountRow: View {
    let tool: ToolAccounts
    let account: AccountStatus
    let accounts: AccountsModel
    @State private var showsLimits = false

    private var key: String { "\(tool.tool)/\(account.name)" }
    private var title: String { tool.tool == "claude" ? "Claude" : tool.title }
    private var status: AccountAvailability { AccountAvailability(account) }
    private var busy: Bool {
        accounts.changing.contains(key) || accounts.verifying.contains(tool.tool) || accounts.switching == key
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 10) {
                identity
                Spacer(minLength: 4)
                AccountStatusLabel(status: status)
                if status == .needsLogin {
                    Button("Log in") {
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString("aims login \(tool.tool) \(account.name)", forType: .string)
                    }
                    .controlSize(.small)
                    .disabled(accounts.readOnly)
                    .help("aims login \(tool.tool) \(account.name)")
                }
                actions
            }
            .disabled(busy)
            if let verified = account.verified { verification(verified) }
            if let error = accounts.changeErrors[key] {
                Label(error, systemImage: "exclamationmark.triangle")
                    .font(.caption).foregroundStyle(.orange).textSelection(.enabled)
            }
        }
        .padding(.horizontal, 12).padding(.vertical, 8)
        .sheet(isPresented: $showsLimits) {
            AccountLimitsSheet(tool: tool.tool, name: account.name, accounts: accounts)
        }
    }

    private var identity: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                Text(account.name).fontWeight(.semibold).lineLimit(1).help(account.name)
                if account.active {
                    Text("Default").font(.caption2.weight(.medium))
                        .padding(.horizontal, 6).padding(.vertical, 1)
                        .background(.green.opacity(0.15), in: Capsule()).foregroundStyle(.green)
                }
            }
            let plan = account.plan.flatMap { $0.isEmpty ? nil : ProviderStyle.planLabel(AccountStatus.shortPlan($0)) }
            let subtitle = ([account.email ?? "Email unknown"] + [plan].compactMap { $0 }).joined(separator: " · ")
            Text(subtitle).font(.callout).foregroundStyle(.secondary)
                .lineLimit(1).truncationMode(.middle).help(subtitle)
        }
        .layoutPriority(1)
    }

    private var actions: some View {
        Menu {
            Button("Make default") { Task { await accounts.use(tool.tool, account.name) } }
                .disabled(account.active || accounts.readOnly || accounts.switching != nil)
                .help("aims use --global \(tool.tool) \(account.name)")
            if let held = account.held {
                Button(held ? "Resume rotation" : "Pause rotation") {
                    Task { await accounts.setInRotation(tool.tool, account.name, held) }
                }
                .disabled(accounts.readOnly)
                .help("aims hold \(tool.tool) \(account.name)\(held ? " --off" : "")")
            }
            Button("Limits…") { showsLimits = true }
                .disabled(account.thresholds == nil)
                .help("aims failover threshold \(tool.tool) \(account.name)")
            Button("Verify") { Task { await accounts.verify(tool.tool) } }
                .help("aims status \(tool.tool) --verify --json")
            Button("Show folder") {
                NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: account.dir)])
            }
            .disabled(accounts.readOnly)
        } label: {
            Image(systemName: "ellipsis")
        }
        .menuStyle(.borderlessButton).menuIndicator(.hidden).frame(width: 24)
        .accessibilityLabel("\(title) \(account.name) account actions")
    }

    private func verification(_ verified: VerifiedAccount) -> some View {
        let text = if verified.error != nil {
            "Couldn’t verify"
        } else if verified.match {
            "Confirmed"
        } else {
            "\(title) says \(verified.email ?? "another account")"
        }
        return Label(text, systemImage: verified.match ? "checkmark.circle.fill" : "exclamationmark.circle.fill")
            .foregroundStyle(verified.match ? Color.green : .red)
            .font(.caption).lineLimit(1).help(verified.error ?? text).textSelection(.enabled)
    }
}
