import Foundation
import Testing

@testable import AimsUsage
@testable import UsageCore

@MainActor @Test(arguments: [false, true]) func dockLayoutsStayOnSelectedDisplayAndKeepPanelsClear(floating: Bool) {
    let screen = CGRect(x: -1440, y: 70, width: 1280, height: 720)
    for style in EdgeDockStyle.allCases {
        for size in EdgeDockSize.allCases {
            let metrics = DockMetrics(style: style, size: size, wide: true, floatingOverride: floating)
            for side in EdgeDockSide.allCases {
                for count in [0, 1, 3, 6, 24] {
                    let dock = metrics.frame(in: screen, count: count, side: side, position: side == .left ? 0 : 1)
                    #expect(screen.contains(dock))
                    if style.horizontal {
                        #expect(dock.minY == screen.minY + metrics.edgeGap)
                    } else if side == .left {
                        #expect(dock.minX == screen.minX + metrics.edgeGap)
                    } else {
                        #expect(dock.maxX == screen.maxX - metrics.edgeGap)
                    }
                    for marker in EdgeDockMarkerStyle.allCases {
                        let handle = EdgeDockLayout.handleFrame(
                            for: dock, side: side, marker: marker, size: size, horizontal: style.horizontal, screen: screen,
                            edgeGap: metrics.edgeGap)
                        let mark = marker.visualSize(for: size, horizontal: style.horizontal)
                        #expect(screen.contains(handle))
                        if style.horizontal {
                            #expect(handle.minY == screen.minY)
                        } else {
                            #expect(side == .right ? handle.maxX == screen.maxX : handle.minX == screen.minX)
                        }
                        #expect(dock.insetBy(dx: -14, dy: -14).intersects(handle))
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
        #expect(DockMetrics(style: .slim, size: size, wide: false).width == (size == .mini ? 40 : 48))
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
    for style in EdgeDockStyle.allCases {
        model.edgeDockStyle = style
        let attached: Set<EdgeDockStyle> = [.rings, .timed, .dual]
        #expect(model.edgeDockFloating == !attached.contains(style))
    }
    model.edgeDockStyle = .slim
    #expect(model.edgeDockSpacing == .balanced)
    #expect(model.dockMetrics.edgeGap == 16)
    model.edgeDockSpacing = .spacious
    #expect(make().dockMetrics.edgeGap == 20)
    model.edgeDockFloating = false
    #expect(model.dockMetrics.edgeGap == 0)
    model.edgeDockStyle = .horizontal
    model.moveStrip(to: CGPoint(x: 0.5, y: 0.3), save: false)
    #expect(model.movingStrip && model.edgeDockLift == 0.3)
    #expect(make().edgeDockLift == 0)
    model.moveStrip(to: CGPoint(x: 0.5, y: 0.7), save: true)
    #expect(!model.movingStrip)
    #expect(model.edgeDockFloating)
    #expect(model.edgeDockPosition == 0.5)
    model.edgeDockPosition = 0.75
    model.edgeDockStyle = .adaptive
    #expect(model.edgeDockPosition == 0.125)
    #expect(model.dockMetrics.width == model.dockMetrics.dialSlot)
    model.dockProvider = "claude"
    #expect(model.dockMetrics.width > model.dockMetrics.dialSlot)
    model.dockProvider = nil
    #expect(model.dockMetrics.width == model.dockMetrics.dialSlot)
    model.edgeDockExpanded = true
    model.edgeDockOpaque = true
    model.edgeDockReduceMotion = true
    let restored = make()
    #expect(restored.edgeDockStyle == .adaptive)
    #expect(restored.edgeDockOpaque && restored.edgeDockReduceMotion && restored.dockMetrics.width > restored.dockMetrics.dialSlot)
    restored.edgeDockStyle = .horizontalFocus
    #expect(restored.edgeDockPosition == 0.75)
    #expect(restored.edgeDockLift == 0.7)
    #expect(restored.dockMetrics.edgeGap == 20)
    restored.edgeDockStyle = .slim
    #expect(!restored.edgeDockFloating)
    restored.edgeDockFloating = true
    #expect(make().edgeDockFloating)
    defaults.set("unknown", forKey: "edgeDockSpacing")
    #expect(make().edgeDockSpacing == .balanced)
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
    #expect(summary.dualLimits.map(\.percent) == [10, 77])
    #expect(summary.resetText(now: now) != "—")
    #expect(summary.resetText(now: now.addingTimeInterval(2700)) == "—")
    let single = DockSummary(provider: snapshot.providers[0], now: now, account: .account("other"))
    #expect(single.percent == 88)
    #expect(single.dualLimits.isEmpty)
    let tie = DockSummary(provider: snapshot.providers[1], now: now)
    #expect(tie.percent == 90)
    #expect(tie.primaryLimit == nil)
    #expect(tie.dualLimits.isEmpty)
    #expect(tie.resetText(now: now) == "—")
    let stale = DockSummary(provider: snapshot.providers[0], now: now.addingTimeInterval(86400))
    #expect(stale.isCached)
    #expect(stale.primaryLimit == nil)
    #expect(stale.dualLimits.isEmpty)
}

@MainActor @Test(arguments: EdgeDockSpacing.allCases) func floatingStripsRoundTripDesktopCoordinatesAndFlipPanels(spacing: EdgeDockSpacing) {
    let screen = CGRect(x: -1728, y: -600, width: 1440, height: 720)
    for style in [EdgeDockStyle.horizontal, .horizontalFocus] {
        for lift in [0.0, 0.25, 0.5, 0.75, 1.0] {
            let metrics = DockMetrics(style: style, size: .standard, wide: false, lift: lift, spacing: spacing)
            let dock = metrics.frame(in: screen, count: 6, side: .left, position: 0.25)
            let position = metrics.stripPosition(origin: dock.origin, size: dock.size, in: screen)
            #expect(position == CGPoint(x: 0.25, y: lift))
            let frame = EdgeDockLayout.peekFrame(
                in: screen, dock: dock, side: .right, size: .standard, providerIndex: 2, height: 600, metrics: metrics)
            let options = DockOptionsLayout.frame(
                in: screen, dock: dock, side: .right, pointerY: 0, height: 600, bottomX: dock.midX)
            for panel in [frame, options] {
                #expect(screen.contains(panel))
                #expect(lift > 0.5 ? panel.maxY < dock.minY : panel.minY > dock.maxY)
            }
            let handle = EdgeDockLayout.handleFrame(for: dock, side: .right, horizontal: true, screen: screen, edgeGap: metrics.edgeGap)
            #expect(EdgeDockVisibility.contains(CGPoint(x: handle.midX, y: handle.midY), dock: dock, peek: nil, activation: handle))
            let outside = metrics.stripPosition(origin: CGPoint(x: -5000, y: 2000), size: dock.size, in: screen)
            #expect(outside == CGPoint(x: 0, y: 1))
        }
    }
}

@MainActor @Test func duoKeepsTiedWindowsTogetherWithoutGuessingASingleReset() throws {
    let snapshot = try UsageSnapshot.decode(Data(#"""
        {"schemaVersion":1,"generatedAt":"2026-11-14T12:00:00Z","providers":[
          {"id":"codex","name":"Codex","installed":true,"rows":[
            {"id":"one","name":"One","observedAt":"2026-11-14T12:00:00Z","windows":[
              {"label":"week","pct":0,"resetsAt":"2026-11-16T12:00:00Z"},
              {"label":"5h","pct":0,"resetsAt":"2026-11-14T13:00:00Z"}]}]}]}
        """#.utf8))
    let now = snapshot.generatedAt
    let summary = DockSummary(provider: snapshot.providers[0], now: now)
    #expect(summary.primaryLimit == nil)
    #expect(summary.resetText(now: now) == "—")
    #expect(summary.dualLimits.map(\.label) == ["5h", "7d"])
    #expect(summary.readingLabel(dual: false, now: now) == "0% used")
    let text = summary.readingLabel(dual: true, now: now)
    #expect(text.contains("5h 0% used · resets in 1h"))
    #expect(text.contains("7d 0% used · resets in 2d"))
}

@MainActor @Test func interruptedStripMovePersistsOnceWithoutReenteringLayout() throws {
    let name = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: name))
    defer { defaults.removePersistentDomain(forName: name) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults, commandRunner: { _ in throw CancellationError() })
    model.edgeDockStyle = .horizontal
    var updates = 0
    model.dockPositionDidChange = { updates += 1 }
    model.moveStrip(to: CGPoint(x: 0.38, y: 0.42), save: false)
    #expect(model.movingStrip)
    model.finishStripMove()
    model.finishStripMove()
    #expect(!model.movingStrip)
    #expect(updates == 1)
    #expect(defaults.double(forKey: "edgeDockHorizontalPosition") == 0.38)
    #expect(defaults.double(forKey: "edgeDockLift") == 0.42)
    model.moveStrip(to: CGPoint(x: 0.8, y: 0.7), save: false)
    model.edgeDockStyle = .slim
    #expect(!model.movingStrip)
    #expect(defaults.double(forKey: "edgeDockHorizontalPosition") == 0.8)
    #expect(defaults.double(forKey: "edgeDockLift") == 0.7)
}
