import Foundation

/// Remembers when each account's usage last rose. The snapshot has no "last
/// used" time and every refresh restamps `observedAt`, so a rising percentage
/// between two reads, cached or live, is the activity signal.
public struct UsageActivity: Sendable {
    private var percents: [String: Double] = [:]
    private(set) var lastRise: [String: Date] = [:]
    private(set) var watchingSince: Date?

    public init() {}

    public mutating func observe(_ snapshot: UsageSnapshot, at now: Date) {
        if watchingSince == nil { watchingSince = now }
        for provider in snapshot.providers {
            for row in provider.rows {
                let account = "\(provider.id)/\(row.id)"
                for window in row.windows ?? [] {
                    guard let percent = window.validPercent else { continue }
                    let key = "\(account)/\(window.id ?? window.label)"
                    // A drop is a reset, not use.
                    if let previous = percents[key], percent > previous { lastRise[account] = now }
                    percents[key] = percent
                }
            }
        }
    }

    func active(_ account: String, within seconds: TimeInterval, now: Date) -> Bool {
        lastRise[account].map { now.timeIntervalSince($0) <= seconds } ?? false
    }
}

/// How long to wait between automatic provider refreshes.
public enum RefreshPolicy {
    public enum Cadence: Int, CaseIterable, Sendable {
        case adaptive = 0
        case oneMinute = 1
        case twoMinutes = 2
        case fiveMinutes = 5
        case fifteenMinutes = 15
        case thirtyMinutes = 30

        public var title: String { self == .adaptive ? "Adaptive" : "Every \(rawValue) min" }
    }

    /// An account in use and close to its limit.
    public static let active: Duration = .seconds(60)
    /// An account in use.
    public static let inUse: Duration = .seconds(120)
    public static let standard: Duration = .seconds(300)
    /// Nothing used for half an hour; also the back-off cap.
    public static let idle: Duration = .seconds(600)

    static let activeWindow: TimeInterval = 15 * 60
    static let idleAfter: TimeInterval = 30 * 60
    /// Near = within 15 points of the failover threshold.
    static let nearMargin: Double = 15

    /// Failed bulk commands double the delay, up to 10 minutes in adaptive mode or an hour in fixed mode.
    public static func interval(
        snapshot: UsageSnapshot?, activity: UsageActivity, now: Date, failures: Int = 0, cadence: Cadence = .adaptive
    ) -> Duration {
        let base =
            cadence == .adaptive
            ? baseInterval(snapshot: snapshot, activity: activity, now: now)
            : Duration.seconds(cadence.rawValue * 60)
        guard failures > 0 else { return base }
        return min(base * (1 << min(failures, 4)), cadence == .adaptive ? idle : .seconds(3_600))
    }

    private static func baseInterval(snapshot: UsageSnapshot?, activity: UsageActivity, now: Date) -> Duration {
        guard let snapshot else { return standard }
        let accounts = snapshot.providers.flatMap { provider in
            provider.rows.map { (key: "\(provider.id)/\($0.id)", row: $0) }
        }
        let used = accounts.filter { activity.active($0.key, within: activeWindow, now: now) }
        let hot = used.contains { account in
            (account.row.windows ?? []).contains { window in
                guard !window.needsRefresh(at: now) else { return false }
                return window.limited == true
                    || (window.validPercent ?? 0) >= UsageLevel.threshold - nearMargin
            }
        }
        if hot { return active }
        if !used.isEmpty { return inUse }
        // Idle needs half an hour of watching: right after launch nothing has risen yet, which says nothing.
        guard let since = activity.watchingSince, now.timeIntervalSince(since) >= idleAfter,
            !accounts.contains(where: { activity.active($0.key, within: idleAfter, now: now) })
        else { return standard }
        return idle
    }
}
