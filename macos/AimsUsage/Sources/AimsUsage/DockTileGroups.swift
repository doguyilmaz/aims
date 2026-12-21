import SwiftUI

struct DockTileGroups<Content: View>: View {
    let model: UsageModel
    let layout: DockTiles
    @ViewBuilder let content: (DockTile) -> Content

    var body: some View {
        let metrics = layout.metrics
        let horizontal = metrics.style.horizontal
        let gap: CGFloat = metrics.style == .rings ? 4 : 0
        let stack = horizontal ? AnyLayout(HStackLayout(spacing: 0)) : AnyLayout(VStackLayout(spacing: gap))
        stack {
            ForEach(layout.groups) { group in
                let tiles = ForEach(group.tiles, content: content)
                Group {
                    if metrics.style == .grid {
                        LazyVGrid(columns: [GridItem(.flexible(), spacing: 0), GridItem(.flexible())], spacing: 0) {
                            tiles
                        }
                    } else {
                        stack { tiles }
                    }
                }
                .background {
                    if group.split {
                        let tint = ProviderStyle.tint(group.id.providerID)
                        let shape = RoundedRectangle(cornerRadius: metrics.mini ? 14 : 18, style: .continuous)
                        shape.fill(tint.opacity(0.08))
                            .overlay { shape.strokeBorder(tint.opacity(0.22), lineWidth: 0.5) }
                            .padding(horizontal ? .vertical : .horizontal, metrics.style == .rings ? -3 : 2)
                    }
                }
                .padding(horizontal ? .leading : .top, group.start == 0 ? 0 : metrics.groupGap)
            }
        }
        .onGeometryChange(for: CGFloat.self) { proxy in
            let frame = proxy.frame(in: .scrollView)
            return horizontal ? -frame.minX : -frame.minY
        } action: { offset in
            model.dockScrollOffset = offset
            model.dockDidScroll?()
        }
    }
}
