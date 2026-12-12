import Foundation
import Observation
import UserNotifications

// These names mirror the versioned aims tokens JSON response.
nonisolated struct TokenReport: Decodable, Sendable {
    struct Metric: Decodable {
        var Name = ""
        var Tokens = 0, Input = 0, Read = 0, Write = 0, Output = 0, Reasoning = 0
        var Records = 0, Unpriced = 0, Agents = 0
        var APIUSD: Double?, Hit: Double?
        var MissingCache: Int?
        var amount: String { Records == 0 ? "—" : Tokens.formatted(.number.notation(.compactName)) }
        var hitText: String? { Hit.map { ($0 / 100).formatted(.percent.precision(.fractionLength(1))) } }
        var priceHint: String {
            guard APIUSD != nil else { return "No reliable price for these records. Model or cache details may be missing." }
            return "Estimated API equivalent in USD for \((Records - Unpriced).formatted()) of \(Records.formatted()) records. Actual charges depend on your plan."
        }
        var price: String {
            guard let v = APIUSD else { return "—" }
            return (v > 0 && v < 0.01 ? "<" + 0.01.formatted(.currency(code: "USD")) : v.formatted(.currency(code: "USD"))) + (Unpriced > 0 ? "*" : "")
        }
    }
    struct Quality: Decodable {
        var LastRecord: Int64
        var Skipped: Int, Unavailable: Int, Duplicates: Int
        var UnmeasuredKiro: Int?
        var partial: Bool { Skipped > 0 || Unavailable > 0 }
    }
    var Stats: Quality?
    struct Plan: Decodable {
        var Account = "", Monthly = 0.0, Extra = 0.0, Renewal = ""
        var valid: Bool {
            guard Account.wholeMatch(of: /(?:claude|codex|kiro|grok|agy|opencode)\/[a-zA-Z0-9](?:[a-zA-Z0-9._-]{0,38}[a-zA-Z0-9])?/) != nil,
                  Monthly >= 0, Extra >= 0, (Monthly + Extra).isFinite else { return false }
            if Renewal.isEmpty { return true }
            let style = Date.ISO8601FormatStyle().year().month().day()
            guard let parsed = try? style.parse(Renewal) else { return false }
            return style.format(parsed) == Renewal
        }
    }
    struct Preferences: Decodable {
        var Enabled = false, HideProjects = true, DailyTokens = 0, LongMinutes = 120, MonthlyUSD = 0.0
        var Plans: [Plan] = []
    }
    struct Window: Decodable {
        var Account: String, Source: String, State: String, Window: String
        var Observed: Int64, Reset: Int64, Limit: Int64
        var Remaining: Double?, Pace: Double?
        var Balance: String?, Identity: String?
    }
    struct Session: Decodable {
        var Provider: String, Account: String, Session: String, State: String
        var Started: Int64, Context: Int, Window: Int, Agents: Int
        var Rate: Double?
    }
    struct Event: Decodable {
        var Provider: String, Account: String, Session: String, Reason: String
        var From: Int64, Until: Int64
    }
    var Version = 1, Ready = 0
    var Settings = Preferences()
    var Total = Metric(), Today = Metric(), Month = Metric()
    var Groups: [Metric] = [], Days: [Metric] = []
    var Capacity: [Window] = [], Events: [Event] = [], Live: [Session] = []
    var Health: [String] = [], Alerts: [String] = [], Notes: [String] = [], Idle: [String] = []
    var Dock: [String: [Int]]?
    var From = "", Through = "", Group = "", Provider = ""

    var emptyReason: String {
        if Provider == "agy" { return "Antigravity reports quota only." }
        if Provider == "kiro", (Stats?.UnmeasuredKiro ?? 0) > 0 {
            return "No measured turns in this period. Kiro left some local token counters empty."
        }
        return "No measured tokens for this selection."
    }

    static func decode(_ data: Data) throws -> Self {
        let v = try JSONDecoder().decode(Self.self, from: data)
        guard v.Version == 1 else { throw CocoaError(.coderReadCorrupt) }
        return v
    }
}

@MainActor @Observable
final class AnalyticsStore {
    var report: TokenReport?
    var error: String?
    var measuredAt: Date?
    var busy = false
    var days = 30
    var group = "provider"
    var provider = ""
    var capacityFilter = ""
    var notify = UserDefaults.standard.bool(forKey: "analyticsAlerts")
    private var recovery = QuotaRecovery()
    private var sent = Set<String>()
    private(set) var notificationIssue: String?
    private var notificationRevision = 0

    private func clearAlerts() {
        notificationRevision += 1
        notificationIssue = nil
        sent.removeAll()
        recovery = QuotaRecovery()
    }
    private var revision = 0
    private var pendingProvider: String?

    func focus(_ id: String, in model: UsageModel) async {
        guard !busy else { pendingProvider = id; return }
        provider = id
        await load(model, cached: true)
    }
    private var preview = TokenReport.Preferences(
        Enabled: true, DailyTokens: 300000, MonthlyUSD: 75,
        Plans: [.init(Account: "claude/work", Monthly: 20, Extra: 5, Renewal: "2027-01-01")])

    func reset() {
        revision += 1
        pendingProvider = nil
        capacityFilter = ""
        busy = false
        report = nil
        measuredAt = nil
        error = nil
        clearAlerts()
    }

    func monitor(_ model: UsageModel) async {
        while !Task.isCancelled {
            let base =
                model.configHome.isEmpty
                ? FileManager.default.homeDirectoryForCurrentUser.appending(path: ".aims")
                : URL(filePath: model.configHome)
            if !busy
                && (model.isDemo || model.fixtureURL != nil || report?.Settings.Enabled == true
                    || FileManager.default.fileExists(atPath: base.appending(path: "analytics/settings.json").path))
            {
                await load(model)
            }
            do { try await Task.sleep(for: .seconds(300)) } catch { return }
        }
    }

    func load(_ model: UsageModel, _ args: [String] = [], cached: Bool = false, health: Bool = false) async {
        guard !busy else { return }
        busy = true
        let tag = revision
        defer {
            if revision == tag {
                busy = false
                if let id = pendingProvider {
                    pendingProvider = nil
                    Task { if revision == tag { await focus(id, in: model) } }
                }
            }
        }
        let sample = model.fixtureURL != nil || model.isDemo
        do {
            let result: TokenReport
            let interval = days == 0 ? Calendar.current.component(.day, from: Date.now) : days
            if sample {
                simulate(args)
                result = TokenReport.sample(days: interval, group: group, provider: provider, preferences: preview, snapshot: model.snapshot)
            } else {
                var command = ["tokens"] + args + ["--json", "--days", String(interval), "--group", group]
                if !provider.isEmpty { command += ["--provider", provider] }
                if cached { command.append("--cached") }
                if health { command.append("--health") }
                let data = try await model.runAims(command)
                result = try await Task.detached(priority: .utility) { try TokenReport.decode(data) }.value
            }
            guard !Task.isCancelled, revision == tag else { return }
            report = result
            if !cached { measuredAt = .now }
            error = nil
            if !sample && notify && result.Settings.Enabled && !cached { await alert(result) }
            if !result.Settings.Enabled {
                clearAlerts()
            }
        } catch is CancellationError {
        } catch {
            if revision == tag {
                if let previous = report, previous.Settings.Enabled {
                    provider = previous.Provider
                    group = previous.Group
                    if previous.Days.count != (days == 0 ? Calendar.current.component(.day, from: Date.now) : days) {
                        days = previous.Days.count
                    }
                }
                self.error =
                    "Couldn’t read the local report. Check the CLI and data folder under Terminal. Any previous reading is retained."
            }
        }
    }

    func notifications(_ enabled: Bool) async {
        clearAlerts()
        let generation = notificationRevision
        if enabled {
            let granted =
                (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])) == true
            guard generation == notificationRevision else { return }
            notify = granted
        } else {
            notify = false
        }
        UserDefaults.standard.set(notify, forKey: "analyticsAlerts")
        if enabled && !notify { notificationIssue = "Allow notifications for Aims in System Settings." }
    }

    func alert(_ report: TokenReport, deliver: @MainActor (String) async throws -> Void = { message in
        let body = UNMutableNotificationContent()
        body.title = "Aims · Usage"
        body.body = message
        try await UNUserNotificationCenter.current().add(
            UNNotificationRequest(identifier: UUID().uuidString, content: body, trigger: nil))
    }) async {
        let generation = notificationRevision
        let alerts = Set(report.Alerts)
        sent.formIntersection(alerts)
        let restored = recovery.pending(report.Capacity)
        notificationIssue = nil
        for message in alerts.subtracting(sent).union(restored).sorted() {
            guard !Task.isCancelled else { break }
            do {
                try await deliver(message)
                guard generation == notificationRevision else { return }
                if alerts.contains(message) { sent.insert(message) }
                recovery.confirm(message)
            } catch {
                guard generation == notificationRevision else { return }
                notificationIssue = "Couldn’t schedule all notifications. Check System Settings. Active alerts will retry on the next scan."
            }
        }
    }

    private func simulate(_ args: [String]) {
        func value(_ flag: String) -> String {
            guard let i = args.firstIndex(of: flag), i + 1 < args.count else { return "" }
            return args[i + 1]
        }
        switch args.first {
        case "enable": preview.Enabled = true
        case "disable", "clear": preview.Enabled = false
        case "settings":
            if let value = Int(value("--daily")) { preview.DailyTokens = value }
            if let value = Double(value("--monthly")) { preview.MonthlyUSD = value }
            if let value = Int(value("--long")) { preview.LongMinutes = value }
            if args.contains("--hide-projects=false") { preview.HideProjects = false }
            if args.contains("--hide-projects=true") { preview.HideProjects = true }
        case "plan":
            let name = value("--account")
            preview.Plans.removeAll { $0.Account == name }
            if !args.contains("--remove") {
                preview.Plans.append(
                    .init(
                        Account: name, Monthly: Double(value("--fee")) ?? 0,
                        Extra: Double(value("--extra")) ?? 0, Renewal: value("--renewal")))
            }
        default: break
        }
    }
}

nonisolated struct QuotaRecovery {
    private var limited: [String: Int64] = [:]

    private var attempts: [String: String] = [:]

    mutating func update(_ rows: [TokenReport.Window]) -> Set<String> {
        let result = pending(rows)
        for message in result { confirm(message) }
        return result
    }

    mutating func confirm(_ message: String) {
        if let key = attempts.removeValue(forKey: message) { limited.removeValue(forKey: key) }
    }

    mutating func pending(_ rows: [TokenReport.Window]) -> Set<String> {
        attempts.removeAll()
        var messages = Set<String>()
        for row in rows {
            guard let id = row.Identity, !id.isEmpty, row.Observed > 0 else { continue }
            let key = row.Account + "/" + id
            if row.State == "limited" { limited[key] = max(limited[key] ?? 0, row.Observed) }
            if row.State == "ready", let last = limited[key], row.Observed > last {
                let message = "\(row.Account) has quota again"
                attempts[message] = key
                messages.insert(message)
            }
        }
        return messages
    }
}
