import Foundation
import UsageCore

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
    private let account: DockAccountFocus
    private let accountTitle: String
    private let failure: String?
    let issue: UsageIssue?
    /// The nearest reset to act on within a week, for the focused account.
    let deadline: ResetDeadline?
    let deadlineNote: String?

    init(
        provider: UsageProvider, now: Date, globalError: String? = nil,
        focus: DockWindowFocus = .automatic, valueMode: DockValueMode = .used, account: DockAccountFocus = .all,
        deadlines: [ResetDeadline] = []
    ) {
        deadline = deadlines.first { deadline in
            guard deadline.providerID == provider.id, deadline.date > now,
                deadline.date <= now.addingTimeInterval(7 * 86_400)
            else { return false }
            if case .account(let id) = account { return deadline.rowID == id }
            return true
        }
        deadlineNote = deadline.map { deadline in
            let left = ResetReminderNotifier.timeLeft(until: deadline.date, from: now)
            return deadline.banked
                ? "\(deadline.title) (\(deadline.rowID)) expires \(left)"
                : "\(deadline.title) (\(deadline.rowID)) \(left)"
        }
        self.focus = focus
        self.valueMode = valueMode
        self.account = account
        accountTitle = account.title(in: provider)
        let providerFailure = provider.error.flatMap { $0.isEmpty ? nil : $0 }
        let worstRow = provider.rows.filter { account.includes($0) && $0.issue != nil }
            .max { $0.issue! < $1.issue! }
        let rowIssue = worstRow?.issue
        issue = globalError != nil ? .failed : [provider.issue, rowIssue].compactMap { $0 }.max()
        failure = providerFailure ?? worstRow.map(Self.failure)
        if let globalError {
            reading = .unavailable(globalError)
            return
        }
        if case .account(let id) = account, !provider.rows.contains(where: { $0.id == id }) {
            reading = .unavailable("Selected account \(id) is not reported. Choose an account or All in Dock options.")
            return
        }
        let readings = provider.rows.filter { row in
            account.includes(row)
                && (row.observedAt.map { $0 <= now.addingTimeInterval(60) } ?? true)
        }.flatMap { row in
            let state = ReadingState(row: row, provider: provider, now: now)
            // A window past its reset keeps no percentage, current or cached.
            return (row.windows ?? []).filter(focus.includes)
                .map { (row: row, window: WindowReading(window: $0, state: state, now: now)) }
                .filter { !$0.window.isReset }
        }
        let current = readings.map(\.window).filter(\.warns)
        let currentPercent = current.compactMap(\.percent).max()
        if current.contains(where: \.blocked) {
            reading = .blocked(currentPercent)
        } else if let currentPercent {
            reading = .current(currentPercent)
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
        case .current, .blocked: "\(selectionDescription) · Current reading"
        }
    }

    var value: String {
        if blocked { return "Blocked" }
        return displayPercent.map { $0 >= 1_000 ? "999+%" : String(format: "%.0f%%", $0) } ?? "—"
    }

    private var selectionDescription: String {
        let scope =
            account == .all
            ? "\(valueMode.selectionDescription) across accounts"
            : "\(accountTitle) · \(valueMode.selectionDescription)"
        return "\(scope) · \(focus == .automatic ? "all windows" : focus.title)"
    }
}
