import SwiftUI
import UsageCore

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
                            VStack(spacing: 4) {
                                DockStyleSample(
                                    metrics: DockMetrics(
                                        style: style, size: model.edgeDockSize, wide: model.edgeDockExpanded,
                                        floatingOverride: model.floats(style), spacing: model.edgeDockSpacing),
                                    side: model.edgeDockSide, mode: model.edgeDockValueMode, opaque: model.edgeDockOpaque,
                                    secondLimit: model.edgeDockSecondLimit)
                                    .frame(height: 76)
                                    .background(
                                        LinearGradient(colors: [.indigo.opacity(0.22), .teal.opacity(0.17)],
                                                       startPoint: .topLeading, endPoint: .bottomTrailing))
                                    .clipShape(RoundedRectangle(cornerRadius: 7))
                                    .padding([.top, .horizontal], 5)
                                Text(style.title).font(.callout.weight(selected ? .semibold : .regular))
                                    .lineLimit(1).minimumScaleFactor(0.8)
                            }
                            .frame(maxWidth: .infinity).padding(.bottom, 7)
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
                Text("Dock layout · Sample readings")
            } footer: {
                Text(model.edgeDockStyle.hint).font(.callout).fixedSize(horizontal: false, vertical: true)
            }
            Section {
                LabeledContent("Second limit") {
                    Picker("Second limit", selection: $model.edgeDockSecondLimit) {
                        ForEach(DockSecondLimit.allCases, id: \.self) { limit in
                            Text(limit.title).tag(limit)
                        }
                    }.pickerStyle(.segmented).labelsHidden().settingsControlSizing(width: 250)
                }
                .settingsTarget(.secondLimit)
                .help("With Automatic, the main ring shows the short limit (5h or daily) and the second gauge shows the long limit (weekly or monthly). An account without a short limit shows only the second gauge. Bar layouts stack both bars. Duo stays the same.")
                LabeledContent("Placement for this layout") {
                    Picker("Placement for this layout", selection: $model.edgeDockFloating) {
                        Text("Attached").tag(false)
                        Text("Floating").tag(true)
                    }.pickerStyle(.segmented).labelsHidden().settingsControlSizing(width: 220)
                }
                .help("Remember this placement separately for each layout.")
                .settingsTarget(.floating)
                if model.edgeDockFloating {
                    LabeledContent {
                        Picker("Edge spacing", selection: $model.edgeDockSpacing) {
                            ForEach(EdgeDockSpacing.allCases, id: \.self) { spacing in
                                Text(spacing.rawValue.capitalized).tag(spacing)
                            }
                        }.pickerStyle(.segmented).labelsHidden().settingsControlSizing(width: 290)
                    } label: {
                        HStack(spacing: 8) {
                            Text("Edge spacing").help("Applies to all floating layouts.")
                            Text("\(Int(model.dockMetrics.edgeGap)) pt")
                                .monospacedDigit().foregroundStyle(.secondary)
                        }
                    }
                    .help("Sets the distance from the screen edge for all floating layouts.")
                }
                Toggle(isOn: $model.edgeDockExpanded) {
                    SettingsRowLabel("Keep Bloom expanded", "arrow.left.and.right")
                }.disabled(model.edgeDockStyle != .adaptive).settingsTarget(.expanded)
                Toggle(isOn: $model.edgeDockOpaque) {
                    SettingsRowLabel("Opaque surface", "circle.lefthalf.filled")
                }.settingsTarget(.opaque)
                Toggle(isOn: $model.edgeDockReduceMotion) {
                    SettingsRowLabel("Reduce motion", "figure.walk.motion")
                }.settingsTarget(.motion)
            } footer: {
                if reduceMotion || reduceTransparency {
                    Text("macOS accessibility preferences take priority over these settings.").font(.callout)
                }
            }.toggleStyle(.switch)
        }.formStyle(.grouped)
    }
}


/// Scaled native indicators with fixed demo readings, independent of sign-ins and live quotas.
private struct DockStyleSample: View {
    let metrics: DockMetrics
    let side: EdgeDockSide
    let mode: DockValueMode
    let opaque: Bool
    let secondLimit: DockSecondLimit
    private var style: EdgeDockStyle { metrics.style }

    private static let sample = try? UsageSnapshot.decode(Data(#"""
        {"schemaVersion":1,"generatedAt":"2026-01-01T00:00:00Z","providers":[
          {"id":"claude","name":"Claude","installed":true,"rows":[{"id":"sample","name":"Sample","observedAt":"2026-01-01T00:00:00Z","windows":[{"label":"5h","pct":72,"resetsAt":"2026-01-01T02:40:00Z"},{"label":"7d","pct":39}]}]},
          {"id":"codex","name":"Codex","installed":true,"rows":[{"id":"sample","name":"Sample","observedAt":"2026-01-01T00:00:00Z","windows":[{"label":"5h","pct":54,"resetsAt":"2026-01-01T01:15:00Z"},{"label":"7d","pct":28}]}]},
          {"id":"kiro","name":"Kiro","installed":true,"rows":[{"id":"sample","name":"Sample","observedAt":"2026-01-01T00:00:00Z","windows":[{"label":"month","pct":43,"resetsAt":"2026-01-10T00:00:00Z"}]}]}
        ]}
        """#.utf8))

    var body: some View {
        GeometryReader { proxy in
            if let sample = Self.sample {
                let count = style == .dual || style == .horizontal || style == .rings || style == .focus ? 2 : sample.providers.count
                let dock = metrics.frame(in: CGRect(x: 0, y: 0, width: 900, height: 600), count: count, side: side, position: 0.5)
                let scale = min((proxy.size.width - 12) / dock.width, (proxy.size.height - 10) / dock.height)
                let offset = (dock.width / 2 + metrics.edgeGap) * scale
                let edge = side == .right ? proxy.size.width - offset : offset
                let baseline = proxy.size.height - (dock.height / 2 + metrics.edgeGap) * scale
                sampleDock(sample, count: count)
                    .frame(width: dock.width, height: dock.height)
                    .background(opaque ? Color(nsColor: .windowBackgroundColor) : Color(nsColor: .windowBackgroundColor).opacity(0.63), in: shape)
                    .overlay { shape.stroke(.primary.opacity(0.18), lineWidth: 1.5) }
                    .scaleEffect(scale)
                    .position(x: style.horizontal ? proxy.size.width / 2 : edge,
                              y: style.horizontal ? baseline : proxy.size.height / 2)
            }
        }
        .clipped().allowsHitTesting(false).accessibilityHidden(true)
    }

    private var shape: AnyShape {
        if style == .rings {
            return metrics.floating
                ? AnyShape(RoundedRectangle(cornerRadius: metrics.width / 2, style: .continuous))
                : AnyShape(EdgeDockShape(side: side))
        }
        return AnyShape(DockSurface.shape(metrics: metrics, side: side))
    }

    private func sampleDock(_ snapshot: UsageSnapshot, count: Int) -> some View {
        let horizontal = style.horizontal
        let stack = horizontal ? AnyLayout(HStackLayout(spacing: 0)) : AnyLayout(VStackLayout(spacing: 0))
        let date = snapshot.generatedAt
        let providers = Array(snapshot.providers.prefix(count))
        let items = ForEach(providers) { provider in
            DockIndicator(provider: provider, summary: DockSummary(provider: provider, now: date, valueMode: mode,
                                                           secondLimit: style == .dual ? .off : secondLimit),
                          metrics: metrics, side: side, now: date)
                .padding(2)
                .frame(width: horizontal ? metrics.stride : nil, height: horizontal ? nil : metrics.stride)
        }
        return stack {
            if horizontal { Image(systemName: "circle.grid.2x3.fill").frame(width: metrics.grip) }
            if metrics.header > 0, let first = providers.first {
                DockFocusHeader(provider: first, summary: DockSummary(provider: first, now: date, valueMode: mode,
                                                           secondLimit: style == .dual ? .off : secondLimit),
                                metrics: metrics, valueMode: mode, now: date)
            }
            if style == .grid {
                LazyVGrid(columns: [GridItem(.flexible(), spacing: 0), GridItem(.flexible())], spacing: 0) { items }
            } else {
                items
            }
            let controls = metrics.stackedControls ? AnyLayout(VStackLayout(spacing: 5)) : AnyLayout(HStackLayout(spacing: 8))
            controls {
                Image(systemName: "rectangle.split.2x1")
                Image(systemName: "pin")
            }.foregroundStyle(.secondary)
                .frame(width: style == .adaptive ? metrics.dialSlot : nil)
                .frame(width: horizontal ? metrics.footer : nil, height: horizontal ? nil : metrics.footer)
                .frame(maxWidth: style == .adaptive ? .infinity : nil, alignment: side == .right ? .trailing : .leading)
        }
        .padding(horizontal ? .horizontal : .vertical, style == .rings ? metrics.size.contentInset : metrics.inset)
    }
}
