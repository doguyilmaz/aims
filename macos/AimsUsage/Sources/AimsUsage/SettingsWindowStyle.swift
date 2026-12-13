import SwiftUI

struct SettingsWindowStyle: NSViewRepresentable {
    @Binding var size: CGSize

    func makeNSView(context: Context) -> SettingsWindowView { SettingsWindowView() }
    func updateNSView(_ nsView: SettingsWindowView, context: Context) {
        nsView.availableSizeChanged = { desktop in
            let next = SettingsWindowMetrics.size(on: desktop)
            if size != next { size = next }
        }
    }
}
