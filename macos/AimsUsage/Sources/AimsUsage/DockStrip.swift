import SwiftUI
import UsageCore

/// Provider actions and update cadence stay the same across all compact layouts.
struct DockStrip: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Bindable var model: UsageModel
    let hoverProvider: @MainActor (String) -> Void
    let selectProvider: @MainActor (String) -> Void
    let openOverview: @MainActor () -> Void
    let showOptions: @MainActor (String?, CGPoint?) -> Void

    private var metrics: DockMetrics { model.dockMetrics }
    private var horizontal: Bool { metrics.style.horizontal }
    private var edge: Alignment { model.edgeDockSide == .right ? .trailing : .leading }

    var body: some View {
        TimelineView(.periodic(from: .now, by: 60)) { context in
            let providers = model.displayProviders
            let stack = horizontal ? AnyLayout(HStackLayout(spacing: 0)) : AnyLayout(VStackLayout(spacing: 0))
            stack {
                if horizontal {
                    Image(systemName: "circle.grid.2x3.fill")
                        .font(.system(size: 12)).foregroundStyle(.secondary)
                        .frame(width: metrics.grip).frame(maxHeight: .infinity)
                        .overlay { DockStripGrip(model: model) }
                        .help(metrics.floating ? "Drag to move the strip" : "Drag left or right. Choose Floating to move vertically.")
                        .accessibilityLabel("Move strip in Edge Dock placement settings")
                }
                if providers.isEmpty {
                    placeholder
                } else {
                    if metrics.header > 0, let provider = providers.first(where: { $0.id == model.dockProvider }) ?? providers.first {
                        DockFocusHeader(
                            provider: provider, summary: model.dockSummary(for: provider, now: context.date),
                            metrics: metrics, valueMode: model.edgeDockValueMode, now: context.date)
                    }
                    ScrollView(horizontal ? .horizontal : .vertical) {
                        if horizontal {
                            HStack(spacing: 0) { buttons(providers, now: context.date) }
                        } else if metrics.style == .grid {
                            LazyVGrid(columns: [GridItem(.flexible(), spacing: 0), GridItem(.flexible())], spacing: 0) {
                                buttons(providers, now: context.date)
                            }
                        } else {
                            VStack(spacing: 0) { buttons(providers, now: context.date) }
                        }
                    }
                    .scrollIndicators(.hidden)
                    .scrollBounceBehavior(.basedOnSize, axes: horizontal ? .horizontal : .vertical)
                }
                controls
            }
            .padding(horizontal ? .horizontal : .vertical, metrics.inset)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .usagePanelSurface(in: DockSurface.shape(metrics: metrics, side: model.edgeDockSide))
    }

    @ViewBuilder private var placeholder: some View {
        if model.snapshot != nil {
            NoVisibleProvidersView(model: model, compact: true, iconOnly: true)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let error = model.error {
            Button(action: openOverview) { Image(systemName: "exclamationmark.triangle").foregroundStyle(.orange) }
                .buttonStyle(.plain).accessibilityLabel("Open overview").help(error)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ProgressView().controlSize(.small).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func buttons(_ providers: [UsageProvider], now: Date) -> some View {
        ForEach(providers) { provider in
            let id = provider.id
            let summary = model.dockSummary(for: provider, now: now)
            let account = model.dockAccount(for: provider)
            let active = model.dockProvider == id
            let other = metrics.style == .dual ? summary.companionLimit : nil
            let window = summary.primaryLimit.map { $0.label + " " } ?? ""
            let reset = summary.resetText(now: now)
            let countdown = reset != "—" ? " · resets in \(reset)" : ""
            let detail = other.map { " · \($0.label) \(DockSummary.formatted($0.percent))" } ?? ""
            let label = "\(ProviderStyle.title(provider)) · \(account.title(in: provider)) · \(window)\(summary.value) \(model.edgeDockValueMode.title.lowercased())\(detail)\(countdown) · \(summary.explanation)\(summary.deadlineNote.map { " · " + $0 } ?? "")"
            Button { selectProvider(id) } label: {
                DockIndicator(provider: provider, summary: summary, account: account, metrics: metrics,
                              side: model.edgeDockSide, now: now)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(ProviderStyle.tint(id).opacity(active ? 0.14 : 0), in: RoundedRectangle(cornerRadius: 10))
                    .animation(reduceMotion || model.edgeDockReduceMotion ? nil : .easeOut(duration: 0.12), value: active)
                    .contentShape(Rectangle())
                    .padding(2)
                    .frame(width: horizontal ? metrics.stride : nil, height: horizontal ? nil : metrics.stride)
            }
            .buttonStyle(.plain)
            .onContinuousHover { phase in if case .active = phase { hoverProvider(id) } }
            .overlay { DockContextMenu { showOptions(id, $0) }.accessibilityHidden(true) }
            .accessibilityAction(named: Text("Dock options")) { showOptions(id, nil) }
            .accessibilityLabel(label).help(label + " · right-click to customize")
        }
    }

    private var controls: some View {
        let stacked = metrics.stackedControls
        let stack = stacked ? AnyLayout(VStackLayout(spacing: 0)) : AnyLayout(HStackLayout(spacing: 0))
        return stack {
            UsageIconButton(title: "Open overview", icon: model.error == nil ? .overview : .warning,
                            tint: model.error == nil ? nil : .orange, symbolSize: metrics.mini ? 12 : 14, width: metrics.controlSize, height: metrics.controlSize, action: openOverview)
                .overlay { DockContextMenu { showOptions(nil, $0) }.accessibilityHidden(true) }
                .accessibilityAction(named: Text("Dock options")) { showOptions(nil, nil) }
            UsageIconButton(title: model.edgeDockPinned ? "Unpin Edge Dock" : "Pin Edge Dock",
                            icon: model.edgeDockPinned ? .pinned : .pin, selected: model.edgeDockPinned,
                            symbolSize: metrics.mini ? 12 : 14, width: metrics.controlSize, height: metrics.controlSize) { model.edgeDockPinned.toggle() }
        }
        .frame(width: metrics.style == .adaptive ? metrics.dialSlot : nil)
        .frame(width: horizontal ? metrics.footer : nil, height: horizontal ? nil : metrics.footer)
        .frame(maxWidth: horizontal ? nil : .infinity, alignment: metrics.style == .adaptive ? edge : .center)
    }
}

enum DockSurface {
    static func shape(metrics: DockMetrics, side: EdgeDockSide) -> UnevenRoundedRectangle {
        let horizontal = metrics.style.horizontal
        let radius: CGFloat = metrics.mini ? 18 : 22
        let left = !metrics.floating && !horizontal && side == .left
        let right = !metrics.floating && !horizontal && side == .right
        let bottom = !metrics.floating && horizontal
        return UnevenRoundedRectangle(
            topLeadingRadius: left ? 0 : radius, bottomLeadingRadius: left || bottom ? 0 : radius,
            bottomTrailingRadius: right || bottom ? 0 : radius, topTrailingRadius: right ? 0 : radius)
    }
}

struct DockFocusHeader: View {
    let provider: UsageProvider
    let summary: DockSummary
    let metrics: DockMetrics
    let valueMode: DockValueMode
    let now: Date
    @Environment(\.locale) private var locale
    private var horizontal: Bool { metrics.style.horizontal }

    var body: some View {
        VStack(alignment: .leading, spacing: horizontal ? 1 : 3) {
            HStack(spacing: 5) {
                ProviderMark(id: provider.id, size: metrics.mini ? 15 : 18)
                Text(ProviderStyle.title(provider)).font(.system(size: metrics.mini ? 12 : 13, weight: .medium))
            }
            HStack(spacing: 5) {
                Text(summary.value).font(.system(size: horizontal ? 14 : 24, weight: .semibold))
                    .foregroundStyle(summary.blocked ? Color.orange : summary.isCached ? .secondary : .primary)
                if horizontal { reset }
            }
            if !horizontal {
                if let amount = summary.amount {
                    Text(valueMode == .used ? amount.usageRatio(locale: locale) : amount.remainingLabel(locale: locale))
                        .font(.system(size: metrics.mini ? 11 : 12)).foregroundStyle(.secondary)
                } else {
                    reset
                }
            }
        }
        .lineLimit(1).minimumScaleFactor(0.78).monospacedDigit()
        .padding(.horizontal, 8).padding(.bottom, horizontal ? 0 : 6)
        .frame(width: horizontal ? metrics.header : metrics.width, height: horizontal ? nil : metrics.header, alignment: .leading)
        .overlay(alignment: horizontal ? .trailing : .bottom) { Divider().padding(horizontal ? .vertical : .horizontal, 6) }
        .accessibilityElement(children: .combine)
    }

    private var reset: some View {
        Text(summary.resetText(now: now)).font(.system(size: metrics.mini ? 11 : 12)).foregroundStyle(.secondary)
    }
}
