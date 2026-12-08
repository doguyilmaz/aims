import SwiftUI
import UsageCore

struct AccountsAdvanced: View {
    let accounts: AccountsModel

    var body: some View {
        DisclosureGroup("Advanced") {
            VStack(alignment: .leading, spacing: 12) {
                ForEach(accounts.tools) { tool in
                    if let strategy = tool.strategy, tool.profiles.count > 1 {
                        VStack(alignment: .leading, spacing: 6) {
                            Text(tool.title).font(.headline)
                            Picker(
                                "Account choice",
                                selection: Binding(
                                    get: { strategy },
                                    set: { value in Task { await accounts.setStrategy(tool.tool, value) } })
                            ) {
                                Text("In order").tag("order")
                                Text("Soonest reset first").tag("reset-first")
                            }
                            .controlSize(.small)
                            .disabled(accounts.readOnly || accounts.changing.contains(tool.tool))
                            .help("aims failover strategy \(tool.tool) [order|reset-first]")
                            if let error = accounts.changeErrors[tool.tool] {
                                Label(error, systemImage: "exclamationmark.triangle").font(.caption)
                                    .foregroundStyle(.orange)
                            }
                        }
                    }
                }
                GlobalThresholdsSection(accounts: accounts)
            }
            .padding(.top, 8)
        }
    }
}
