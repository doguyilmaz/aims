import SwiftUI
import UsageCore

struct DockProviderButton<Content: View>: View {
    let model: UsageModel
    let provider: UsageProvider
    let summary: DockSummary
    let now: Date
    let hoverProvider: @MainActor (String) -> Void
    let selectProvider: @MainActor (String) -> Void
    let showOptions: @MainActor (String?, CGPoint?) -> Void
    @ViewBuilder let content: () -> Content

    var body: some View {
        let canChoose = model.dockAccount(for: provider).canChoose(in: provider)
        let reading = summary.readingLabel(dual: model.edgeDockStyle == .dual, now: now)
        let label = [ProviderStyle.title(provider), reading, summary.explanation, summary.deadlineNote]
            .compactMap { $0 }.joined(separator: " · ")
        let shortcut = canChoose ? " · option-click to switch account" : ""
        Button {
            if canChoose && NSEvent.modifierFlags.contains(.option) {
                model.cycleDockAccount(for: provider)
            } else {
                selectProvider(provider.id)
            }
        } label: {
            content()
        }
        .buttonStyle(.plain)
        .onContinuousHover { phase in
            if case .active = phase { hoverProvider(provider.id) }
        }
        .overlay { DockContextMenu { showOptions(provider.id, $0) }.accessibilityHidden(true) }
        .accessibilityLabel(label)
        .accessibilityActions {
            if canChoose {
                Button("Next account") { model.cycleDockAccount(for: provider) }
            }
            Button("Dock options") { showOptions(provider.id, nil) }
        }
        .help(label + shortcut + " · right-click to customize")
    }
}
