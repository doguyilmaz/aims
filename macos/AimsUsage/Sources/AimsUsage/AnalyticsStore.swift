import Foundation
import Observation
import UserNotifications
import UsageCore

// These names mirror the versioned aims tokens JSON response.
nonisolated struct TokenReport: Decodable, Sendable {
    struct Metric: Decodable {
        var Name = ""
        var Tokens = 0, Input = 0, Read = 0, Write = 0, Output = 0, Reasoning = 0
        var Records = 0, Unpriced = 0, Agents = 0
        var APIUSD: Double?, Hit: Double?
        var MissingCache: Int?
        var KiroCredits: Double?
        var creditText: String? {
            guard let amount = KiroCredits, amount > 0 else { return nil }
            return amount < 0.001 ? "<" + 0.001.formatted() : amount.formatted(.number.precision(.fractionLength(0...3)))
        }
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
        var UnmeasuredKiro: Int?, UnverifiedAgy: Int?, Retained: Int?, RetainedPartial: Int?
        var retentionSummary: String? {
            guard let count = Retained, count > 0 else { return nil }
            let files = count == 1 ? "1 missing file" : "\(count.formatted()) missing files"
            let summary = "History kept from " + files
            guard let incomplete = RetainedPartial, incomplete > 0 else { return summary }
            return summary + " · \(incomplete.formatted()) partially imported"
        }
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
        var Balance: String?, Identity: String?, WindowSet: String?
        var Amount: UsageAmount?
        var Windows: [UsageWindow]?, RefreshInterval: Int?
        var balanceLabel: String? { Amount.map { $0.usedLabel(locale: .current) + " used" } ?? Balance }
    }
    struct Session: Decodable {
        var Provider: String, Account: String, Session: String, State: String
        var Started: Int64, Context: Int, Window: Int, Agents: Int
        var Rate: Double?
        var PID: Int?, Tokens: Int?, LastTokenAt: Int64?, Partial: Bool?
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
    var EventsOmitted: Int?, UnassignedTokens: Int?, UncertainPlans: [String]?
    var overviewActivity: String {
        let tokens = "\(Today.amount) tokens"
        guard Capacity.contains(where: { $0.Account.hasPrefix("claude/") || $0.Account.hasPrefix("codex/") }) else {
            return tokens
        }
        return tokens + " · \(Ready) ready"
    }
    var assignmentSummary: String? {
        guard Group == "account", let missing = UnassignedTokens, missing > 0 else { return nil }
        return "\(missing.formatted()) unassigned tokens included in the total."
    }
    var monthlyCoverage: String? {
        guard Month.Unpriced > 0 else { return nil }
        guard Month.APIUSD != nil else { return "No reliable prices this month. Budget alerts cannot be calculated." }
        return "* Priced \((Month.Records - Month.Unpriced).formatted()) of \(Month.Records.formatted()) records. Alerts use priced activity only."
    }
    var Dock: [String: [Int]]?
    var DockKiroCredits: [Double]?

    var prefersCredits: Bool {
        Total.creditText != nil && (Provider == "kiro" || (Provider.isEmpty && Total.Records == 0))
    }
    var measuredCreditDays: [Metric] { Days.filter { $0.creditText != nil } }
    var averageCreditText: String? {
        let count = measuredCreditDays.count
        guard let total = Total.KiroCredits, count > 0 else { return nil }
        return Metric(KiroCredits: total / Double(count)).creditText
    }
    var From = "", Through = "", Group = "", Provider = ""

    var emptyReason: String {
        if Provider == "agy" { return "No timed Antigravity responses found. Only verified local CLI records are counted." }
        if Provider == "kiro", (Stats?.UnmeasuredKiro ?? 0) > 0 {
            return "No measured turns in this period. Kiro left some local token counters empty."
        }
        return "No measured tokens for this selection."
    }

    static func decode(_ data: Data) throws -> Self {
        let v = try aimsDecoder().decode(Self.self, from: data)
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
    var preferTokens = false
    var capacityFilter = "" {
        didSet {
            if capacityFilter != oldValue { timelineLimit = 200 }
        }
    }
    private(set) var timelineLimit = 200

    func expandTimeline() {
        timelineLimit = min(10_000, timelineLimit + 200)
    }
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
    private var pendingCapacity = false
    private(set) var timelineProvider = ""
    private var pendingFocus: (id: String, period: Int?, preferTokens: Bool)?

    func focus(_ id: String, in model: UsageModel, period: Int? = nil, preferTokens: Bool = false) async {
        guard !busy else { pendingFocus = (id, period, preferTokens); return }
        if let period { days = period }
        provider = id
        await load(model, cached: true)
        if report?.Provider == id && error == nil { self.preferTokens = preferTokens }
    }
    private var preview = TokenReport.Preferences(
        Enabled: true, DailyTokens: 300000, MonthlyUSD: 75,
        Plans: [.init(Account: "claude/work", Monthly: 20, Extra: 5, Renewal: "2027-01-01")])

    func reset() {
        revision += 1
        pendingCapacity = false
        timelineProvider = ""
        pendingFocus = nil
        preferTokens = false
        capacityFilter = ""
        timelineLimit = 200
        busy = false
        report = nil
        measuredAt = nil
        lastVisibleAttempt = nil
        error = nil
        clearAlerts()
    }

    // Local scan only. The overview and settings share one throttle, even
    // after an error. An in-flight scan already covers a second request.
    private var lastVisibleAttempt: Date?
    func refreshVisible(_ model: UsageModel, now: Date = .now) async {
        guard !busy, !Task.isCancelled, !model.isDemo, model.fixtureURL == nil,
              report?.Settings.Enabled == true else { return }
        for stamp in [measuredAt, lastVisibleAttempt].compactMap({ $0 }) {
            let age = now.timeIntervalSince(stamp)
            if age >= 0 && age < 60 { return }
        }
        lastVisibleAttempt = now
        await load(model)
    }

    func periodicRefresh(_ model: UsageModel, now: Date = .now) async {
        guard !busy, !Task.isCancelled else { return }
        if model.isDemo || model.fixtureURL != nil {
            await load(model)
        } else if report?.Settings.Enabled == true {
            // A wake notification and an expired sleep can arrive in either
            // order. Share the same attempt and freshness checks.
            await refreshVisible(model, now: now)
        } else {
            let base = model.configHome.isEmpty
                ? FileManager.default.homeDirectoryForCurrentUser.appending(path: ".aims")
                : URL(filePath: model.configHome)
            if FileManager.default.fileExists(atPath: base.appending(path: "analytics/settings.json").path) {
                await load(model)
            }
        }
    }

    func monitor(_ model: UsageModel) async {
        while !Task.isCancelled {
            await periodicRefresh(model)
            do { try await Task.sleep(for: .seconds(300)) } catch { return }
        }
    }

    // A search result or Activity link can change the filter during a scan.
    // Coalesce navigation requests and use the current filter when the scan ends.
    func loadCapacity(_ model: UsageModel) async {
        guard !Task.isCancelled else { return }
        guard !busy else { pendingCapacity = true; return }
        pendingCapacity = false
        await load(model, cached: report != nil, health: true)
    }

    func load(_ model: UsageModel, _ args: [String] = [], cached: Bool = false, health: Bool = false) async {
        guard !busy else { return }
        busy = true
        let requestedTimeline = capacityFilter
        let tag = revision
        defer {
            if revision == tag {
                busy = false
                if let target = pendingFocus {
                    pendingFocus = nil
                    Task {
                        guard revision == tag else { return }
                        await focus(target.id, in: model, period: target.period, preferTokens: target.preferTokens)
                    }
                } else if pendingCapacity {
                    Task {
                        guard revision == tag, pendingCapacity else { return }
                        await loadCapacity(model)
                    }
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
                if capacityFilter != provider {
                    command += ["--event-provider", capacityFilter.isEmpty ? "all" : capacityFilter]
                }
                if timelineLimit > 200 { command += ["--event-limit", String(timelineLimit)] }
                if cached { command.append("--cached") }
                if health { command.append("--health") }
                let data = try await model.runAims(command)
                result = try await Task.detached(priority: .utility) { try TokenReport.decode(data) }.value
            }
            guard !Task.isCancelled, revision == tag else { return }
            timelineProvider = requestedTimeline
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
    private struct Depletion {
        let observed: Int64
        let windows: String
        let label: String
        let reset: Int64
        var firstPositive: Int64?
        var confirmed = false
    }
    private var limited: [String: Depletion] = [:]
    private var latest: [String: Int64] = [:]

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
            guard row.State == "limited" || row.State == "ready",
                  row.Observed >= latest[key, default: 0] else { continue }
            latest[key] = row.Observed
            // A narrower set can look healthy because the depleted pool disappeared.
            guard let windows = row.WindowSet, !windows.isEmpty else {
                limited.removeValue(forKey: key)
                continue
            }
            if row.State == "limited" {
                limited[key] = Depletion(observed: row.Observed, windows: windows, label: row.Window, reset: row.Reset)
                continue
            }
            guard var previous = limited[key], row.Observed > previous.observed else { continue }
            guard previous.windows == windows else {
                limited.removeValue(forKey: key)
                continue
            }
            let advanced = row.Window == previous.label && previous.reset > 0 &&
                row.Reset > previous.reset && row.Reset > row.Observed
            if row.Account.hasPrefix("codex/"), !previous.confirmed, !advanced {
                // A cached sample repeated twice is still one observation.
                if let first = previous.firstPositive {
                    guard row.Observed > first else { continue }
                } else {
                    previous.firstPositive = row.Observed
                    limited[key] = previous
                    continue
                }
            }
            previous.confirmed = true
            limited[key] = previous
            let message = "\(row.Account) has quota again"
            attempts[message] = key
            messages.insert(message)
        }
        return messages
    }
}
