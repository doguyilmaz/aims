import SwiftUI

struct DockDisplayPicker: View {
    @Bindable var model: UsageModel

    private var displayMode: String {
        if model.edgeDockDisplay == .primary { return "Primary display" }
        return model.edgeDockDisplay.isConnected(in: model.dockDisplays) ? "Fixed display" : "Temporary display"
    }

    var body: some View {
        if let display = model.edgeDockDisplay.resolve(in: model.dockDisplays) {
            let layout = model.dockTiles
            HStack(spacing: 12) {
                DockDisplayPreview(
                    display: display, selected: true, side: model.edgeDockSide, size: model.edgeDockSize,
                    position: model.edgeDockPosition, providerCount: layout.slotCount, metrics: layout.metrics
                ).frame(width: 82, height: 52)
                VStack(alignment: .leading, spacing: 3) {
                    Text(display.name).fontWeight(.medium).lineLimit(1).help(display.name)
                    Text(displayMode)
                        .font(.callout).foregroundStyle(.secondary)
                }
                Spacer(minLength: 4)
                Picker("Display", selection: $model.edgeDockDisplay) {
                    Text("Follow primary").tag(DockDisplaySelection.primary)
                    Divider()
                    ForEach(Array(model.dockDisplays.enumerated()), id: \.element.id) { index, monitor in
                        Text("\(index + 1) · \(monitor.name)").tag(DockDisplaySelection.display(monitor.id))
                    }
                    if !model.edgeDockDisplay.isConnected(in: model.dockDisplays) {
                        Text("Disconnected").tag(model.edgeDockDisplay)
                    }
                }
                .labelsHidden().settingsControlSizing(width: 190)
            }
        }
    }
}
