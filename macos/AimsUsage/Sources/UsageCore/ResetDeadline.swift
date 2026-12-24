import Foundation

/// A date by which the user should act: a banked reset that is lost unless
/// used before it expires, a personal reset reminder, or a sign-in that ends.
public struct ResetDeadline: Equatable, Sendable {
    public enum Kind: Equatable, Sendable {
        case banked, reminder, signIn

        /// How many days ahead a notification goes out.
        public var noticeDays: [Int] { self == .signIn ? [LoginEnd.noticeDays, 1] : [7, 3, 1] }
    }

    public let id: String
    public let providerID: String
    public let rowID: String
    public let title: String
    public let date: Date
    public let kind: Kind
}

/// A sign-in that can't be renewed on its own is worth a word this long before
/// it ends, as in aims status.
public enum LoginEnd {
    public static let noticeDays = 3

    public static func isSoon(_ end: Date?, now: Date) -> Bool {
        guard let end else { return false }
        return end > now && end.timeIntervalSince(now) < Double(noticeDays) * 86_400
    }
}

/// One notification for a deadline, sent a number of days ahead of it.
public struct ResetReminder: Equatable, Sendable {
    public let deadline: ResetDeadline
    public let daysAhead: Int
    public let fireDate: Date

    public var id: String { "\(deadline.id)#\(daysAhead)d" }
}

extension UsageSnapshot {
    public var resetDeadlines: [ResetDeadline] {
        var deadlines: [ResetDeadline] = []
        for provider in providers {
            for row in provider.rows {
                for credit in row.bankedResets?.credits ?? [] {
                    guard credit.status == "available", let expiry = credit.expiresAt else { continue }
                    deadlines.append(
                        ResetDeadline(
                            id: "banked:\(provider.id)/\(row.id)/\(credit.id)", providerID: provider.id,
                            rowID: row.id, title: credit.title ?? "Banked reset", date: expiry, kind: .banked))
                }
                if let end = row.loginEndsAt {
                    deadlines.append(
                        ResetDeadline(
                            id: "login:\(provider.id)/\(row.id)", providerID: provider.id, rowID: row.id,
                            title: "Sign-in ends", date: end, kind: .signIn))
                }
            }
        }
        for reminder in customResets ?? [] {
            deadlines.append(
                ResetDeadline(
                    id: "custom:\(reminder.id)", providerID: reminder.provider, rowID: reminder.row,
                    title: reminder.label, date: reminder.at, kind: .reminder))
        }
        return deadlines.sorted { $0.date < $1.date }
    }
}

public enum ResetReminderPlan {
    /// Reminders still ahead, and those whose time has come. Of the
    /// reminders already due for a deadline only the latest is kept, so data
    /// that arrives late sends one notification, not three.
    public static func make(_ deadlines: [ResetDeadline], now: Date) -> (
        upcoming: [ResetReminder], due: [ResetReminder]
    ) {
        var upcoming: [ResetReminder] = []
        var due: [ResetReminder] = []
        for deadline in deadlines where deadline.date > now {
            var latestDue: ResetReminder?
            for days in deadline.kind.noticeDays {
                let reminder = ResetReminder(
                    deadline: deadline, daysAhead: days,
                    fireDate: deadline.date.addingTimeInterval(-Double(days) * 86_400))
                if reminder.fireDate > now {
                    upcoming.append(reminder)
                } else {
                    latestDue = reminder
                }
            }
            if let latestDue { due.append(latestDue) }
        }
        return (upcoming, due)
    }
}
