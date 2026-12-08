import SwiftUI
import UsageCore

struct SingleAccountGroup: View {
    let model: UsageModel
    let provider: UsageProvider
    let readOnly: Bool
    private var cli: String { provider.id == "kiro" ? "kiro-cli" : provider.id }

    var body: some View {
        let title = ProviderStyle.title(provider)
        AccountProviderGroup(id: provider.id, title: title) {
            NativeAccountRow(
                model: model, provider: provider, id: provider.id, cli: cli, title: title, readOnly: readOnly)
        } headerAction: {
            Text("Single account · \(cli)").font(.callout).foregroundStyle(.secondary)
        }
    }
}
