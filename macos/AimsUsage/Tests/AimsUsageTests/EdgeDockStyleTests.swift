import Foundation
import Testing

@testable import AimsUsage
@testable import UsageCore

@MainActor @Test func dockLayoutsStayOnSelectedDisplayAndKeepPanelsClear() {
    let screen = CGRect(x: -1440, y: 70, width: 1280, height: 720)
    for style in EdgeDockStyle.allCases {
        for size in EdgeDockSize.allCases {
            let metrics = DockMetrics(style: style, size: size, wide: true)
            for side in EdgeDockSide.allCases {
                for count in [0, 1, 3, 6, 24] {
                    let dock = metrics.frame(in: screen, count: count, side: side, position: side == .left ? 0 : 1)
                    #expect(screen.contains(dock))
                    if style.horizontal {
                        #expect(dock.minY == screen.minY)
                    } else if side == .left {
                        #expect(dock.minX == screen.minX)
                    } else {
                        #expect(dock.maxX == screen.maxX)
                    }
                    for marker in EdgeDockMarkerStyle.allCases {
                        let handle = EdgeDockLayout.handleFrame(
                            for: dock, side: side, marker: marker, size: size, horizontal: style.horizontal)
                        let mark = marker.visualSize(for: size, horizontal: style.horizontal)
                        #expect(dock.contains(handle))
                        #expect(handle.width >= mark.width && handle.height >= mark.height)
                    }
                    for flipped in [false, true] {
                        #expect(dock.contains(metrics.overview(in: dock, flipped: flipped, side: side)))
                    }
                    let index = max(0, count - 1)
                    let anchor = metrics.anchor(in: dock, index: index)
                    let peek = EdgeDockLayout.peekFrame(
                        in: screen, dock: dock, side: side, size: size, providerIndex: index, height: 900, metrics: metrics)
                    let options = DockOptionsLayout.frame(
                        in: screen, dock: dock, side: side, pointerY: anchor.y, height: 900,
                        bottomX: style.horizontal ? anchor.x : nil)
                    for panel in [peek, options] {
                        #expect(screen.contains(panel))
                        #expect(!panel.intersects(dock))
                    }
                }
            }
        }
    }
}

@MainActor @Test func narrowDockAndAdaptiveTargetsStayAligned() {
    let screen = CGRect(x: 10, y: 60, width: 1200, height: 800)
    for size in EdgeDockSize.allCases {
        #expect(DockMetrics(style: .slim, size: size, wide: false).width == (size == .mini ? 32 : 36))
        let grid = DockMetrics(style: .grid, size: size, wide: false)
        #expect(grid.anchor(in: screen, index: 0).y == grid.anchor(in: screen, index: 1).y)
        #expect(grid.anchor(in: screen, index: 2).y < grid.anchor(in: screen, index: 1).y)
        for side in EdgeDockSide.allCases {
            let buttons = [false, true].map { wide in
                let metrics = DockMetrics(style: .adaptive, size: size, wide: wide)
                let dock = metrics.frame(in: screen, count: 6, side: side, position: 0.25)
                return metrics.overview(in: dock, flipped: false, side: side)
            }
            #expect(buttons[0] == buttons[1])
        }
    }
}

@MainActor @Test func dockPreferencesRestoreAndPreserveTheOriginalRail() throws {
    let name = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: name))
    defer { defaults.removePersistentDomain(forName: name) }
    func make() -> UsageModel {
        UsageModel(configHomeOverride: "", pathDefaults: defaults, commandRunner: { _ in throw CancellationError() })
    }
    defaults.set(0.125, forKey: "edgeDockPosition")
    let model = make()
    #expect(model.edgeDockStyle == .rings)
    #expect(!model.edgeDockOpaque && !model.edgeDockExpanded && !model.edgeDockReduceMotion)
    model.edgeDockStyle = .horizontal
    #expect(model.edgeDockPosition == 0.5)
    model.edgeDockPosition = 0.75
    model.edgeDockStyle = .adaptive
    #expect(model.edgeDockPosition == 0.125)
    #expect(model.dockMetrics.width == 44)
    model.dockProvider = "claude"
    #expect(model.dockMetrics.width > 44)
    model.dockProvider = nil
    #expect(model.dockMetrics.width == 44)
    model.edgeDockExpanded = true
    model.edgeDockOpaque = true
    model.edgeDockReduceMotion = true
    let restored = make()
    #expect(restored.edgeDockStyle == .adaptive)
    #expect(restored.edgeDockOpaque && restored.edgeDockReduceMotion && restored.dockMetrics.width > 44)
    restored.edgeDockStyle = .horizontalFocus
    #expect(restored.edgeDockPosition == 0.75)
    defaults.set("unrecognized", forKey: "edgeDockStyle")
    #expect(make().edgeDockStyle == .rings)
}

@MainActor @Test func dualAndCountdownNeverCombineAccountsOrGuessTies() throws {
    let snapshot = try UsageSnapshot.decode(Data(#"""
        {"schemaVersion":1,"generatedAt":"2026-11-14T12:00:00Z","providers":[
          {"id":"claude","name":"Claude","installed":true,"rows":[
            {"id":"work","name":"Work","observedAt":"2026-11-14T12:00:00Z","windows":[{"label":"5h","pct":90,"resetsAt":"2026-11-14T12:45:00Z"},{"label":"7d","pct":23}]},
            {"id":"other","name":"Other","observedAt":"2026-11-14T12:00:00Z","windows":[{"label":"7d","pct":88}]}]},
          {"id":"codex","name":"Codex","installed":true,"rows":[
            {"id":"one","name":"One","observedAt":"2026-11-14T12:00:00Z","windows":[{"label":"5h","pct":90,"resetsAt":"2026-11-14T12:45:00Z"}]},
            {"id":"two","name":"Two","observedAt":"2026-11-14T12:00:00Z","windows":[{"label":"7d","pct":90}]}]}]}
        """#.utf8))
    let now = snapshot.generatedAt
    let summary = DockSummary(provider: snapshot.providers[0], now: now, valueMode: .remaining)
    #expect(summary.primaryLimit?.percent == 10)
    #expect(summary.companionLimit?.percent == 77)
    #expect(summary.resetText(now: now) != "—")
    #expect(summary.resetText(now: now.addingTimeInterval(2700)) == "—")
    let single = DockSummary(provider: snapshot.providers[0], now: now, account: .account("other"))
    #expect(single.percent == 88)
    #expect(single.companionLimit == nil)
    let tie = DockSummary(provider: snapshot.providers[1], now: now)
    #expect(tie.percent == 90)
    #expect(tie.primaryLimit == nil)
    #expect(tie.resetText(now: now) == "—")
    let stale = DockSummary(provider: snapshot.providers[0], now: now.addingTimeInterval(86400))
    #expect(stale.isCached)
    #expect(stale.primaryLimit == nil)
    #expect(stale.companionLimit == nil)
}
