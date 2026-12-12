import SwiftUI
import UsageCore

struct DockFocusPicker: View {
    @Bindable var model: UsageModel
    let provider: UsageProvider
    let title: String

    var body: some View {
        let selected = model.dockFocus(for: provider.id)
        let account = model.dockAccount(for: provider)
        let reported = DockWindowFocus.options(for: provider, account: account)
        Picker(
            selection: Binding(
                get: { model.dockFocus(for: provider.id) },
                set: { model.setDockFocus($0, for: provider.id) })
        ) {
            ForEach(DockWindowFocus.options(for: provider, account: account, including: selected)) { focus in
                let name = focus == .automatic ? "Auto limit" : focus.title
                let available = reported.contains(focus)
                Label(name, systemImage: available ? "gauge.with.dots.needle.50percent" : "exclamationmark.triangle")
                    .accessibilityLabel(available ? name : "\(name), not reported")
                    .tag(focus)
            }
        } label: {
            Text(title)
        }
        .settingsControlSizing(width: 120)
        .help(reported.contains(selected)
            ? "Auto limit shows the window closest to its limit."
            : "\(selected.title) is not reported for this selection. Choose Auto limit or another account.")
    }
}
