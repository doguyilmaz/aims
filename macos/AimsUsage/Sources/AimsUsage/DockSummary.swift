import Foundation
import UsageCore

/// The ring turns a banked reset or reminder yellow, then red, once less
/// than this many days are left.
struct DockResetThresholds: Equatable {
    static let days = 1...30
    static let standard = DockResetThresholds(yellowDays: 7, redDays: 3)
    let yellowDays: Int
    let redDays: Int

    /// Clamps both into `days` and keeps red at or below yellow.
    init(yellowDays: Int, redDays: Int) {
        self.yellowDays = min(max(yellowDays, Self.days.lowerBound), Self.days.upperBound)
        self.redDays = min(max(redDays, Self.days.lowerBound), self.yellowDays)
    }

    static func remembered(in defaults: UserDefaults) -> DockResetThresholds {
        DockResetThresholds(
            yellowDays: defaults.object(forKey: "edgeDockResetYellowDays") as? Int ?? standard.yellowDays,
            redDays: defaults.object(forKey: "edgeDockResetRedDays") as? Int ?? standard.redDays)
    }
}

/// The soonest banked reset, reminder or sign-in end the ring flags, and in
/// which colour. The thresholds are for resets; a sign-in has its own.
struct DockResetAlert: Equatable {
    let deadline: ResetDeadline
    let tone: BadgeTone

    init?(
        deadlines: [ResetDeadline], providerID: String, account: DockAccountFocus, now: Date,
        thresholds: DockResetThresholds
    ) {
        let flagged = deadlines.compactMap { deadline -> (deadline: ResetDeadline, tone: BadgeTone)? in
            guard deadline.providerID == providerID, deadline.date > now else { return nil }
            if case .account(let id) = account, deadline.rowID != id { return nil }
            let limits = deadline.kind == .signIn
                ? DockResetThresholds(yellowDays: LoginEnd.noticeDays, redDays: 1) : thresholds
            let left = deadline.date.timeIntervalSince(now)
            if left < Double(limits.redDays) * 86_400 { return (deadline, .critical) }
            return left < Double(limits.yellowDays) * 86_400 ? (deadline, .warning) : nil
        }
        guard let soonest = flagged.min(by: { $0.deadline.date < $1.deadline.date }) else { return nil }
        deadline = soonest.deadline
        tone = soonest.tone
    }

    func note(now: Date) -> String {
        let date = deadline.date.formatted(.dateTime.day().month(.abbreviated).hour().minute())
        let left = ResetPresentation.countdown(to: deadline.date, now: now).replacingOccurrences(of: "in ", with: "")
        return switch deadline.kind {
        case .banked: "\(deadline.title) · expires \(date) (\(left))"
        case .reminder: "\(deadline.title) · due \(date) (\(left))"
        case .signIn: "\(deadline.title) \(date) (\(left))"
        }
    }
}

struct DockSummary {
    private enum Reading {
        case current(Double)
        case blocked(Double?)
        case cached(Double, Date?)
        case unavailable(String)
    }

    private let reading: Reading
    private let focus: DockWindowFocus
    private let valueMode: DockValueMode
    private var selectionDescription: String
    let monogram: String?
    let isSplit: Bool
    let usedUp: [String]
    private let failure: String?
    let issue: UsageIssue?
    let resetAlert: DockResetAlert?
    let deadlineNote: String?
    struct Limit {
        let label: String
        let percent: Double
        let reset: Date?
    }
    private(set) var secondLimit: DockSecondLimit = .off
    private(set) var secondaryLimit: Limit?
    private(set) var secondaryExhausted = false
    private(set) var longOnly = false
    private(set) var amount: UsageAmount?
    private(set) var primaryLimit: Limit?
    private(set) var dualLimits: [Limit] = []

    func resetText(now: Date) -> String {
        guard let date = primaryLimit?.reset, date > now else { return "—" }
        return ResetPresentation.countdown(to: date, now: now).replacingOccurrences(of: "in ", with: "")
    }

    func readingLabel(dual: Bool, now: Date) -> String {
        func describe(_ limit: Limit) -> String {
            var text = "\(limit.label) \(Self.formatted(limit.percent)) \(valueMode.title.lowercased())"
            if let reset = limit.reset, reset > now {
                text += " · resets " + ResetPresentation.countdown(to: reset, now: now)
            }
            return text
        }
        if let secondaryLimit {
            let primary = longOnly ? nil : primaryLimit.map { describe($0) + (blocked ? " · Blocked" : "") }
            let secondary = describe(secondaryLimit) + (secondaryExhausted ? " · Used up" : "")
            return [primary, secondary].compactMap { $0 }.joined(separator: " · ")
        }
        if dual && !dualLimits.isEmpty { return dualLimits.map(describe).joined(separator: " · ") }
        if let primaryLimit { return describe(primaryLimit) }
        if blocked || displayPercent == nil { return value }
        return "\(value) \(valueMode.title.lowercased())"
    }

    init(
        provider: UsageProvider, now: Date, globalError: String? = nil,
        focus: DockWindowFocus = .automatic, valueMode: DockValueMode = .used, account: DockAccountFocus = .all,
        deadlines: [ResetDeadline] = [], resetThresholds: DockResetThresholds = .standard,
        ranked: (row: UsageRow, point: QuotaPoint)? = nil, secondLimit: DockSecondLimit = .off,
        splitMonogram: String? = nil
    ) {
        let rows = account.rows(in: provider)
        let readingRows = ranked.map { [$0.row] } ?? rows
        let rowIDs = Set(readingRows.map(\.id))
        let relevantDeadlines = account == .all && ranked == nil ? deadlines : deadlines.filter { rowIDs.contains($0.rowID) }
        resetAlert = DockResetAlert(
            deadlines: relevantDeadlines, providerID: provider.id, account: .all, now: now, thresholds: resetThresholds)
        deadlineNote = resetAlert.map { "\($0.deadline.rowID) · \($0.note(now: now))" }
        let showPair = focus == .automatic && secondLimit != .off
        let focus = ranked.map { DockWindowFocus.window($0.point.label) } ?? focus
        self.focus = focus
        self.valueMode = valueMode
        let accountTitle = ranked.map { ProviderStyle.accountName($0.row) } ?? account.title(in: provider)
        let showsBest = account == .all && ranked != nil && rows.count > 1
        isSplit = splitMonogram != nil
        monogram = splitMonogram ?? (showsBest ? accountTitle.first?.uppercased() : account.monogram(in: provider))
        if showsBest {
            let routed = provider.id == "claude" || provider.id == "codex"
            usedUp = rows.compactMap { row in
                guard !rowIDs.contains(row.id), !routed || !row.id.contains("/"), let windows = row.windows else { return nil }
                let state = ReadingState(row: row, provider: provider, now: now)
                let limits = windows.filter { !routed || $0.label.split(whereSeparator: \.isWhitespace).count <= 1 }
                let exhausted = limits.contains { window in
                    let reading = WindowReading(window: window, state: state, now: now)
                    return reading.blocked || (reading.warns && (reading.percent ?? 0) >= 100)
                }
                return exhausted ? ProviderStyle.accountName(row) : nil
            }
        } else {
            usedUp = []
        }
        if ranked != nil {
            selectionDescription = "\(showsBest ? "All · " : "")\(accountTitle) · \(focus.title)"
        } else {
            let scope = account == .all
                ? "\(valueMode.selectionDescription) across accounts"
                : "\(accountTitle) · \(valueMode.selectionDescription)"
            selectionDescription = "\(scope) · \(focus == .automatic ? "all windows" : focus.title)"
        }
        let providerFailure = provider.error.flatMap { $0.isEmpty ? nil : $0 }
        let worstRow = rows.filter { $0.issue != nil }
            .max { $0.issue! < $1.issue! }
        let rowIssue = worstRow?.issue
        issue = globalError != nil ? .failed : [provider.issue, rowIssue].compactMap { $0 }.max()
        failure = providerFailure ?? worstRow.map(Self.failure)
        if let globalError {
            reading = .unavailable(globalError)
            return
        }
        if case .account(let id) = account, rows.isEmpty {
            reading = .unavailable("Selected account \(id) is not reported. Choose an account or All in Dock options.")
            return
        }
        let readings = readingRows.enumerated().filter { _, row in
            row.observedAt.map { $0 <= now.addingTimeInterval(60) } ?? true
        }.flatMap { index, row in
            let state = ReadingState(row: row, provider: provider, now: now)
            // A window past its reset keeps no percentage, current or cached.
            return (row.windows ?? []).filter(focus.includes)
                .map { (index: index, row: row, window: WindowReading(window: $0, state: state, now: now)) }
                .filter { !$0.window.isReset }
        }
        let current = readings.map(\.window).filter(\.warns)
        let currentPercent = current.compactMap(\.percent).max()
        if showPair {
            let winner = readings.first { $0.window.blocked }
                ?? readings.first { $0.window.warns && currentPercent != nil && $0.window.percent == currentPercent }
                ?? readings.filter { $0.window.percent != nil }.max { ($0.window.percent ?? 0) < ($1.window.percent ?? 0) }
            if let winner, let pair = DockLimitPair(row: winner.row, state: winner.window.state, now: now) {
                self.secondLimit = secondLimit
                longOnly = pair.short == nil
                let main = pair.short ?? pair.long
                primaryLimit = main.limit(in: valueMode)
                secondaryLimit = pair.long.limit(in: valueMode)
                secondaryExhausted = pair.long.exhausted
                selectionDescription = ProviderStyle.accountName(winner.row)
                if winner.row.windows?.count == 1 && !winner.window.dimmed { amount = winner.row.amount }
                if main.blocked {
                    reading = .blocked(main.used)
                } else if let used = main.used {
                    reading = winner.window.dimmed ? .cached(used, winner.row.observedAt) : .current(used)
                } else {
                    reading = .unavailable("\(DockWindowFocus.window(main.label).title) usage has no current reading")
                }
                return
            }
        }
        if current.contains(where: \.blocked) {
            reading = .blocked(currentPercent)
        } else if let currentPercent {
            reading = .current(currentPercent)
            // A countdown must describe the very same window as the percentage.
            let matches = readings.filter { $0.window.warns && $0.window.percent == currentPercent }
            guard let item = matches.first, matches.allSatisfy({ $0.index == item.index }) else { return }
            let window = item.window.window
            let label = DockWindowFocus.normalized(window.label)
            let first = Limit(label: label, percent: valueMode.percent(fromUsed: currentPercent), reset: window.resetsAt)
            if matches.count == 1 {
                primaryLimit = first
                if item.row.windows?.count == 1 { amount = item.row.amount }
            }
            // Equal short and long readings form a pair but have no unique reset.
            let short = ["5h", "1d"]
            let long = ["7d", "month"]
            let pair = short.contains(label) ? long : long.contains(label) ? short : []
            guard matches.count <= 2 else { return }
            let tied = matches.count == 2 ? DockWindowFocus.normalized(matches[1].window.window.label) : nil
            for other in pair where tied == nil || tied == other {
                let candidates = (item.row.windows ?? []).filter { DockWindowFocus.normalized($0.label) == other }
                guard !candidates.isEmpty else { continue }
                guard candidates.count == 1, let next = candidates.first, next.limited != true,
                      let percent = next.periodPercent(at: now) else { continue }
                let second = Limit(label: other, percent: valueMode.percent(fromUsed: percent), reset: next.resetsAt)
                dualLimits = short.contains(label) ? [first, second] : [second, first]
                break
            }
        } else if let cached = readings.compactMap({ item -> (percent: Double, observedAt: Date?)? in
            guard let percent = item.window.percent else { return nil }
            return (percent, item.row.observedAt)
        }).max(by: { $0.percent < $1.percent }) {
            reading = .cached(cached.percent, cached.observedAt)
        } else if let failure {
            reading = .unavailable(failure)
        } else {
            let quota = focus == .automatic ? "Usage percentage" : focus.title + " usage"
            reading = .unavailable(
                "\(account == .all ? quota : accountTitle + " " + quota.lowercased()) not reported for an active window. Hover for all readings."
            )
        }
    }

    private static func failure(_ row: UsageRow) -> String {
        let name = ProviderStyle.accountName(row)
        return switch row.issue {
        case .signIn: "\(name) needs to sign in again"
        case .update: "\(name) needs a CLI update"
        case .unsupported: "\(name) does not report usage"
        case .failed, nil: "\(name): \(row.error ?? "refresh failed")"
        }
    }

    var percent: Double? {
        switch reading {
        case .current(let percent), .cached(let percent, _): percent
        case .blocked(let percent): percent
        case .unavailable: nil
        }
    }

    /// Not-reported usage is only worth a badge when there is no value to show.
    var badge: DockBadge? {
        if let issue, issue != .unsupported || percent == nil { return .issue(issue) }
        return isCached ? .cached : nil
    }

    var currentPercent: Double? { isCached ? nil : percent }
    var displayPercent: Double? { percent.map(valueMode.percent) }
    var blocked: Bool { if case .blocked = reading { true } else { false } }
    var isCached: Bool { if case .cached = reading { true } else { false } }

    var explanation: String {
        switch reading {
        case .cached(_, let date):
            "\(failure.map { $0 + " · " } ?? "")\(selectionDescription) · Last known usage · \(date.map { "reported \($0.formatted(date: .abbreviated, time: .shortened))" } ?? "observation time unavailable")"
        case .unavailable(let reason): reason
        case .current, .blocked:
            ([selectionDescription, "Current reading"] + usedUp.map { "\($0) used up" }).joined(separator: " · ")
        }
    }

    var previewLabel: String {
        if let issue, issue >= .update { return issue.label }
        switch reading {
        case .unavailable: return focus == .automatic || issue != nil ? "No reading" : "Limit not reported"
        case .blocked: return value
        case .current, .cached:
            let usage = "\(value) \(valueMode.title.lowercased())"
            return isCached ? "\(usage) · Cached" : usage
        }
    }

    var value: String {
        if blocked { return "Blocked" }
        return displayPercent.map(Self.formatted) ?? "—"
    }

    static func formatted(_ percent: Double) -> String {
        percent >= 1_000 ? "999+%" : String(format: "%.0f%%", percent)
    }
}
