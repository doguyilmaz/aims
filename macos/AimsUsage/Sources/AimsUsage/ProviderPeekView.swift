import SwiftUI
import UsageCore

struct ProviderPeekView: View {
    @Bindable var model: UsageModel
    let providerID: String
    let width: CGFloat
    let maximumBodyHeight: CGFloat
    let close: @MainActor () -> Void
    let togglePin: @MainActor () -> Void
    let heightDidChange: @MainActor (CGFloat) -> Void
    @Environment(\.openSettings) private var openSettings
    @State private var contentHeight: CGFloat = 160
    @State private var inspection: TrendInspection?
    @State private var tokenInspection: String?
    private var size: EdgeDockSize { model.edgeDockSize }
    private var isMini: Bool { size == .mini }
    private var showsHistory: Bool { model.dockPeekPinned && !isMini }
    private var provider: UsageProvider? { model.displayProviders.first { $0.id == providerID } }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: isMini ? 6 : 8) {
                if let provider {
                    ProviderMark(id: provider.id, size: isMini ? 18 : 22)
                    if let error = model.error {
                        Image(systemName: "exclamationmark.triangle").foregroundStyle(.orange).help(error)
                    }
                    Text(ProviderStyle.title(provider)).font(.system(size: isMini ? 13 : 15, weight: .semibold))
                        .lineLimit(1).layoutPriority(1)
                    Spacer()
                    let unit = provider.id == "agy" ? "group" : provider.id == "opencode" ? "budget" : "account"
                    Text("\(provider.rows.count) \(unit)\(provider.rows.count == 1 ? "" : "s")")
                        .font(.system(size: isMini ? 10 : 11)).foregroundStyle(.secondary).fixedSize()
                }
                UsageIconButton(title: "Refresh quotas", icon: .refresh, busy: model.isRefreshing) {
                    Task { await model.refresh(provider: providerID) }
                }.disabled(model.isRefreshing || model.fixtureURL != nil).help("Refresh this provider's quotas without a model prompt")
                UsageIconButton(
                    title: model.dockPeekPinned ? "Unpin provider details" : "Pin provider details",
                    icon: model.dockPeekPinned ? .pinned : .pin, selected: model.dockPeekPinned, action: togglePin)
                UsageIconButton(title: "Close provider details", icon: .close, action: close)
            }.padding(.horizontal, size.peekInset).frame(height: size.peekHeaderHeight)
                .overlay(alignment: .bottom) { Divider() }
            ScrollView {
                if let provider {
                    VStack(alignment: .leading, spacing: isMini ? 8 : 12) {
                        let account = model.dockAccount(for: provider)
                        if account.canChoose(in: provider) {
                            DockAccountSelector(model: model, provider: provider, label: "Dock")
                        }
                        let rowIDs = Set(account.rows(in: provider).map(\.id))
                        CompactProviderCard(
                            provider: provider, showHeading: false, refreshFailed: model.error != nil,
                            deadlines: (model.snapshot?.resetDeadlines ?? []).filter { deadline in
                                deadline.providerID == provider.id && rowIDs.contains(deadline.rowID)
                            },
                            resetThresholds: model.edgeDockResetThresholds)
                            .environment(\.usageHistory, showsHistory ? model.history : .empty)
                            .environment(\.inspectableTrends, showsHistory)
                        if let tokens = DockTokenSummary(
                            report: model.analytics.report, provider: providerID, visible: model.showDockTokens)
                        {
                            Button {
                                Task { await model.analytics.focus(providerID, in: model) }
                                model.requestedSettingsSection = .analytics
                                openSettings()
                                NSApp.activate(ignoringOtherApps: true)
                            } label: {
                                HStack {
                                    Text(tokens.today == nil ? "Open Analytics" : (account == .all ? "Tokens today" : "Tokens today · All accounts"))
                                        .foregroundStyle(.secondary).fixedSize()
                                    if showsHistory && !tokens.values.isEmpty {
                                        TokenStrip(values: tokens.values, dates: tokens.dates, tint: AnalyticsPalette.tint(providerID))
                                            .frame(height: 14)
                                    } else { Spacer() }
                                    if let today = tokens.today {
                                        Text(today.formatted(.number.notation(.compactName))).monospacedDigit().fixedSize()
                                    }
                                    Image(systemName: "arrow.up.right").font(.caption)
                                }.font(.callout).contentShape(Rectangle())
                            }.buttonStyle(.plain)
                                .help(tokens.today.map { "\($0.formatted()) tokens today across all accounts · Open Analytics" }
                                      ?? "No measurements today · Open Analytics")
                        }
                    }
                    .padding(.horizontal, size.peekInset).padding(.vertical, isMini ? 8 : 12)
                    .background {
                        GeometryReader { geometry in
                            Color.clear.preference(key: ContentHeightKey.self, value: geometry.size.height)
                        }
                    }
                }
            }
            .frame(height: min(contentHeight, maximumBodyHeight))
            .scrollDisabled(contentHeight <= maximumBodyHeight + 1)
            .scrollIndicators(contentHeight > maximumBodyHeight + 1 ? .automatic : .hidden)
            .onPreferenceChange(TokenInspectionKey.self) { tokenInspection = $0 }
            .onPreferenceChange(TrendInspectionKey.self) { inspection = $0 }
            .onChange(of: showsHistory, initial: true) {
                if showsHistory { model.readHistoryIfDue() }
            }
            HStack(spacing: 4) {
                if showsHistory, let tokenInspection {
                    Image(systemName: "chart.bar.xaxis").accessibilityHidden(true)
                    Text(tokenInspection).monospacedDigit().foregroundStyle(.primary).lineLimit(1)
                    Spacer(minLength: 0)
                } else if showsHistory, let inspection {
                    Image(systemName: "clock.arrow.circlepath").accessibilityHidden(true)
                    Text("\(inspection.label) history").lineLimit(1)
                    Spacer(minLength: 4)
                    Text(inspection.point.date, format: .dateTime.day().month().hour().minute())
                    Text("·")
                    Text(String(format: "%.0f%%", inspection.point.percent))
                        .fontWeight(.semibold).monospacedDigit().foregroundStyle(.primary)
                } else {
                    Text("% used")
                    Spacer(minLength: 4)
                    if model.isRefreshing {
                        Text("Refreshing…")
                    } else if let oldest = provider?.rows.compactMap(\.observedAt).min() {
                        Image(systemName: "clock").accessibilityHidden(true)
                        Text("Data age")
                        Text(oldest, style: .relative)
                            .help("Oldest reported update: \(oldest.formatted(date: .abbreviated, time: .shortened))")
                    } else {
                        Text("Update time unavailable")
                    }
                }
            }.font(.system(size: isMini ? 11 : 12)).foregroundStyle(.secondary)
                .padding(.horizontal, size.peekInset).frame(height: size.peekFooterHeight)
                .overlay(alignment: .top) { Divider() }
        }
        .frame(width: width)
        .tint(ProviderStyle.tint(providerID))
        .environment(\.controlSize, isMini ? .mini : .regular)
        .usagePanelSurface(in: RoundedRectangle(cornerRadius: size.peekCornerRadius))
        .onPreferenceChange(ContentHeightKey.self) { value in
            guard value > 0 else { return }
            if abs(contentHeight - value) > 0.5 { contentHeight = value }
            heightDidChange(min(value, maximumBodyHeight) + size.peekChromeHeight)
        }
        .onChange(of: maximumBodyHeight) {
            heightDidChange(min(contentHeight, maximumBodyHeight) + size.peekChromeHeight)
        }
        .onChange(of: size) { heightDidChange(min(contentHeight, maximumBodyHeight) + size.peekChromeHeight) }
        .onExitCommand(perform: close)
    }
}
