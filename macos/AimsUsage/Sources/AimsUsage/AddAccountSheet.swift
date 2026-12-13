import SwiftUI
import UsageCore

struct AddAccountSheet: View {
    let tool: ToolAccounts
    let title: String
    let accounts: AccountsModel
    let adopt: Bool
    var knownAccountNames: [String]? = nil
    let didAdopt: () async -> Void
    @Environment(\.dismiss) private var dismiss
    @FocusState private var nameFocused: Bool
    @State private var name = ""
    @State private var share = AccountShare.all
    @State private var copied = false
    @State private var error: String?

    private var accountNames: [String] {
        knownAccountNames ?? accounts.tools.first { $0.id == tool.id }?.profiles.map(\.name) ?? []
    }

    private var nameError: String? {
        guard !name.isEmpty else { return nil }
        guard AccountProfileName.isValid(name) else {
            return "Use 1–40 letters, digits, dots, underscores or dashes. Start and end with a letter or digit."
        }
        if accountNames.contains(where: { $0.lowercased() == name.lowercased() }) {
            return "An account already uses this name."
        }
        return nil
    }

    private var busy: Bool { adopt ? accounts.isBusy(tool.id) : accounts.isBusy(tool.id, name) }
    private var canContinue: Bool { !name.isEmpty && nameError == nil && !busy }
    private var sharing: AccountShare? { AccountCapabilities(tool).allows(.share) ? share : nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 9) {
                ProviderMark(id: tool.id, size: 22)
                Text(adopt ? "Keep this \(title) login" : "Add \(title) account").font(.title3.weight(.semibold))
            }
            VStack(alignment: .leading, spacing: 6) {
                Text("Profile name").fontWeight(.medium)
                TextField("Account name", text: $name)
                    .textFieldStyle(.roundedBorder).focused($nameFocused)
                    .onChange(of: name) { clearFeedback() }
                if let nameError {
                    Text(nameError).font(.caption).foregroundStyle(.red)
                }
            }
            if !adopt, sharing != nil {
                Divider()
                Text("Sharing between profiles").fontWeight(.medium)
                Picker("Share with other accounts", selection: $share) {
                    ForEach(AccountShare.allCases) { option in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(option.title)
                            Text(option.detail).font(.caption).foregroundStyle(.secondary)
                        }
                        .tag(option)
                    }
                }
                .labelsHidden().pickerStyle(.radioGroup)
                .onChange(of: share) { clearFeedback() }
                Label("Provider logins stay separate in every mode.", systemImage: "lock")
                    .font(.callout).foregroundStyle(.secondary)
            }
            if !adopt {
                Divider()
            }
            if !adopt, AccountCapabilities(tool).allows(.order), !accountNames.isEmpty {
                let first = name.isEmpty || nameError != nil ? "<name>" : name
                let command = AccountCommand.help(["order", tool.id, first] + accountNames)
                Text("You can choose which account a project starts with.")
                    .font(.caption).foregroundStyle(.secondary).help(command)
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
                Button(adopt ? "Keep login" : "Continue in Terminal") {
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
            if name.isEmpty { name = AccountProfileName.suggestion(avoiding: accountNames) }
            nameFocused = true
        }
        .interactiveDismissDisabled(busy)
    }

    private func clearFeedback() {
        copied = false
        error = nil
    }
}
