import SwiftUI

struct ProviderPeekView: View {
    @Bindable var model: UsageModel
    let providerID: String
    let width: CGFloat
    let maximumBodyHeight: CGFloat
    let close: @MainActor () -> Void
    let togglePin: @MainActor () -> Void
    let heightDidChange: @MainActor (CGFloat) -> Void
    @State private var contentHeight: CGFloat = 160
    private var size: EdgeDockSize { model.edgeDockSize }
    private var isMini: Bool { size == .mini }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: isMini ? 6 : 8) {
                if let provider = model.snapshot?.providers.first(where: { $0.id == providerID }) {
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
                }.disabled(model.isRefreshing).help("Refresh this provider's quotas without a model prompt")
                UsageIconButton(
                    title: model.dockPeekPinned ? "Unpin provider details" : "Pin provider details",
                    icon: model.dockPeekPinned ? .pinned : .pin, selected: model.dockPeekPinned, action: togglePin)
                UsageIconButton(title: "Close provider details", icon: .close, action: close)
            }.padding(.horizontal, size.peekInset).frame(height: size.peekHeaderHeight)
            ScrollView {
                if let provider = model.snapshot?.providers.first(where: { $0.id == providerID }) {
                    VStack(alignment: .leading, spacing: isMini ? 8 : 12) {
                        if model.dockAccount(for: provider.id).canChoose(in: provider) {
                            DockAccountSelector(model: model, provider: provider, label: "Dock")
                        }
                        let account = model.dockAccount(for: provider.id)
                        CompactProviderCard(
                            provider: provider, showHeading: false, refreshFailed: model.error != nil,
                            deadlines: (model.snapshot?.resetDeadlines ?? []).filter { deadline in
                                provider.rows.contains { $0.id == deadline.rowID && account.includes($0) }
                            },
                            resetThresholds: model.edgeDockResetThresholds)
                    }
                    .padding(size.peekInset)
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
            .simultaneousGesture(
                TapGesture().onEnded {
                    if model.dockProvider == providerID { model.dockPeekPinned = true }
                })
            HStack(spacing: 4) {
                Text("% used ·")
                if model.isRefreshing {
                    Text("Refreshing…")
                } else if let provider = model.snapshot?.providers.first(where: { $0.id == providerID }),
                    let oldest = provider.rows.compactMap(\.observedAt).min()
                {
                    Text("Data age")
                    Text(oldest, style: .relative)
                        .help("Oldest reported update: \(oldest.formatted(date: .abbreviated, time: .shortened))")
                } else {
                    Text("Update time unavailable")
                }
                Spacer(minLength: 0)
            }.font(.system(size: isMini ? 10 : 11)).foregroundStyle(.secondary)
                .padding(.horizontal, size.peekInset).frame(height: size.peekFooterHeight)
        }
        .frame(width: width)
        .tint(ProviderStyle.tint(providerID))
        .environment(\.controlSize, isMini ? .mini : .regular)
        .usagePanelSurface(in: RoundedRectangle(cornerRadius: size.peekCornerRadius))
        .background(UsageScrollStyle())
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
        .environment(\.usageSlimScrollbars, model.slimScrollbars)
    }
}
