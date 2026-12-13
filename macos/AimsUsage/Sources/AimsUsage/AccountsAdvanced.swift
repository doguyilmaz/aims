import SwiftUI
import UsageCore

struct AccountsAdvanced: View {
    let accounts: AccountsModel
    let showProfiles: (SettingsTarget) -> Void

    private var tools: [ToolAccounts] {
        accounts.tools.filter { tool in
            let capabilities = AccountCapabilities(tool)
            return tool.profiles.count > 1
                && (capabilities.allows(.order) || (capabilities.allows(.strategy) && tool.strategy != nil))
        }
    }

    var body: some View {
        GlobalThresholdsSection(accounts: accounts)
        if tools.isEmpty && accounts.loaded {
            Text("Add a second account for a provider to choose its switching order.")
                .foregroundStyle(.secondary)
        }
        ForEach(tools) { tool in
            let capabilities = AccountCapabilities(tool)
            AccountProviderGroup(id: tool.id, title: tool.tool == "claude" ? "Claude" : tool.title) {
                VStack(alignment: .leading, spacing: 10) {
                    if capabilities.allows(.strategy), let strategy = tool.strategy {
                        HStack {
                            Text("Account choice")
                            Spacer()
                            if accounts.readOnly {
                                Text(strategy == "reset-first" ? "Soonest reset first" : "In order")
                                    .foregroundStyle(.secondary)
                            } else {
                                strategyPicker(tool.tool, strategy).labelsHidden()
                            }
                        }
                        if capabilities.allows(.order) { Divider() }
                    }
                    if capabilities.allows(.order) { orderEditor(tool) }
                    if let error = accounts.changeErrors[tool.tool] {
                        Text(error).font(.caption).foregroundStyle(.orange)
                    }
                }.padding(12)
                    .disabled(accounts.readOnly || accounts.isBusy(tool.tool))
            } headerAction: {
                if accounts.error == nil, !accounts.isBusy(tool.tool), let choice = SessionChoice(tool) {
                    SessionChoiceButton(choice: choice) { showProfiles(.profile(tool.id, choice.name)) }
                }
            }
            .settingsTarget(.provider(tool.id))
        }
    }

    private func strategyPicker(_ tool: String, _ strategy: String) -> some View {
        Picker(
            "Account choice",
            selection: Binding(
                get: { strategy },
                set: { value in Task { await accounts.setStrategy(tool, value) } })
        ) {
            Text("In order").tag("order")
            Text("Soonest reset first").tag("reset-first")
        }
        .controlSize(.regular)
        .help("aims failover strategy \(tool) [order|reset-first]")
    }

    private func orderEditor(_ tool: ToolAccounts) -> some View {
        let names = tool.profiles.map(\.name)
        return VStack(alignment: .leading, spacing: 4) {
            Text(tool.strategy == "reset-first"
                ? "Account order · used when resets match"
                : "Account order · first available account")
                .font(.callout).foregroundStyle(.secondary)
            ForEach(Array(tool.profiles.enumerated()), id: \.element.id) { index, profile in
                HStack(spacing: 8) {
                    Text("\(index + 1)").monospacedDigit().font(.callout).foregroundStyle(.secondary)
                        .frame(minWidth: names.count > 9 ? 20 : 14, alignment: .trailing)
                    Text(profile.name).lineLimit(1).truncationMode(.middle).help(profile.name)
                    if profile.active { DefaultProfileBadge() }
                    Spacer(minLength: 4)
                    let status = AccountAvailability(profile)
                    if status != .ready {
                        AccountStatusLabel(status: status).frame(maxWidth: 250, alignment: .trailing)
                    }
                    moveButton("up", tool: tool.tool, names: names, index: index, destination: index - 1)
                    moveButton("down", tool: tool.tool, names: names, index: index, destination: index + 1)
                }
            }
        }
        .help("aims order --global \(tool.tool) <profiles>. The first account becomes the default.")
    }

    private func moveButton(_ direction: String, tool: String, names: [String], index: Int, destination: Int) -> some View {
        Button {
            var moved = names
            moved.swapAt(index, destination)
            Task { await accounts.setOrder(tool, moved) }
        } label: {
            Image(systemName: "chevron.\(direction)").font(.system(size: 11, weight: .medium))
                .frame(width: 22, height: 20).contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .disabled(!names.indices.contains(destination))
        .help("Move \(names[index]) \(direction)")
        .accessibilityLabel("Move \(names[index]) \(direction)")
    }
}
