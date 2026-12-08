import SwiftUI
import UsageCore

struct AddAccountSheet: View {
    let tool: ToolAccounts
    let title: String
    let accounts: AccountsModel
    let adopt: Bool
    let didAdopt: () async -> Void
    @Environment(\.dismiss) private var dismiss
    @FocusState private var nameFocused: Bool
    @State private var name = ""
    @State private var share = AccountShare.all
    @State private var copied = false
    @State private var error: String?

    private var profiles: [AccountStatus] { accounts.tools.first { $0.id == tool.id }?.profiles ?? [] }

    private var nameError: String? {
        guard !name.isEmpty else { return nil }
        guard AccountProfileName.isValid(name) else {
            return "Use 1–40 letters, digits, dots, underscores or dashes. Start and end with a letter or digit."
        }
        if profiles.contains(where: { $0.name.lowercased() == name.lowercased() }) {
            return "An account already uses this name."
        }
        return nil
    }

    private var busy: Bool { adopt ? accounts.isBusy(tool.id) : accounts.isBusy(tool.id, name) }
    private var canContinue: Bool { !name.isEmpty && nameError == nil && !busy }
    private var sharing: AccountShare? { AccountCapabilities(tool).allows(.share) ? share : nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(adopt ? "Keep this \(title) login" : "Add \(title) account").font(.headline)
            TextField("Profile name", text: $name)
                .textFieldStyle(.roundedBorder).focused($nameFocused)
                .onChange(of: name) { clearFeedback() }
            if let nameError {
                Text(nameError).font(.caption).foregroundStyle(.red)
            }
            if !adopt, sharing != nil {
                Picker("Share with other accounts", selection: $share) {
                    ForEach(AccountShare.allCases) { option in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(option.title)
                            Text(option.detail).font(.caption).foregroundStyle(.secondary)
                        }
                        .tag(option)
                    }
                }
                .pickerStyle(.radioGroup)
                .onChange(of: share) { clearFeedback() }
            }
            if !adopt {
                Text("Continue in Terminal to log in with \(title).")
                    .font(.callout).foregroundStyle(.secondary)
            }
            if !adopt, AccountCapabilities(tool).allows(.order), !profiles.isEmpty {
                let first = name.isEmpty || nameError != nil ? "<name>" : name
                let order = ([first] + profiles.map(\.name)).joined(separator: " ")
                Text("Want a project to always start on this account? Set its order in that folder: aims order \(tool.tool) \(order)")
                    .font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
            }
            if let error {
                Label(error, systemImage: "exclamationmark.triangle")
                    .font(.caption).foregroundStyle(.red).textSelection(.enabled)
            }
            HStack {
                if !adopt {
                    Button(copied ? "Copied" : "Copy command") {
                        do {
                            try accounts.copyLogin(tool.id, name, share: sharing)
                            copied = true
                            error = nil
                        } catch {
                            self.error = error.localizedDescription
                        }
                    }
                    .disabled(!canContinue)
                    .help(AccountCommand.help(AccountCommand.login(tool.id, name, share: sharing)))
                }
                Spacer()
                Button("Cancel") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                    .disabled(busy)
                Button(adopt ? "Keep login" : "Continue") {
                    Task {
                        if adopt {
                            if await accounts.adopt(tool.id, name) {
                                dismiss()
                                await didAdopt()
                            } else {
                                error = accounts.changeErrors[tool.id]
                            }
                        } else if await accounts.openLogin(tool.id, name, share: sharing) {
                            dismiss()
                        } else {
                            error = accounts.changeErrors[accounts.key(tool.id, name)]
                        }
                    }
                }
                .keyboardShortcut(.defaultAction).disabled(!canContinue)
                .help(adopt ? AccountCommand.help(AccountCommand.adopt(tool.id, name)) : "Continue in Terminal")
            }
        }
        .padding(20).frame(width: 450)
        .onAppear {
            if name.isEmpty { name = AccountProfileName.suggestion(avoiding: profiles.map(\.name)) }
            nameFocused = true
        }
        .interactiveDismissDisabled(busy)
    }

    private func clearFeedback() {
        copied = false
        error = nil
    }
}
