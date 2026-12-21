import SwiftUI
import UsageCore

struct DockProviderButton<Content: View>: View {
    let model: UsageModel
    let tile: DockTile
    private var provider: UsageProvider { tile.provider }
    let summary: DockSummary
    let now: Date
    let hoverProvider: @MainActor (DockTile.ID) -> Void
    let selectProvider: @MainActor (DockTile.ID) -> Void
    let showOptions: @MainActor (DockTile.ID?, CGPoint?) -> Void
    @ViewBuilder let content: () -> Content

    var body: some View {
        let canChoose = model.dockAccount(for: provider).canChoose(in: provider)
        let reading = summary.readingLabel(dual: model.edgeDockStyle == .dual, now: now)
        let label = [ProviderStyle.title(provider), reading, summary.explanation, summary.deadlineNote]
            .compactMap { $0 }.joined(separator: " · ")
        let action = tile.id.account == nil ? "switch account" : "focus this account"
        let shortcut = canChoose ? " · option-click to " + action : ""
        Button {
            if canChoose && NSEvent.modifierFlags.contains(.option) {
                model.switchDockAccount(on: tile)
            } else {
                selectProvider(tile.id)
            }
        } label: {
            content()
        }
        .buttonStyle(.plain)
        .onContinuousHover { phase in
            if case .active = phase { hoverProvider(tile.id) }
        }
        .overlay { DockContextMenu { showOptions(tile.id, $0) }.accessibilityHidden(true) }
        .accessibilityLabel(label)
        .accessibilityActions {
            if canChoose {
                Button(tile.id.account == nil ? "Next account" : "Focus account") { model.switchDockAccount(on: tile) }
            }
            Button("Dock options") { showOptions(tile.id, nil) }
        }
        .help(label + shortcut + " · right-click to customize")
    }
}
