import AppKit
import SwiftUI
import Testing

@testable import AimsUsage
@testable import UsageCore

/// Writes the overview, Edge Dock and provider details images used by the docs site, in light and dark,
/// from `Fixtures/usage.json`. Run with
/// `AIMS_RENDER_DOCS_PREVIEWS=1 swift test --filter renderDocsPreviews`.
@Test(.enabled(if: ProcessInfo.processInfo.environment["AIMS_RENDER_DOCS_PREVIEWS"] != nil))
@MainActor func renderDocsPreviews() async throws {
    _ = NSApplication.shared
    let repository = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../../..")
        .standardizedFileURL
    for id in ["claude", "codex", "kiro", "grok", "agy", "opencode"] {
        let mark = try #require(
            NSImage(contentsOf: repository.appending(path: "packaging/provider-marks/\(id).svg")))
        mark.isTemplate = true
        mark.setName("aims.provider.\(id)")
    }

    // Registered defaults live in memory only; nothing is written to a preferences domain.
    UserDefaults.standard.register(defaults: ["displayStyle": "gauges", "edgeDockPinned": true])
    let fixturePath = repository.appending(path: "macos/AimsUsage/Fixtures/usage.json")
    setenv("AIMS_USAGE_FIXTURE", fixturePath.path, 1)
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { _ in
            Issue.record("Docs previews must not run aims")
            throw CancellationError()
        })
    try #require(model.fixtureURL != nil)
    try #require(model.displayStyle == .gauges && model.edgeDockPinned)
    try #require(model.edgeDockSize == .standard && model.edgeDockSide == .right)
    try #require(model.edgeDockValueMode == .used && model.providerOrder.isEmpty && model.hiddenProviders.isEmpty)
    model.snapshot = try UsageSnapshot.decode(rebased(Data(contentsOf: fixturePath)))
    try #require(model.displayProviders.count == 6)

    let output = repository.appending(path: "docs/static/images")
    let screen = CGRect(x: 0, y: 0, width: 1440, height: 900)
    let themes: [(suffix: String, appearance: NSAppearance.Name)] = [("", .aqua), ("-dark", .darkAqua)]
    for theme in themes {
        var height: CGFloat = 0
        try await render(
            UsageDashboard(
                model: model, togglePin: {}, close: {},
                width: UsageOverviewLayout.width(in: screen, style: .gauges),
                heightDidChange: { height = $0 }
            )
            .usagePanelSurface(in: RoundedRectangle(cornerRadius: 16)),
            width: UsageOverviewLayout.width(in: screen, style: .gauges), height: { height },
            appearance: theme.appearance, to: output.appending(path: "aims-usage-overview\(theme.suffix).png"))

        let dock = EdgeDockLayout.frame(
            in: screen, providerCount: model.displayProviders.count, side: .right, size: .standard, position: 0.5)
        try await render(
            EdgeDockView(
                model: model, maximumHeight: screen.height - 16, hoverProvider: { _ in }, selectProvider: { _ in },
                openOverview: {}, showOptions: { _, _ in }
            ),
            width: dock.width, height: { dock.height },
            appearance: theme.appearance, to: output.appending(path: "aims-usage-edge-dock\(theme.suffix).png"))

        model.dockPeekPinned = true
        let peekWidth = EdgeDockLayout.peekWidth(in: screen, size: .standard)
        try await render(
            ProviderPeekView(
                model: model, providerID: "claude", width: peekWidth,
                maximumBodyHeight: EdgeDockLayout.peekMaximumBodyHeight(in: screen, size: .standard),
                close: {}, togglePin: {}, heightDidChange: { height = $0 }
            ),
            width: peekWidth, height: { height },
            appearance: theme.appearance, to: output.appending(path: "aims-usage-hover\(theme.suffix).png"))
        model.dockPeekPinned = false
    }
    for name in ["aims-usage-overview", "aims-usage-edge-dock", "aims-usage-hover"] {
        let light = try #require(NSBitmapImageRep(data: Data(contentsOf: output.appending(path: "\(name).png"))))
        let dark = try #require(NSBitmapImageRep(data: Data(contentsOf: output.appending(path: "\(name)-dark.png"))))
        #expect(light.pixelsWide == dark.pixelsWide && light.pixelsHigh == dark.pixelsHigh, "\(name)")
    }
}

/// Moves every fixture date so `generatedAt` is just ahead of now, keeping the countdowns it was written with.
private func rebased(_ data: Data) throws -> Data {
    var text = try #require(String(data: data, encoding: .utf8))
    let pattern = /\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z/
    let generated = try #require(text.firstMatch(of: /"generatedAt":\s*"([^"]+)"/)?.output.1)
    let offset = Date.now.addingTimeInterval(30).timeIntervalSince(try Date(String(generated), strategy: .iso8601))
    text = text.replacing(pattern) { match in
        guard let date = try? Date(String(match.output), strategy: .iso8601) else { return String(match.output) }
        return date.addingTimeInterval(offset).formatted(.iso8601)
    }
    return Data(text.utf8)
}

/// Draws a view with its opaque Reduce Transparency surface, at 2× into an sRGB bitmap with alpha.
@MainActor private func render(
    _ view: some View, width: CGFloat, height: () -> CGFloat, appearance: NSAppearance.Name, to url: URL
) async throws {
    let scheme: ColorScheme = appearance == .darkAqua ? .dark : .light
    let host = NSHostingView(
        rootView: view.environment(\.colorScheme, scheme).environment(\.usageOpaqueSurface, true))
    host.appearance = NSAppearance(named: appearance)
    host.frame = CGRect(x: 0, y: 0, width: width, height: 400)
    // The panels settle their height through a preference, so let SwiftUI apply it before sizing.
    for _ in 0..<6 {
        host.layoutSubtreeIfNeeded()
        try await Task.sleep(for: .milliseconds(50))
        if height() > 0 { host.setFrameSize(CGSize(width: width, height: height().rounded(.up))) }
    }
    let size = host.frame.size
    try #require(size.height > 0 && size.height == height().rounded(.up))
    host.layoutSubtreeIfNeeded()

    let bitmap = try #require(
        NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: Int(size.width * 2), pixelsHigh: Int(size.height * 2),
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
            bytesPerRow: 0, bitsPerPixel: 0)?.retagging(with: .sRGB))
    bitmap.size = size
    host.cacheDisplay(in: host.bounds, to: bitmap)
    let png = try #require(bitmap.representation(using: .png, properties: [:]))
    try png.write(to: url)
}
