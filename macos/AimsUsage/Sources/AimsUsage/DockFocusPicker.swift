import SwiftUI
import UsageCore

struct DockFocusPicker: View {
    @Bindable var model: UsageModel
    let provider: UsageProvider
    var title = "Usage window"
    var showsProviderMark = false

    var body: some View {
        let selected = model.dockFocus(for: provider.id)
        let reported = DockWindowFocus.options(for: provider)
        Picker(
            selection: Binding(
                get: { model.dockFocus(for: provider.id) },
                set: { model.setDockFocus($0, for: provider.id) })
        ) {
            ForEach(DockWindowFocus.options(for: provider, including: selected)) { focus in
                let name = focus == .automatic ? "Auto limit" : focus.title
                Label(name + (reported.contains(focus) ? "" : " · Not reported"), systemImage: "gauge.with.dots.needle.50percent")
                    .tag(focus)
            }
        } label: {
            if showsProviderMark {
                HStack(spacing: 10) {
                    ProviderMark(id: provider.id, size: 20)
                    Text(title)
                }
            } else {
                Text(title)
            }
        }
        .frame(maxWidth: 142, alignment: .trailing)
        .help("Auto limit shows the window closest to its limit.")
    }
}
