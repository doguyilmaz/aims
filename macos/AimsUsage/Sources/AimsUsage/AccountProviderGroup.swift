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
            }.frame(minHeight: 22)
            VStack(spacing: 0) { content }
                .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 10))
        }
    }
}

struct DefaultProfileBadge: View {
    var body: some View {
        Text("Default").font(.caption.weight(.medium)).fixedSize()
            .padding(.horizontal, 6).padding(.vertical, 1)
            .background(.tint.opacity(0.12), in: Capsule()).foregroundStyle(.tint)
    }
}
