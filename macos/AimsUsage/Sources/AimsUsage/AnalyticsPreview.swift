import Foundation

extension TokenReport {
    @MainActor static func sample(days: Int, group: String, provider: String, preferences: Preferences) -> Self {
        var report = Self()
        report.Settings = preferences
        guard preferences.Enabled else { return report }
        report.Group = group
        report.Provider = provider
        let now = Date.now
        let calendar = Calendar.current
        func date(_ ago: Int) -> String {
            let d = calendar.date(byAdding: .day, value: -ago, to: now) ?? now
            let c = calendar.dateComponents([.year, .month, .day], from: d)
            return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
        }
        func ms(_ minutes: Int) -> Int64 {
            Int64(now.addingTimeInterval(Double(minutes * 60)).timeIntervalSince1970 * 1000)
        }
        func metric(_ label: String, _ n: Int) -> Metric {
            guard n > 0 else { return Metric(Name: label) }
            let input = n / 5
            let read = n / 2
            let write = n / 10
            return Metric(
                Name: label, Tokens: n, Input: input, Read: read, Write: write,
                Output: n - input - read - write, Reasoning: n / 20, Records: max(1, n / 1200), Agents: n / 17000,
                APIUSD: Double(n) * 0.0000045, Hit: Double(read) * 100 / Double(input + read + write))
        }
        let ids = ["claude", "codex", "grok", "kiro", "opencode"]
        var totals = [String: Int]()
        report.Dock = [:]
        var month = 0
        for ago in (0..<max(days, 31)).reversed() {
            var total = 0
            var all = 0
            for (idx, id) in ids.enumerated() {
                let n = (ago * 17 + idx * 31 + 6) % 23 * 6200 / (idx + 1)
                if ago < 14 { report.Dock?[id, default: []].append(n) }
                all += n
                guard ago < days && (provider.isEmpty || provider == id) else { continue }
                let name: String
                switch group {
                case "model":
                    name =
                        ["claude/claude-sonnet-4-6", "codex/gpt-5.4", "grok/grok", "kiro/Unknown", "opencode/Unknown"][
                            idx]
                case "account": name = ["claude/work", "codex/personal", "Unassigned", "Unassigned", "Unassigned"][idx]
                case "session": name = id + "/a51be92f" + String(idx)
                case "project":
                    name = preferences.HideProjects ? "Hidden or unknown" : ["aims", "studio", "mobile"][idx % 3]
                default: name = id
                }
                totals[name, default: 0] += n
                total += n
            }
            if ago < days { report.Days.append(metric(date(ago), total)) }
            if ago == 0 { report.Today = metric("", all) }
            if ago < calendar.component(.day, from: now) { month += all }
        }
        report.Month = metric("", month)
        report.Groups = totals.map { metric($0.key, $0.value) }.sorted { $0.Tokens > $1.Tokens }
        report.Total = metric("", totals.values.reduce(0, +))
        report.From = date(days - 1)
        report.Through = date(0)
        if preferences.DailyTokens > 0 && report.Today.Tokens >= preferences.DailyTokens {
            report.Alerts.append("Daily token budget reached")
        }
        if preferences.MonthlyUSD > 0 && (report.Month.APIUSD ?? 0) >= preferences.MonthlyUSD {
            report.Alerts.append("Monthly API equivalent reached")
        }
        report.Ready = 2
        report.Capacity = [
            .init(
                Account: "claude/work", Source: "statusline", State: "ready", Window: "5h", Observed: ms(-2),
                Reset: ms(125), Limit: 0, Remaining: 64, Pace: 9),
            .init(
                Account: "codex/personal", Source: "app-server", State: "ready", Window: "7d", Observed: ms(-1),
                Reset: ms(4000), Limit: ms(820), Remaining: 41, Pace: 3),
            .init(
                Account: "codex/work", Source: "app-server", State: "limited", Window: "5h", Observed: ms(-2),
                Reset: ms(24), Limit: 0, Remaining: 0),
        ]
        report.Live = [
            .init(
                Provider: "codex", Account: "personal", Session: "s1", State: "running", Started: ms(-17),
                Context: 41600, Window: 200000, Agents: 3, Rate: 37)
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
        report.Stats = .init(LastRecord: report.Total.Records > 0 ? ms(-4) : 0, Skipped: 0, Unavailable: 0, Duplicates: 15)
        report.Notes = ["Example data · changes stay in this preview."]
        return report
    }
}
