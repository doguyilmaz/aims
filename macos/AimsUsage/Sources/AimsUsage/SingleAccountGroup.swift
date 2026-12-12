import SwiftUI
import UsageCore

struct SingleAccountGroup: View {
    let model: UsageModel
    let providers: [UsageProvider]
    let readOnly: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("CLI accounts").font(.headline).accessibilityAddTraits(.isHeader)
            VStack(spacing: 0) {
                ForEach(providers) { provider in
                    if provider.id != providers.first?.id { Divider().padding(.horizontal, 12) }
                    NativeAccountRow(
                        model: model, provider: provider, id: provider.id,
                        cli: provider.id == "kiro" ? "kiro-cli" : provider.id,
                        title: ProviderStyle.title(provider), readOnly: readOnly, showProvider: true)
                        .settingsTarget(.provider(provider.id))
                }
            }
            .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 10))
        }
    }
}
