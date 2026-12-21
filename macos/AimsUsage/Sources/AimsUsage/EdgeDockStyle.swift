import Foundation

enum EdgeDockStyle: String, CaseIterable, Identifiable {
    case rings, slim, bars, timed, adaptive, grid, focus, dual, horizontal, horizontalFocus

    var id: String { rawValue }
    var floatsByDefault: Bool { self != .rings && self != .timed && self != .dual }
    var horizontal: Bool { self == .horizontal || self == .horizontalFocus }
    var title: String {
        switch self {
        case .rings: "Orbit"
        case .slim: "Silk"
        case .bars: "Pulse"
        case .timed: "Tempo"
        case .adaptive: "Bloom"
        case .grid: "Mosaic"
        case .focus: "Spotlight"
        case .dual: "Duo"
        case .horizontal: "Ribbon"
        case .horizontalFocus: "Horizon"
        }
    }

    var hint: String {
        switch self {
        case .rings: "The original ring and percentage for each provider."
        case .slim: "A narrow strip of icons and bars. Hover for exact values."
        case .bars: "Compare percentages side by side with each provider icon."
        case .timed: "See the time to reset for the displayed limit."
        case .adaptive: "Hover a ring to reveal percentages and reset times."
        case .grid: "Two columns of rings for shorter screens."
        case .focus: "Show a larger reading for the hovered or pinned provider."
        case .dual: "Compare two limits on the same account when available."
        case .horizontal: "Show rings and percentages in a movable strip."
        case .horizontalFocus: "Show one reading alongside a row of provider rings."
        }
    }
}

enum EdgeDockSpacing: String, CaseIterable {
    case compact, balanced, spacious

    func points(for size: EdgeDockSize) -> CGFloat {
        switch self {
        case .compact: size == .mini ? 8 : 10
        case .balanced: size == .mini ? 12 : 16
        case .spacious: size == .mini ? 16 : 20
        }
    }
}

/// Content and window geometry share the same strides, including on a secondary screen.
struct DockMetrics {
    let style: EdgeDockStyle
    let size: EdgeDockSize
    let wide: Bool

    var floatingOverride: Bool?
    var lift: Double = 0
    var spacing: EdgeDockSpacing = .balanced
    var groupStarts: [Int] = []
    var groupGap: CGFloat { mini ? 5 : 7 }
    var groupSpacing: CGFloat { CGFloat(groupStarts.count) * groupGap }

    var mini: Bool { size == .mini }
    var floating: Bool { floatingOverride ?? style.floatsByDefault }
    var edgeGap: CGFloat { floating ? spacing.points(for: size) : 0 }
    var columns: Int { style == .grid ? 2 : 1 }
    var dialSlot: CGFloat { mini ? 48 : 60 }
    var markSize: CGFloat { style == .slim ? (mini ? 21 : 26) : (mini ? 18 : 22) }
    var width: CGFloat {
        switch style {
        case .rings: size.width
        case .slim: mini ? 40 : 48
        case .bars: mini ? 86 : 104
        case .timed: mini ? 116 : 142
        case .adaptive: wide ? (mini ? 120 : 146) : dialSlot
        case .grid: mini ? 108 : 136
        case .focus: mini ? 126 : 154
        case .dual: mini ? 138 : 164
        case .horizontal, .horizontalFocus: 0
        }
    }
    var stride: CGFloat {
        switch style {
        case .rings: size.rowStride
        case .slim: mini ? 46 : 56
        case .bars, .focus: mini ? 44 : 52
        case .adaptive, .dual, .timed: mini ? 48 : 60
        case .grid: mini ? 56 : 70
        case .horizontal: mini ? 88 : 108
        case .horizontalFocus: dialSlot
        }
    }
    var header: CGFloat {
        switch style {
        case .focus: mini ? 78 : 92
        case .horizontalFocus: mini ? 118 : 138
        default: 0
        }
    }
    var stackedControls: Bool { style == .slim || style == .adaptive || style.horizontal }
    var controlSize: CGFloat { mini ? 24 : 28 }
    var footer: CGFloat { stackedControls ? 2 * controlSize : controlSize + 4 }
    var inset: CGFloat { mini ? 8 : 12 }
    var grip: CGFloat { style.horizontal ? 20 : 0 }
    var stripHeight: CGFloat { mini ? 58 : 72 }

    func frame(in screen: CGRect, count: Int, side: EdgeDockSide, position: Double) -> CGRect {
        let gap = min(edgeGap, max(0, style.horizontal ? screen.height - stripHeight : screen.width - width))
        if style == .rings {
            return EdgeDockLayout.frame(in: screen, providerCount: count, side: side, size: size, position: position,
                                        groupSpacing: groupSpacing)
                .offsetBy(dx: side == .right ? -gap : gap, dy: 0)
        }
        let fraction = EdgeDockLayout.normalizedPosition(position)
        let rows = CGFloat((max(count, 1) + columns - 1) / columns)
        let extent = rows * stride + header + footer + grip + 2 * inset + groupSpacing
        if style.horizontal {
            let margin = min(gap, screen.width / 2)
            let w = min(extent, max(0, screen.width - max(16, margin * 2)))
            let h = min(screen.height, stripHeight)
            let travel = max(0, screen.height - h - 2 * gap)
            return CGRect(
                x: screen.minX + margin + (screen.width - w - 2 * margin) * fraction,
                y: screen.minY + gap + (floating ? travel * EdgeDockLayout.normalizedPosition(lift) : 0),
                width: w, height: h)
        }
        let w = min(width, screen.width)
        let h = min(extent, max(0, screen.height - 16))
        return CGRect(x: side == .right ? screen.maxX - w - gap : screen.minX + gap,
                      y: screen.maxY - h - min(8, screen.height / 2) - max(0, screen.height - h - 16) * fraction,
                      width: w, height: h)
    }

    func stripPosition(origin: CGPoint, size: CGSize, in screen: CGRect) -> CGPoint {
        func fraction(_ offset: CGFloat, _ span: CGFloat, fallback: CGFloat) -> CGFloat {
            let travel = span - 2 * edgeGap
            return travel > 0 ? min(1, max(0, (offset - edgeGap) / travel)) : fallback
        }
        return CGPoint(
            x: fraction(origin.x - screen.minX, screen.width - size.width, fallback: 0.5),
            y: floating ? fraction(origin.y - screen.minY, screen.height - size.height, fallback: lift) : lift)
    }

    func anchor(in dock: CGRect, index: Int, scrollOffset: CGFloat = 0) -> CGPoint {
        let offset = CGFloat(groupStarts.prefix { $0 <= index }.count) * groupGap - scrollOffset
        if style == .rings {
            return CGPoint(x: dock.midX, y: dock.maxY - size.contentInset - (size.rowStride - 4) / 2 - CGFloat(index) * size.rowStride - offset)
        }
        let mid = grip + header + inset + (CGFloat(index / columns) + 0.5) * stride + offset
        return style.horizontal
            ? CGPoint(x: dock.minX + min(dock.width, mid), y: dock.midY)
            : CGPoint(x: columns == 2 ? dock.minX + (CGFloat(index % 2) + 0.5) * dock.width / 2 : dock.midX,
                      y: max(dock.minY, dock.maxY - mid))
    }

    func overview(in bounds: CGRect, flipped: Bool, side: EdgeDockSide = .right) -> CGRect {
        if style == .rings {
            return EdgeDockLayout.overviewAnchor(in: bounds, flipped: flipped, size: size)
        }
        let x: CGFloat
        let y: CGFloat
        if style.horizontal {
            x = bounds.maxX - inset - footer / 2
            y = bounds.midY + (flipped ? -controlSize : controlSize) / 2
        } else {
            if style == .adaptive {
                x = side == .right ? bounds.maxX - dialSlot / 2 : bounds.minX + dialSlot / 2
            } else {
                x = stackedControls ? bounds.midX : bounds.midX - controlSize / 2
            }
            let offset = inset + (stackedControls ? 1.5 * controlSize : footer / 2)
            y = flipped ? bounds.maxY - offset : bounds.minY + offset
        }
        return CGRect(x: x - 10, y: y - 10, width: 20, height: 20)
    }
}
