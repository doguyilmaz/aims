import Foundation
import UsageCore

extension TokenReport {
    @MainActor static func sample(days: Int, group: String, provider: String, preferences: Preferences, snapshot: UsageSnapshot? = nil) -> Self {
        var report = Self()
        report.Settings = preferences
        guard preferences.Enabled else { return report }
        report.Group = group
        report.Provider = provider
        let now = Date.now
        let calendar = Calendar(identifier: .gregorian)
        func date(_ ago: Int) -> String {
            let d = calendar.date(byAdding: .day, value: -ago, to: now) ?? now
            let c = calendar.dateComponents([.year, .month, .day], from: d)
            return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
        }
        func ms(_ minutes: Int) -> Int64 {
            Int64(now.addingTimeInterval(Double(minutes * 60)).timeIntervalSince1970 * 1000)
        }
        func metric(_ n: Int, provider: String) -> Metric {
            guard n > 0 else { return Metric() }
            let input = n / 5
            let read = n / 2
            let write = provider == "claude" ? n / 10 : 0
            let output = n - input - read - write
            let records = max(1, n / 1200)
            let price: Double?
            switch provider {
            case "claude":
                price = (Double(input * 3 + output * 15) + Double(read) * 0.3 + Double(write) * 3.75) / 1e6
            case "codex":
                price = (Double(input) * 2.5 + Double(output * 15) + Double(read) * 0.25) / 1e6
            default: price = nil
            }
            return Metric(
                Tokens: n, Input: input, Read: read, Write: write,
                Output: output, Reasoning: provider == "codex" ? n / 20 : 0, Records: records,
                Unpriced: price == nil ? records : 0, Agents: n / 17000,
                APIUSD: price, Hit: Double(read) * 100 / Double(input + read + write))
        }
        func add(_ part: Metric, to total: inout Metric) {
            total.Tokens += part.Tokens
            total.Input += part.Input
            total.Read += part.Read
            total.Write += part.Write
            total.Output += part.Output
            total.Reasoning += part.Reasoning
            total.Records += part.Records
            total.Unpriced += part.Unpriced
            total.Agents += part.Agents
            if let price = part.APIUSD { total.APIUSD = (total.APIUSD ?? 0) + price }
            let n = total.Input + total.Read + total.Write
            if n > 0 { total.Hit = Double(total.Read) * 100 / Double(n) }
        }
        let ids = ["claude", "codex", "grok", "kiro", "opencode", "agy"]
        var totals = [String: Metric]()
        report.Dock = [:]
        report.DockKiroCredits = []
        let monthDays = calendar.component(.day, from: now)
        for ago in (0..<max(days, 31)).reversed() {
            var day = Metric(Name: date(ago))
            for (idx, id) in ids.enumerated() {
                if id == "kiro" {
                    let credits = 0.75 + Double(ago % 5) * 0.25
                    if ago < 14 { report.DockKiroCredits?.append(credits) }
                    if ago == 0 { report.Today.KiroCredits = credits }
                    if ago < monthDays { report.Month.KiroCredits = (report.Month.KiroCredits ?? 0) + credits }
                    if ago < days && (provider.isEmpty || provider == id) {
                        day.KiroCredits = credits
                        report.Total.KiroCredits = (report.Total.KiroCredits ?? 0) + credits
                    }
                }
                // Vary the fixture's daily intensity, including days with no token readings.
                // Keep the same day identical across filters, Dock and period changes.
                let scale = ago == 0 ? 100 : (ago * 73 + ago * ago * 19) % 113
                let units = (ago * 17 + idx * 31 + (id == "agy" ? 12 : 6)) % 23
                let n = (id == "kiro" && ago == 0) || scale < 7 ? 0 : units * 62 * scale / (idx + 1)
                if ago < 14 { report.Dock?[id, default: []].append(n) }
                guard n > 0 else { continue }
                let part = metric(n, provider: id)
                if ago == 0 { add(part, to: &report.Today) }
                if ago < monthDays { add(part, to: &report.Month) }
                guard ago < days && (provider.isEmpty || provider == id) else { continue }
                let name: String
                switch group {
                case "model":
                    name =
                        ["claude/claude-sonnet-4-6", "codex/gpt-5.4", "grok/grok", "kiro/Unknown", "opencode/Unknown", "agy/Unknown"][
                            idx]
                case "account": name = ["claude/work", "codex/personal", "Unassigned", "Unassigned", "opencode/personal", "Unassigned"][idx]
                case "session": name = id + "/a51be92f" + String(idx)
                case "app": name = ["t3-code", "terminal", "Unknown", "Unknown", "Unknown", "Unknown"][idx]
                case "project":
                    name = preferences.HideProjects ? "Hidden or unknown" : ["aims", "studio", "mobile"][idx % 3]
                default: name = id
                }
                add(part, to: &totals[name, default: Metric(Name: name)])
                add(part, to: &day)
                add(part, to: &report.Total)
            }
            if ago < days { report.Days.append(day) }
        }
        report.UnassignedTokens = totals["Unassigned"]?.Tokens
        report.Groups = totals.values.sorted { $0.Tokens > $1.Tokens }
        report.From = date(days - 1)
        report.Through = date(0)
        if preferences.DailyTokens > 0 && report.Today.Tokens >= preferences.DailyTokens {
            report.Alerts.append("Daily token budget reached")
        }
        if preferences.MonthlyUSD > 0 && (report.Month.APIUSD ?? 0) >= preferences.MonthlyUSD {
            report.Alerts.append("Monthly API equivalent reached")
        }
        // The Dock and the Capacity page must use the same synthetic observation.
        for source in snapshot?.providers ?? [] {
            let routable = ["claude", "codex"].contains(source.id)
            for row in source.rows {
                if routable && row.id.contains("/") { continue }
                let windows = (row.windows ?? []).filter { !routable || $0.label.split(whereSeparator: \.isWhitespace).count <= 1 }
                let tightest = windows.filter { $0.validPercent != nil }.max { $0.pct < $1.pct }
                let remaining = tightest?.validPercent.map { max(0, 100 - $0) }
                let state: String
                if row.error != nil || source.error != nil || windows.contains(where: { $0.needsRefresh(at: now) }) {
                    state = "stale"
                } else if remaining == 0 || windows.contains(where: { $0.limited == true }) {
                    state = "limited"
                } else if remaining == nil || windows.contains(where: { $0.pctUnknown == true }) {
                    state = "unknown"
                } else if row.orderBlocked == true {
                    state = routable ? "limited" : "held"
                } else if routable {
                    state = "ready"
                    report.Ready += 1
                } else { state = "measured" }
                let balance = row.bankedResets.map { "\($0.available) banked resets" } ?? row.detail
                let account = source.id + "/" + row.id
                let reset = Int64((tightest?.resetsAt?.timeIntervalSince1970 ?? 0) * 1000)
                let pace: Double? = state == "ready" && account == "codex/personal" ? 3 : nil
                let limit = pace.map { ms(Int(((remaining ?? 0) * 60 / $0).rounded())) } ?? 0
                report.Capacity.append(.init(
                    Account: account, Source: row.source ?? "preview", State: state,
                    Window: tightest?.label ?? "", Observed: Int64((row.observedAt?.timeIntervalSince1970 ?? 0) * 1000),
                    Reset: reset, Limit: limit < reset ? limit : 0, Remaining: remaining, Pace: pace, Balance: balance, Amount: row.amount, Windows: windows, RefreshInterval: source.refreshInterval))
            }
        }
        report.Live = [
            .init(
                Provider: "claude", Account: "personal", Session: Session.conversationKey("0f3c9d2e-5b7a-4c1e-9a8d-2b6f4e1c7a90"),
                State: "running", Started: ms(-120), Context: 24100, Window: 200000, Agents: 3, Rate: 37,
                PID: 41001, Tokens: 28500, LastTokenAt: ms(-3)),
            .init(
                Provider: "codex", Account: "personal", Session: Session.conversationKey("019a6f2b-8c3d-7e41-a5b6-c7d8e9f01234"),
                State: "waiting", Started: ms(-225), Context: 41600, Window: 200000, Agents: 0,
                PID: 41002, Tokens: 73400, LastTokenAt: ms(-40)),
            .init(Provider: "claude", Account: "work", Session: "", State: "pinned", Started: ms(-30),
                  Context: 0, Window: 0, Agents: 0, PID: 41003)
        ]
        report.Events = [
            .init(
                Provider: "codex", Account: "personal", Session: "a51be92f1", Reason: "limit", From: ms(-17), Until: 0),
            .init(
                Provider: "codex", Account: "work", Session: "a51be92f1", Reason: "start", From: ms(-89), Until: ms(-17)
            ),
        ]
        report.Health = [
            "T3 · 3 linked", "Claude · CLI found · 0 cached access issues", "codex/work · aims MCP entry present",
        ]
        report.Stats = .init(LastRecord: report.Total.Records > 0 ? ms(-4) : 0, Skipped: 0, Unavailable: 0, Duplicates: 15, UnmeasuredKiro: 1)
        report.Notes = ["Example data · changes stay in this preview."]
        return report
    }
}
