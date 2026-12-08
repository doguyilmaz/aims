import SwiftUI
import UsageCore

struct NativeAccountRow: View {
    let model: UsageModel
    let provider: UsageProvider?
    let id: String
    let cli: String
    let title: String
    let readOnly: Bool
    var keepLogin: (() -> Void)?
    @State private var showsReading = false

    private var plan: String? { provider?.rows.lazy.compactMap { ProviderStyle.planLabel($0.plan) }.first }

    var body: some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(plan ?? "CLI account").fontWeight(.semibold)
                Text("the account signed in to \(cli)").font(.callout).foregroundStyle(.secondary)
            }
            Spacer(minLength: 4)
            AccountStatusLabel(status: provider.map { AccountAvailability($0) } ?? .readingUnavailable(nil))
            Menu {
                if let keepLogin {
                    Button("Keep this login as a profile…", action: keepLogin).disabled(readOnly)
                    Divider()
                }
                Button("Show reading") { showsReading = true }.disabled(provider == nil)
                Button("Refresh") { Task { await model.refresh(provider: id) } }
                    .disabled(readOnly || model.fixtureURL != nil || model.isRefreshing)
                    .help("aims usage \(id) --refresh --json")
            } label: {
                Image(systemName: "ellipsis")
            }
            .menuStyle(.borderlessButton).menuIndicator(.hidden).frame(width: 24)
            .accessibilityLabel("\(title) account actions")
            .disabled(model.isRefreshing && keepLogin == nil)
        }
        .padding(.horizontal, 12).padding(.vertical, 8)
        .id(id)
        .sheet(isPresented: $showsReading) {
            if let provider {
                VStack(alignment: .leading, spacing: 12) {
                    ScrollView {
                        CompactProviderCard(provider: provider, refreshFailed: model.error != nil)
                    }
                    .frame(height: 320)
                    HStack {
                        Spacer()
                        Button("Done") { showsReading = false }.keyboardShortcut(.defaultAction)
                    }
                }
                .padding(20).frame(width: 440)
            }
        }
    }
}
