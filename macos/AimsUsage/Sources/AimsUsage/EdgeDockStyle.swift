import Foundation

enum EdgeDockStyle: String, CaseIterable, Identifiable {
    case rings, slim, bars, timed, adaptive, grid, focus, dual, horizontal, horizontalFocus

    var id: String { rawValue }
    var horizontal: Bool { self == .horizontal || self == .horizontalFocus }
    var title: String {
        switch self {
        case .rings: "Rings"
        case .slim: "Slim"
        case .bars: "Bars"
        case .timed: "Countdown"
        case .adaptive: "Adaptive"
        case .grid: "Grid"
        case .focus: "Focus"
        case .dual: "Dual"
        case .horizontal: "Horizontal"
        case .horizontalFocus: "Focus strip"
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
        case .horizontal: "Show rings and percentages along the bottom edge."
        case .horizontalFocus: "Show one reading alongside a row of provider rings."
        }
    }
}

/// Content and window geometry share the same strides, including on a secondary screen.
struct DockMetrics {
    let style: EdgeDockStyle
    let size: EdgeDockSize
    let wide: Bool

    var mini: Bool { size == .mini }
    var columns: Int { style == .grid ? 2 : 1 }
    var width: CGFloat {
        switch style {
        case .rings: size.width
        case .slim: mini ? 32 : 36
        case .bars: mini ? 76 : 84
        case .timed: mini ? 103 : 115
        case .adaptive: wide ? (mini ? 110 : 125) : 44
        case .grid: mini ? 100 : 122
        case .focus: mini ? 118 : 132
        case .dual: mini ? 126 : 140
        case .horizontal, .horizontalFocus: 0
        }
    }
    var stride: CGFloat {
        switch style {
        case .rings: size.rowStride
        case .slim: mini ? 36 : 42
        case .bars, .focus: mini ? 36 : 42
        case .adaptive, .dual, .timed: mini ? 42 : 48
        case .grid: mini ? 52 : 60
        case .horizontal: mini ? 78 : 86
        case .horizontalFocus: mini ? 42 : 48
        }
    }
    var header: CGFloat {
        switch style {
        case .focus: mini ? 74 : 82
        case .horizontalFocus: mini ? 105 : 120
        default: 0
        }
    }
    var footer: CGFloat { style == .slim || style == .adaptive || style.horizontal ? 48 : 28 }
    var inset: CGFloat { mini ? 6 : 9 }
    var stripHeight: CGFloat { mini ? 52 : 60 }

    func frame(in screen: CGRect, count: Int, side: EdgeDockSide, position: Double) -> CGRect {
        if style == .rings {
            return EdgeDockLayout.frame(in: screen, providerCount: count, side: side, size: size, position: position)
        }
        let fraction = EdgeDockLayout.normalizedPosition(position)
        let rows = CGFloat((max(count, 1) + columns - 1) / columns)
        let extent = rows * stride + header + footer + 2 * inset
        if style.horizontal {
            let w = min(extent, max(0, screen.width - 16))
            return CGRect(x: screen.minX + (screen.width - w) * fraction, y: screen.minY,
                          width: w, height: min(screen.height, stripHeight))
        }
        let w = min(width, screen.width)
        let h = min(extent, max(0, screen.height - 16))
        return CGRect(x: side == .right ? screen.maxX - w : screen.minX,
                      y: screen.maxY - h - min(8, screen.height / 2) - max(0, screen.height - h - 16) * fraction,
                      width: w, height: h)
    }

    func anchor(in dock: CGRect, index: Int) -> CGPoint {
        if style == .rings {
            return CGPoint(x: dock.midX, y: dock.maxY - size.contentInset - (size.rowStride - 4) / 2 - CGFloat(index) * size.rowStride)
        }
        let mid = header + inset + (CGFloat(index / columns) + 0.5) * stride
        return style.horizontal
            ? CGPoint(x: dock.minX + min(dock.width, mid), y: dock.midY)
            : CGPoint(x: dock.midX, y: max(dock.minY, dock.maxY - mid))
    }

    func overview(in bounds: CGRect, flipped: Bool, side: EdgeDockSide = .right) -> CGRect {
        if style == .rings {
            return EdgeDockLayout.overviewAnchor(in: bounds, flipped: flipped, size: size)
        }
        let x: CGFloat
        let y: CGFloat
        if style.horizontal {
            x = bounds.maxX - inset - footer / 2
            y = bounds.midY + (flipped ? -12 : 12)
        } else {
            if style == .adaptive {
                x = side == .right ? bounds.maxX - 22 : bounds.minX + 22
            } else {
                x = footer == 48 ? bounds.midX : bounds.midX - 12
            }
            let offset = inset + (footer == 48 ? 36 : 14)
            y = flipped ? bounds.maxY - offset : bounds.minY + offset
        }
        return CGRect(x: x - 10, y: y - 10, width: 20, height: 20)
    }
}
