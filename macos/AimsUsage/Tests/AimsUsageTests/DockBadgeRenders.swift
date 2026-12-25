import AppKit
import SwiftUI
import Testing

@testable import AimsUsage
@testable import UsageCore

/// Writes the Edge Dock ring images used by the docs site. Run with
/// `AIMS_RENDER_DOCK_BADGES=1 swift test --filter renderDockBadgesForDocs`.
@Test(.enabled(if: ProcessInfo.processInfo.environment["AIMS_RENDER_DOCK_BADGES"] != nil))
@MainActor func renderDockBadgesForDocs() throws {
    let repository = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../../..")
        .standardizedFileURL
    for id in ["claude", "codex"] {
        let mark = try #require(
            NSImage(contentsOf: repository.appending(path: "packaging/provider-marks/\(id).svg")))
        mark.isTemplate = true
        mark.setName("aims.provider.\(id)")
    }
    let output = repository.appending(path: "docs/static/images/dock-badges")
    try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)

    let now = try Date("2026-12-03T00:00:00Z", strategy: .iso8601)
    func provider(_ rows: String, id: String = "codex", error: String = "") throws -> UsageProvider {
        try UsageSnapshot.decode(
            Data(
                #"{"schemaVersion":1,"generatedAt":"2026-12-03T00:00:00Z","providers":[{"id":"\#(id)","name":"x","installed":true\#(error),"rows":[\#(rows)]}]}"#
                    .utf8)
        ).providers[0]
    }
    let current = #""observedAt":"2026-12-03T00:00:00Z""#
    let stale = #""observedAt":"2026-12-02T20:00:00Z""#
    let usage = #"{"id":"work","name":"work",\#(current),"windows":[{"label":"7d","pct":42}]}"#
    func deadline(days: Double, kind: ResetDeadline.Kind) -> ResetDeadline {
        ResetDeadline(
            id: "x", providerID: "codex", rowID: "work", title: "Full reset",
            date: now.addingTimeInterval(days * 86_400), kind: kind)
    }

    let renders:
        [(
            name: String, provider: UsageProvider, account: DockAccountFocus, size: EdgeDockSize,
            deadlines: [ResetDeadline]
        )] = [
            ("normal", try provider(usage), .all, .standard, []),
            ("reset-credit-yellow", try provider(usage), .all, .standard, [deadline(days: 5, kind: .banked)]),
            ("reset-credit-red", try provider(usage), .all, .standard, [deadline(days: 1, kind: .banked)]),
            ("reminder-yellow", try provider(usage), .all, .standard, [deadline(days: 5, kind: .reminder)]),
            ("reminder-red", try provider(usage), .all, .standard, [deadline(days: 1, kind: .reminder)]),
            ("sign-in-ends-yellow", try provider(usage), .all, .standard, [deadline(days: 2, kind: .signIn)]),
            ("sign-in-ends-red", try provider(usage), .all, .standard, [deadline(days: 0.5, kind: .signIn)]),
            (
                "sign-in",
                try provider(
                    #"{"id":"work","name":"work",\#(current),"error":"expired","errorKind":"signIn","windows":[{"label":"7d","pct":42}]}"#
                ), .all, .standard, []
            ),
            (
                "update",
                try provider(
                    #"{"id":"work","name":"work",\#(current),"error":"old CLI","errorKind":"update","windows":[{"label":"7d","pct":42}]}"#
                ), .all, .standard, []
            ),
            (
                "unsupported",
                try provider(#"{"id":"work","name":"work",\#(current),"error":"no usage","errorKind":"unsupported"}"#),
                .all, .standard, []
            ),
            (
                "failed",
                try provider(
                    #"{"id":"work","name":"work",\#(stale),"error":"timeout","windows":[{"label":"7d","pct":42}]}"#),
                .all, .standard, []
            ),
            (
                "cached", try provider(#"{"id":"work","name":"work",\#(stale),"windows":[{"label":"7d","pct":42}]}"#),
                .all, .standard, []
            ),
            (
                "account",
                try provider(
                    usage + #",{"id":"personal","name":"personal",\#(current),"windows":[{"label":"7d","pct":10}]}"#,
                    id: "claude"), .account("work"), .standard, []
            ),
            (
                "blocked",
                try provider(
                    #"{"id":"work","name":"work",\#(current),"windows":[{"label":"7d","pct":100,"limited":true}]}"#),
                .all, .standard, []
            ),
            (
                "blocked-mini",
                try provider(
                    #"{"id":"work","name":"work",\#(current),"windows":[{"label":"7d","pct":100,"limited":true}]}"#),
                .all, .mini, []
            ),
            ("no-reading", try provider(#"{"id":"work","name":"work",\#(current)}"#), .all, .standard, []),
        ]
    // Offscreen renders draw the Dock's glass as clear; these are the glass's on-screen colours.
    let themes: [(suffix: String, appearance: NSAppearance.Name, scheme: ColorScheme, panel: Color)] = [
        ("", .aqua, .light, Color(white: 0.97)),
        ("-dark", .darkAqua, .dark, Color(white: 0.17)),
    ]
    for render in renders {
        let summary = DockSummary(
            provider: render.provider, now: now, account: render.account, deadlines: render.deadlines)
        for theme in themes {
            let view = EdgeDockRing(
                provider: render.provider, summary: summary, size: render.size
            )
            .frame(width: render.size.width - 10, height: render.size.rowStride - 4)
            .padding(4)
            .background(theme.panel, in: RoundedRectangle(cornerRadius: 12))
            .environment(\.colorScheme, theme.scheme)
            // ImageRenderer draws template images as solid squares; AppKit draws them as the app does.
            let host = NSHostingView(rootView: view)
            host.appearance = NSAppearance(named: theme.appearance)
            host.frame = CGRect(origin: .zero, size: host.fittingSize)
            host.layoutSubtreeIfNeeded()
            let bitmap = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: bitmap)
            let png = try #require(bitmap.representation(using: .png, properties: [:]))
            try png.write(to: output.appending(path: "\(render.name)\(theme.suffix).png"))
        }
    }
}
