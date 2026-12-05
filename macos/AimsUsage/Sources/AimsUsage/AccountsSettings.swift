import AppKit
import SwiftUI
import UsageCore

struct AccountsSettings: View {
    @State private var accounts: AccountsModel

    init(model: UsageModel) {
        _accounts = State(
            initialValue: model.statusFixtureURL.map(AccountsModel.preview)
                ?? AccountsModel(run: { try await model.runAims($0) }))
    }

    var body: some View {
        Form {
            if let error = accounts.error {
                Section { Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.orange) }
            }
            if !accounts.loaded {
                Section { ProgressView().frame(maxWidth: .infinity) }
            } else if accounts.tools.isEmpty, accounts.error == nil {
                Section { Text("No accounts yet. Run aims init in Terminal.").foregroundStyle(.secondary) }
            }
            if !accounts.tools.isEmpty { GlobalThresholdsSection(accounts: accounts) }
            ForEach(accounts.tools) { tool in
                Section {
                    if tool.profiles.isEmpty {
                        Text("No accounts yet. Run aims login \(tool.tool) in Terminal.").foregroundStyle(.secondary)
                    }
                    ForEach(tool.profiles) { account in
                        AccountRow(tool: tool, account: account, accounts: accounts)
                    }
                } header: {
                    HStack {
                        Text(tool.title)
                        Spacer()
                        if let strategy = tool.strategy, tool.profiles.count > 1 {
                            Picker(
                                "Account choice",
                                selection: Binding(
                                    get: { strategy },
                                    set: { value in Task { await accounts.setStrategy(tool.tool, value) } })
                            ) {
                                Text("In order").tag("order")
                                Text("Reset first").tag("reset-first")
                            }
                            .pickerStyle(.menu).labelsHidden().fixedSize().controlSize(.small)
                            .disabled(accounts.readOnly || accounts.changing.contains(tool.tool))
                            .help(
                                "In order: the active account first, then your order. Reset first: the usable account whose weekly limit resets soonest, so quota is not lost at the reset. aims failover strategy \(tool.tool)")
                        }
                        if !tool.profiles.isEmpty {
                            Button(accounts.verifying.contains(tool.tool) ? "Verifying…" : "Verify") {
                                Task { await accounts.verify(tool.tool) }
                            }
                            .controlSize(.small).disabled(accounts.verifying.contains(tool.tool))
                            .help("Ask \(tool.title) which account each login belongs to. Free; changes nothing.")
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .task { await accounts.load() }
    }
}

private struct AccountRow: View {
    let tool: ToolAccounts
    let account: AccountStatus
    let accounts: AccountsModel

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            details.opacity(account.held == true ? 0.55 : 1)
            AccountRotationControls(tool: tool, account: account, accounts: accounts)
        }.padding(.vertical, 2)
    }

    private var details: some View {
        HStack(alignment: .top, spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(account.name).font(.body.weight(.semibold))
                    if account.held == true { badge("On hold", .secondary) }
                    if account.active { badge("New sessions", .green) }
                    if account.pinned { badge("Pinned", .blue) }
                }
                Text(identity).font(.callout).foregroundStyle(.secondary).textSelection(.enabled)
                Text(state.text).font(.callout).foregroundStyle(state.tint)
                if let verified = account.verified { verifiedLine(verified) }
                HStack(spacing: 8) {
                    if let lastUsed = account.lastUsed {
                        Text("Last used \(lastUsed, style: .relative) ago")
                    }
                    Button("Show folder") {
                        NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: account.dir)])
                    }.buttonStyle(.link)
                }.font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            action
        }
    }

    private var identity: String {
        var parts = [account.email ?? "No email known"]
        if let plan = account.plan, !plan.isEmpty { parts.append(AccountStatus.shortPlan(plan)) }
        if let method = account.method, !method.isEmpty { parts.append(method) }
        return parts.joined(separator: " · ")
    }

    private var state: (text: String, tint: Color) {
        if account.needsLogin { return ("Needs a new login", .red) }
        if account.stale == true { return ("Shows an earlier login's details; log in again to refresh them", .orange) }
        if let sameAs = account.sameAs { return ("Same account as \(sameAs)", .orange) }
        if account.usable { return ("Ready", .green) }
        let reason = account.reasons?.joined(separator: ", ") ?? "Not usable now"
        if let readyAt = account.readyAt, readyAt > .now {
            return ("\(reason) · works again \(readyAt.formatted(date: .abbreviated, time: .shortened))", .orange)
        }
        return (reason, .orange)
    }

    @ViewBuilder private func verifiedLine(_ v: VerifiedAccount) -> some View {
        if let error = v.error {
            Label("Not verified: \(error)", systemImage: "questionmark.circle").foregroundStyle(.orange)
                .font(.callout)
        } else if !v.match {
            Label(
                "\(tool.title) says \(v.email ?? "another account"), not \(account.email ?? "the email aims shows")",
                systemImage: "xmark.octagon.fill"
            ).foregroundStyle(.red).font(.callout).textSelection(.enabled)
        } else {
            let said = v.plan.map(AccountStatus.shortPlan)
            let known = account.plan.map(AccountStatus.shortPlan)
            let planNote = said.map { said in known != nil && known != said ? " · plan is now \(said)" : " · \(said)" } ?? ""
            Label("\(tool.title) confirms \(v.email ?? "")\(planNote)", systemImage: "checkmark.seal.fill")
                .foregroundStyle(known != nil && said != nil && known != said ? .orange : .green).font(.callout)
                .textSelection(.enabled)
        }
    }

    @ViewBuilder private var action: some View {
        if account.needsLogin {
            Button("Copy login command") {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString("aims login \(tool.tool) \(account.name)", forType: .string)
            }.help("Logging in needs a browser. Paste this in Terminal.")
        } else if !account.active {
            Button(accounts.switching == "\(tool.tool)/\(account.name)" ? "Switching…" : "Use for new sessions") {
                Task { await accounts.use(tool.tool, account.name) }
            }
            .disabled(accounts.switching != nil)
            .help("aims use --global \(tool.tool) \(account.name): new sessions in folders without their own order start here.")
        }
    }

    private func badge(_ text: String, _ tint: some ShapeStyle) -> some View {
        Text(text).font(.caption2.weight(.medium)).padding(.horizontal, 6).padding(.vertical, 1)
            .background(tint.opacity(0.15), in: Capsule()).foregroundStyle(tint)
    }
}
