import Foundation

/// How far an account's reading can be trusted. Only a current reading may
/// warn: a stale or failed one keeps its last value, dimmed, and never counts
/// as a limit.
public enum ReadingState: Equatable, Sendable {
    case current
    /// Older than `staleAfter`, or stamped in the future.
    case stale(observedAt: Date?)
    /// The last read failed; the value shown is the last good one.
    case failed(lastGood: Date?)
    case rateLimited(lastGood: Date?)

    /// A fixed 45 minutes rather than a multiple of the refresh interval: it is
    /// more than twice the longest adaptive interval (10 min idle, also the
    /// back-off cap) plus Antigravity's own 15 minute cap, so a reading turns
    /// stale only once two scheduled refreshes missed it, and readings do not
    /// flip between stale and current as the interval adapts.
    public static let staleAfter: TimeInterval = 45 * 60

    /// `refreshFailed` is a failed app-wide read, which leaves every row at its last good value.
    public init(row: UsageRow, provider: UsageProvider? = nil, refreshFailed: Bool = false, now: Date) {
        if refreshFailed || row.actionableError?.isEmpty == false || provider?.error?.isEmpty == false {
            self = .failed(lastGood: row.observedAt)
        } else if row.isRateLimited {
            if let observedAt = row.observedAt, observedAt <= now.addingTimeInterval(60),
                now.timeIntervalSince(observedAt) < 30 * 60
            {
                self = .current
            } else {
                self = .rateLimited(lastGood: row.observedAt)
            }
        } else if row.isStale(at: now) {
            self = .stale(observedAt: row.observedAt)
        } else {
            self = .current
        }
    }

    public var isCurrent: Bool { self == .current }

    /// "Stale · 52m" or "Couldn't read · 3h": what the dimmed value is and how old it is.
    public func note(now: Date) -> String? {
        switch self {
        case .current: nil
        case .stale(let date): "Stale" + (date.map { " · " + Self.age(since: $0, now: now) } ?? "")
        case .failed(let date): "Couldn't read" + (date.map { " · " + Self.age(since: $0, now: now) } ?? "")
        case .rateLimited(let date):
            "Couldn't refresh" + (date.map { " — showing reading from " + Self.timeAgo(since: $0, now: now) } ?? "")
        }
    }

    /// The full sentence for a tooltip or VoiceOver.
    public var detail: String? {
        func time(_ date: Date?) -> String {
            date.map { $0.formatted(date: .abbreviated, time: .shortened) } ?? "an unknown time"
        }
        return switch self {
        case .current: nil
        case .stale(let date): "Stale reading from \(time(date)); no limit warning until a new reading arrives"
        case .failed(let date): "Couldn't read usage; showing the last good reading from \(time(date))"
        case .rateLimited(let date): date.map { "Couldn't refresh usage. Showing the reading from \(time($0))." }
        }
    }

    public static func timeAgo(since date: Date, now: Date) -> String {
        let minutes = max(0, Int(now.timeIntervalSince(date) / 60))
        if minutes < 1 { return "just now" }
        if minutes < 60 { return "\(minutes) min ago" }
        if minutes < 48 * 60 { return "\(minutes / 60) hr ago" }
        return "\(minutes / 1_440) days ago"
    }

    static func age(since date: Date, now: Date) -> String {
        let minutes = max(0, Int(now.timeIntervalSince(date) / 60))
        if minutes < 1 { return "now" }
        if minutes < 60 { return "\(minutes)m" }
        if minutes < 48 * 60 { return "\(minutes / 60)h" }
        return "\(minutes / 1_440)d"
    }
}

/// One window as the app may show it. Every limit warning (colour, "Blocked",
/// the menu-bar and Edge Dock percentages) goes through here, so a stale,
/// failed or past-reset reading never warns.
public struct WindowReading: Sendable {
    public let window: UsageWindow
    public let state: ReadingState
    /// The reset has passed, so the old percentage belongs to the previous period.
    public let isReset: Bool

    public init(window: UsageWindow, state: ReadingState, now: Date) {
        self.window = window
        self.state = state
        isReset = window.needsRefresh(at: now)
    }

    /// The value to show: the last good one when stale or failed, none after the reset.
    public var percent: Double? { isReset ? nil : window.validPercent }
    public var warns: Bool { state.isCurrent && !isReset }
    public var dimmed: Bool { !warns }
    public var blocked: Bool { warns && window.limited == true }

    public var level: UsageLevel {
        guard warns else { return .normal }
        if window.limited == true || (percent ?? 0) >= UsageLevel.threshold { return .critical }
        return (percent ?? 0) >= UsageLevel.threshold - 10 ? .near : .normal
    }
}

extension UsageRow {
    /// Stale when older than `ReadingState.staleAfter`, unstamped, or stamped in the future.
    public func isStale(at now: Date) -> Bool {
        guard let observedAt else { return true }
        return now.timeIntervalSince(observedAt) > ReadingState.staleAfter || observedAt > now.addingTimeInterval(60)
    }
}
