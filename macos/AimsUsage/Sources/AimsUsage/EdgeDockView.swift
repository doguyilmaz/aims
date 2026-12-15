import SwiftUI
import UsageCore

struct EdgeDockView: View {
    @Bindable var model: UsageModel
    let maximumHeight: CGFloat
    let hoverProvider: @MainActor (String) -> Void
    let selectProvider: @MainActor (String) -> Void
    let openOverview: @MainActor () -> Void
    let showOptions: @MainActor (String?, CGPoint?) -> Void
    private var size: EdgeDockSize { model.edgeDockSize }
    private var footerSymbolSize: CGFloat? { size == .mini ? 12 : nil }

    var body: some View {
        Group {
            if model.edgeDockStyle == .rings {
                classic
            } else {
                DockStrip(model: model, hoverProvider: hoverProvider, selectProvider: selectProvider,
                          openOverview: openOverview, showOptions: showOptions)
            }
        }
        .dockPresentation(model)
        .onHover { model.holdOrder(.dock, $0) }
        .onDisappear { model.holdOrder(.dock, false) }
    }

    private var classic: some View {
        VStack(spacing: 8) {
            if model.snapshot != nil && model.displayProviders.isEmpty {
                NoVisibleProvidersView(model: model, compact: true)
            } else if model.snapshot != nil {
                let providers = model.displayProviders
                let fits = CGFloat(providers.count) * size.rowStride - 4 <= maximumHeight - size.chromeHeight - 4
                ScrollView {
                    VStack(spacing: 4) {
                        ForEach(providers) { provider in
                            TimelineView(.periodic(from: .now, by: 60)) { context in
                                let account = model.dockAccount(for: provider)
                                let summary = model.dockSummary(for: provider, now: context.date)
                                let reading = summary.readingLabel(dual: false, now: context.date)
                                Button {
                                    selectProvider(provider.id)
                                } label: {
                                    EdgeDockRing(
                                        provider: provider, summary: summary, account: account, size: size
                                    )
                                    .frame(width: size.width - 10, height: size.rowStride - 4)
                                    .background(
                                        ProviderStyle.tint(provider.id).opacity(
                                            model.dockProvider == provider.id ? 0.13 : 0),
                                        in: RoundedRectangle(cornerRadius: 13)
                                    )
                                    .contentShape(RoundedRectangle(cornerRadius: 13))
                                }
                                .buttonStyle(.plain)
                                .onContinuousHover { phase in
                                    if case .active = phase { hoverProvider(provider.id) }
                                }
                                .overlay {
                                    DockContextMenu { showOptions(provider.id, $0) }
                                        .accessibilityHidden(true)
                                }
                                .accessibilityAction(named: Text("Dock options")) { showOptions(provider.id, nil) }
                                .accessibilityLabel(
                                    "\(ProviderStyle.title(provider))\(account == .all ? "" : " " + account.title(in: provider)) usage, \(reading), \(summary.explanation)\(summary.deadlineNote.map { ", " + $0 } ?? "")"
                                )
                                .help(
                                    "\(ProviderStyle.title(provider)) · \(reading) · \(summary.explanation)\(summary.deadlineNote.map { " · " + $0 } ?? "") · right-click to customize"
                                )
                            }
                        }
                    }
                }
                .frame(
                    height: min(
                        max(0, CGFloat(providers.count) * size.rowStride - 4),
                        max(0, maximumHeight - size.chromeHeight - 4))
                )
                .scrollDisabled(fits)
                .scrollIndicators(.hidden)
                .scrollClipDisabled(fits)
            } else if let error = model.error {
                Button(action: openOverview) {
                    VStack(spacing: 6) {
                        Image(systemName: "exclamationmark.triangle")
                        Text("Check")
                    }
                    .font(.system(size: 12)).foregroundStyle(.orange).frame(height: 50)
                }.buttonStyle(.plain).help(error).accessibilityLabel("Usage unavailable; open overview")
            } else {
                ProgressView().controlSize(.small).frame(height: 50)
            }
            HStack(spacing: size == .mini ? 0 : 8) {
                UsageIconButton(
                    title: "Open overview", icon: model.error == nil ? .overview : .warning,
                    tint: model.error == nil ? nil : .orange, symbolSize: footerSymbolSize,
                    width: size == .mini ? 20 : 24, height: 20,
                    action: openOverview
                )
                .help(model.error ?? "Open overview · right-click for Dock options").accessibilityLabel("Open overview")
                .overlay { DockContextMenu { showOptions(nil, $0) }.accessibilityHidden(true) }
                .accessibilityAction(named: Text("Dock options")) { showOptions(nil, nil) }
                UsageIconButton(
                    title: model.edgeDockPinned ? "Unpin Edge Dock" : "Pin Edge Dock",
                    icon: model.edgeDockPinned ? .pinned : .pin, selected: model.edgeDockPinned,
                    symbolSize: footerSymbolSize,
                    width: size == .mini ? 20 : 24, height: 20
                ) {
                    model.edgeDockPinned.toggle()
                }
                .accessibilityValue(model.edgeDockPinned ? "Pinned" : "Unpinned")
            }.frame(height: 20)
        }
        .padding(.vertical, size.contentInset).frame(width: size.width)
        .frame(maxHeight: .infinity)
        .usagePanelSurface(in: model.edgeDockFloating
            ? AnyShape(RoundedRectangle(cornerRadius: size.width / 2, style: .continuous))
            : AnyShape(EdgeDockShape(side: model.edgeDockSide)))
    }
}
