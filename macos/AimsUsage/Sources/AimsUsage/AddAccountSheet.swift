import SwiftUI

struct AddAccountSheet: View {
    let tool: String
    let title: String
    let accounts: AccountsModel
    @Environment(\.dismiss) private var dismiss
    @FocusState private var nameFocused: Bool
    @State private var name = ""
    @State private var share = AccountShare.all
    @State private var copied = false
    @State private var error: String?

    private var nameError: String? {
        guard !name.isEmpty else { return nil }
        guard AccountProfileName.isValid(name) else {
            return "Use 1–40 letters, digits, dots, underscores or dashes. Start and end with a letter or digit."
        }
        let profiles = accounts.tools.first { $0.tool == tool }?.profiles ?? []
        if profiles.contains(where: { $0.name.lowercased() == name.lowercased() }) {
            return "An account already uses this name."
        }
        return nil
    }

    private var canContinue: Bool { !name.isEmpty && nameError == nil && !accounts.isBusy(tool, name) }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Add \(title) account").font(.headline)
            TextField("Profile name", text: $name)
                .textFieldStyle(.roundedBorder).focused($nameFocused)
                .onChange(of: name) { clearFeedback() }
            if let nameError {
                Text(nameError).font(.caption).foregroundStyle(.red)
            }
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
            Text("Continue in Terminal to log in with \(title).")
                .font(.callout).foregroundStyle(.secondary)
            if let error {
                Label(error, systemImage: "exclamationmark.triangle")
                    .font(.caption).foregroundStyle(.red).textSelection(.enabled)
            }
            HStack {
                Button(copied ? "Copied" : "Copy command") {
                    do {
                        try accounts.copyLogin(tool, name, share: share)
                        copied = true
                        error = nil
                    } catch {
                        self.error = error.localizedDescription
                    }
                }
                .disabled(!canContinue)
                .help(AccountCommand.help(AccountCommand.login(tool, name, share: share)))
                Spacer()
                Button("Cancel") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                    .disabled(accounts.isBusy(tool, name))
                Button("Continue") {
                    Task {
                        if await accounts.openLogin(tool, name, share: share) {
                            dismiss()
                        } else {
                            error = accounts.changeErrors[accounts.key(tool, name)]
                        }
                    }
                }
                .keyboardShortcut(.defaultAction).disabled(!canContinue)
            }
        }
        .padding(20).frame(width: 450)
        .onAppear { nameFocused = true }
        .interactiveDismissDisabled(accounts.isBusy(tool, name))
    }

    private func clearFeedback() {
        copied = false
        error = nil
    }
}
