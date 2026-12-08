import SwiftUI

struct AccountProviderGroup<Content: View, HeaderAction: View>: View {
    let id: String
    let title: String
    @ViewBuilder let content: Content
    @ViewBuilder let headerAction: HeaderAction

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 7) {
                ProviderMark(id: id, size: 18)
                Text(title).font(.headline).accessibilityAddTraits(.isHeader)
                Spacer()
                headerAction
            }
            VStack(spacing: 0) { content }
                .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 10))
        }
    }
}
