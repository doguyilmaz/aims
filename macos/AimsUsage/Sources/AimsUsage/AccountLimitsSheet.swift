import SwiftUI

struct AccountLimitsSheet: View {
    let tool: String
    let name: String
    let accounts: AccountsModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Limits for “\(name)”").font(.headline)
            if let account = accounts.tools.first(where: { $0.tool == tool })?.profiles.first(where: { $0.name == name }) {
                AccountRotationControls(tool: tool, account: account, accounts: accounts)
            }
            HStack {
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(20).frame(width: 400)
    }
}
