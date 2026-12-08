import SwiftUI

struct RemoveAccountSheet: View {
    let tool: String
    let title: String
    let name: String
    let email: String?
    let adopted: Bool
    let accounts: AccountsModel
    let didRemove: () async -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var purge = false

    private var key: String { accounts.key(tool, name) }
    private var busy: Bool { accounts.isBusy(tool, name) }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Remove “\(name)”?").font(.headline)
            Text("\(title) · \(email ?? "Email unknown")").foregroundStyle(.secondary)
            Picker("What to remove", selection: $purge) {
                option("Remove from aims only", "Keep the login and folder so you can add it again.")
                    .tag(false)
                    .help(AccountCommand.help(AccountCommand.remove(tool, name, purge: false)))
                option("Log out and delete its folder", "Delete the history and settings stored in this folder.")
                    .tag(true)
                    .disabled(adopted)
                    .help(AccountCommand.help(AccountCommand.remove(tool, name, purge: true)))
            }
            .labelsHidden().pickerStyle(.radioGroup).disabled(busy)
            if adopted {
                Text("This account uses \(title)’s own folder.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            if let error = accounts.changeErrors[key] {
                Label(error, systemImage: "exclamationmark.triangle")
                    .font(.caption).foregroundStyle(.red).textSelection(.enabled)
            }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Remove", role: .destructive) {
                    Task {
                        if await accounts.remove(tool, name, purge: purge) {
                            dismiss()
                            await didRemove()
                        }
                    }
                }
                .buttonStyle(.borderedProminent).tint(.red)
                .disabled(purge && adopted)
            }
            .disabled(busy)
        }
        .padding(20).frame(width: 450)
        .interactiveDismissDisabled(busy)
    }

    private func option(_ title: String, _ detail: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
            Text(detail).font(.caption).foregroundStyle(.secondary)
        }
    }
}
