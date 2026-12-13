import SwiftUI

struct DockAppearanceSettings: View {
    @Bindable var model: UsageModel
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency

    var body: some View {
        Form {
            Section {
                LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 8), count: 5), spacing: 8) {
                    ForEach(EdgeDockStyle.allCases) { style in
                        let selected = style == model.edgeDockStyle
                        Button {
                            if !selected { model.edgeDockStyle = style }
                        } label: {
                            VStack(spacing: 6) {
                                DockStyleSample(style: style).frame(height: 55)
                                Text(style.title).font(.callout.weight(selected ? .semibold : .regular))
                                    .lineLimit(1).minimumScaleFactor(0.8)
                            }
                            .frame(maxWidth: .infinity).padding(.vertical, 9)
                            .background(selected ? Color.accentColor.opacity(0.10) : Color.primary.opacity(0.04),
                                        in: RoundedRectangle(cornerRadius: 10))
                            .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(selected ? Color.accentColor : .clear, lineWidth: 1.5) }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(selected ? .isSelected : [])
                        .accessibilityHint(style.hint)
                        .help(style.hint)
                    }
                }.padding(.vertical, 5).settingsTarget(.dockStyle)
            } header: {
                Text("Dock layout")
            } footer: {
                Text(model.edgeDockStyle.hint).font(.callout).fixedSize(horizontal: false, vertical: true)
            }
            Section {
                Toggle(isOn: $model.edgeDockExpanded) {
                    SettingsRowLabel("Keep Adaptive expanded", "arrow.left.and.right")
                }.disabled(model.edgeDockStyle != .adaptive).settingsTarget(.expanded)
                Toggle(isOn: $model.edgeDockOpaque) {
                    SettingsRowLabel("Opaque surface", "circle.lefthalf.filled")
                }.settingsTarget(.opaque)
                Toggle(isOn: $model.edgeDockReduceMotion) {
                    SettingsRowLabel("Reduce motion", "figure.walk.motion")
                }.settingsTarget(.motion)
            } header: {
                Text("Surface and motion")
            } footer: {
                Text(reduceMotion || reduceTransparency
                     ? "macOS accessibility preferences take priority over these settings."
                     : "These options apply to the Edge Dock and its details. Size and screen position are in Placement.")
                    .font(.callout).fixedSize(horizontal: false, vertical: true)
            }.toggleStyle(.switch)
        }.formStyle(.grouped)
    }
}

private struct DockStyleSample: View {
    let style: EdgeDockStyle

    var body: some View {
        Canvas { context, size in
            let horizontal = style.horizontal
            let grid = style == .grid
            let focus = style == .focus || style == .horizontalFocus
            let columns = grid ? 2 : horizontal ? 3 : 1
            let cell: CGFloat = switch style {
            case .slim: 8
            case .rings, .grid: 13
            case .adaptive: 19
            case .dual: 32
            case .horizontal, .horizontalFocus: 14
            default: 24
            }
            let width = cell * CGFloat(columns) + 6 + (horizontal && focus ? 15 : 0)
            let height: CGFloat = horizontal ? 19 : grid ? 36 : 54
            let rect = CGRect(x: (size.width - width) / 2, y: (size.height - height) / 2, width: width, height: height)
            context.fill(Path(roundedRect: rect, cornerRadius: 6), with: .color(.primary.opacity(0.09)))
            func line(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ color: Color) {
                context.fill(Path(roundedRect: CGRect(x: x, y: y, width: w, height: 2), cornerRadius: 1), with: .color(color))
            }
            if focus {
                line(rect.minX + 5, rect.minY + 6, 10, .primary)
                line(rect.minX + 5, rect.minY + 10, 7, .secondary)
            }
            let rowHeight: CGFloat = horizontal ? 13 : focus ? 12 : grid ? 15 : 16
            for i in 0..<(grid ? 4 : 3) {
                let x = rect.minX + 3 + CGFloat(i % columns) * cell + (horizontal && focus ? 15 : 0)
                let y = rect.minY + 3 + (focus && !horizontal ? 12 : 0) + (CGFloat(i / columns) + 0.5) * rowHeight
                let color = ProviderStyle.tint(["claude", "codex", "kiro", "grok"][i])
                let radius: CGFloat = style == .slim ? 2 : 3.5
                let cx = style == .adaptive ? x + cell - 5 : x + (columns > 1 || style == .rings ? cell / 2 : 4)
                context.stroke(Path(ellipseIn: CGRect(x: cx-radius, y: y-radius, width: radius*2, height: radius*2)),
                               with: .color(color), lineWidth: 1.8)
                if style == .slim || style == .rings {
                    line(cx - 3, y + 5, 6, style == .slim ? color : .secondary)
                } else if style == .adaptive {
                    line(x, y - 1, 7, .secondary)
                } else if !grid && !horizontal {
                    line(x + 11, y - 2, 8, .primary)
                    if style == .dual { line(x + 22, y - 2, 8, .secondary) }
                    if style == .bars || style == .timed || style == .dual {
                        line(x + 11, y + 2, cell - 12, style == .timed ? .secondary : color)
                    }
                }
            }
        }.accessibilityHidden(true)
    }
}
