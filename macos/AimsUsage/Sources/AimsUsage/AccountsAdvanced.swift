import SwiftUI
import UsageCore

struct AccountsAdvanced: View {
    let accounts: AccountsModel

    private var tools: [ToolAccounts] {
        accounts.tools.filter { tool in
            let capabilities = AccountCapabilities(tool)
            return tool.profiles.count > 1
                && (capabilities.allows(.order) || (capabilities.allows(.strategy) && tool.strategy != nil))
        }
    }

    var body: some View {
        if !tools.isEmpty || accounts.globalThresholds != nil {
            DisclosureGroup("Advanced") {
                VStack(alignment: .leading, spacing: 12) {
                    ForEach(tools) { tool in
                        let capabilities = AccountCapabilities(tool)
                        VStack(alignment: .leading, spacing: 8) {
                            Text(tool.tool == "claude" ? "Claude" : tool.title).font(.headline)
                            if capabilities.allows(.strategy), let strategy = tool.strategy {
                                strategyPicker(tool.tool, strategy)
                            }
                            if capabilities.allows(.order) { orderEditor(tool) }
                        }
                        .disabled(accounts.readOnly || accounts.isBusy(tool.tool))
                    }
                    GlobalThresholdsSection(accounts: accounts)
                }
                .padding(.top, 8)
            }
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
        .controlSize(.small)
        .help("aims failover strategy \(tool) [order|reset-first]")
    }

    private func orderEditor(_ tool: ToolAccounts) -> some View {
        let names = tool.profiles.map(\.name)
        return VStack(alignment: .leading, spacing: 4) {
            Text("Account order").font(.callout).foregroundStyle(.secondary)
            ForEach(Array(names.enumerated()), id: \.element) { index, name in
                HStack {
                    Text(name)
                    Spacer()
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
            Image(systemName: "chevron.\(direction)").frame(width: 18)
        }
        .buttonStyle(.borderless)
        .disabled(!names.indices.contains(destination))
        .accessibilityLabel("Move \(names[index]) \(direction)")
    }
}
