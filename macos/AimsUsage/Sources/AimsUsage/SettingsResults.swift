import SwiftUI

struct SettingsResults: View {
    let matches: [SettingsTopic]
    let selected: Int
    let open: (SettingsTopic) -> Void
    @State private var hovered: String?
    private enum Anchor { case start }

    private var selection: String? {
        matches.indices.contains(selected) ? matches[selected].id : nil
    }

    var body: some View {
        if matches.isEmpty {
            ContentUnavailableView("No matching settings", systemImage: "magnifyingglass",
                description: Text("Try “login”, “Dock” or “quota”."))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ScrollViewReader { scroll in
                ScrollView {
                    VStack(spacing: 3) {
                        ForEach(matches) { item in
                            result(item, selected: selection == item.id)
                        }
                    }.padding(.horizontal, 16).padding(.vertical, 10).id(Anchor.start)
                }
                .onChange(of: selection) {
                    if selected == 0 { scroll.scrollTo(Anchor.start, anchor: .top) }
                    else if let selection { scroll.scrollTo(selection) }
                }
                .onChange(of: matches) { scroll.scrollTo(Anchor.start, anchor: .top) }
            }
            .safeAreaInset(edge: .bottom) {
                HStack(spacing: 14) {
                    Text(matches.count == 1 ? "1 result" : "\(matches.count) results")
                    Spacer()
                    Text("↑ ↓  Navigate")
                    Text("↩  Open")
                    Text("esc  Clear")
                }
                .font(.caption).foregroundStyle(.secondary)
                .padding(.horizontal, 20).frame(height: 36)
                .background(.bar)
            }
        }
    }

    private func result(_ item: SettingsTopic, selected: Bool) -> some View {
        Button { open(item) } label: {
            HStack(spacing: 12) {
                SettingsGlyph(page: item.page)
                VStack(alignment: .leading, spacing: 3) {
                    Text(item.title).fontWeight(.medium)
                    Text(item.location).font(.callout).foregroundStyle(.secondary)
                }
                Spacer()
                Image(systemName: selected ? "return" : "chevron.right")
                    .foregroundStyle(selected ? Color.accentColor : .secondary)
            }
            .padding(.horizontal, 12).padding(.vertical, 9)
            .contentShape(Rectangle())
            .background {
                RoundedRectangle(cornerRadius: 9)
                    .fill(selected ? Color.accentColor.opacity(0.14) : .primary.opacity(hovered == item.id ? 0.06 : 0))
            }
        }
        .buttonStyle(.plain)
        .onHover { inside in hovered = inside ? item.id : nil }
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}
