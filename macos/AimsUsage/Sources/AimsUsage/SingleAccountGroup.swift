import SwiftUI
import UsageCore

struct SingleAccountGroup: View {
    let model: UsageModel
    let provider: UsageProvider
    @State private var showsReading = false

    private var cli: String { provider.id == "kiro" ? "kiro-cli" : provider.id }
    private var title: String { ProviderStyle.title(provider) }
    private var plan: String? { provider.rows.lazy.compactMap { ProviderStyle.planLabel($0.plan) }.first }

    var body: some View {
        AccountProviderGroup(id: provider.id, title: title) {
            HStack(spacing: 10) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(plan ?? "CLI account").fontWeight(.semibold)
                    Text("the account signed in to \(cli)").font(.callout).foregroundStyle(.secondary)
                }
                Spacer(minLength: 4)
                AccountStatusLabel(status: AccountAvailability(provider))
                Menu {
                    Button("Show reading") { showsReading = true }
                    Button("Refresh") { Task { await model.refresh(provider: provider.id) } }
                        .disabled(model.isRefreshing || model.fixtureURL != nil)
                        .help("aims usage \(provider.id) --refresh --json")
                } label: {
                    Image(systemName: "ellipsis")
                }
                .menuStyle(.borderlessButton).menuIndicator(.hidden).frame(width: 24)
                .accessibilityLabel("\(title) account actions")
            }
            .padding(.horizontal, 12).padding(.vertical, 8)
            .id(provider.id)
        } headerAction: {
            Text("Single account · \(cli)").font(.callout).foregroundStyle(.secondary)
        }
        .sheet(isPresented: $showsReading) {
            VStack(alignment: .leading, spacing: 12) {
                ScrollView {
                    CompactProviderCard(provider: provider, refreshFailed: model.error != nil)
                }
                .frame(maxHeight: 380)
                .fixedSize(horizontal: false, vertical: true)
                HStack {
                    Spacer()
                    Button("Done") { showsReading = false }.keyboardShortcut(.defaultAction)
                }
            }
            .padding(20).frame(width: 440)
        }
    }
}
