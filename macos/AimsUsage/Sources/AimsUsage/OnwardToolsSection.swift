import SwiftUI
import UsageCore

/// The tools a conversation goes on in once every account of its own is limited.
struct OnwardToolsSection: View {
    let accounts: AccountsModel

    var body: some View {
        if let onward = accounts.onward, onward.chosen.count + onward.others.count > 1 {
            let chosen = onward.chosen
            let ids = chosen.map(\.id)
            VStack(alignment: .leading, spacing: 6) {
                Text("When every account is limited").font(.headline).accessibilityAddTraits(.isHeader)
                VStack(alignment: .leading, spacing: 6) {
                    Text(chosen.isEmpty
                        ? "Claude Code and Codex conversations wait for the first reset, or go on in the tools you choose."
                        : "Claude Code and Codex conversations go on in the first of these that can take them.")
                        .font(.callout).foregroundStyle(.secondary)
                    ForEach(Array(chosen.enumerated()), id: \.element.id) { index, tool in
                        row(tool, in: ids, at: index)
                    }
                    ForEach(onward.others) { row($0, in: ids, at: nil) }
                    Text("The tool reads what was asked, done and said, and so does its provider.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(12)
                .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 10))
                .settingsTarget(.onwardTools)
                .disabled(accounts.changing.contains(AccountsModel.onwardTools) || accounts.readOnly)
                if let error = accounts.changeErrors[AccountsModel.onwardTools] {
                    Label(error, systemImage: "exclamationmark.triangle").font(.caption).foregroundStyle(.orange)
                        .textSelection(.enabled)
                }
            }
        }
    }

    private func row(_ tool: OnwardTools.State, in tools: [String], at index: Int?) -> some View {
        HStack(spacing: 8) {
            Toggle(
                isOn: Binding(
                    get: { index != nil },
                    set: { on in
                        let left = tools.filter { $0 != tool.id }
                        Task { await accounts.setOnwardTools(on ? left + [tool.id] : left) }
                    })
            ) {
                HStack(spacing: 7) {
                    ProviderMark(id: tool.id, size: 16)
                    Text(tool.title)
                }
            }
            .toggleStyle(.checkbox)
            Spacer(minLength: 4)
            Text(tool.usable ? tool.account ?? "" : "Not now").font(.callout).foregroundStyle(.secondary)
                .lineLimit(1).truncationMode(.middle)
                .help(tool.usable ? "The account it would go on with" : tool.why ?? "")
            if let index, tools.count > 1 {
                ForEach([(-1, "up"), (1, "down")], id: \.0) { step, direction in
                    ReorderButton(name: tool.title, direction: direction, enabled: tools.indices.contains(index + step)) {
                        var moved = tools
                        moved.swapAt(index, index + step)
                        Task { await accounts.setOnwardTools(moved) }
                    }
                }
            }
        }
        .frame(minHeight: 22)
    }
}

/// Moves a row of an ordered list one place up or down.
struct ReorderButton: View {
    let name: String
    let direction: String
    let enabled: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: "chevron.\(direction)").font(.system(size: 11, weight: .medium))
                .frame(width: 22, height: 20).contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .disabled(!enabled)
        .help("Move \(name) \(direction)")
        .accessibilityLabel("Move \(name) \(direction)")
    }
}
