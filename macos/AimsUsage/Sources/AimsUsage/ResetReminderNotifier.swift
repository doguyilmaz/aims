import Foundation
import UsageCore
import UserNotifications

/// Schedules macOS notifications ahead of banked-reset expiries and personal
/// reset reminders, and sends a due one once.
@MainActor
final class ResetReminderNotifier: NSObject, UNUserNotificationCenterDelegate {
    private static let prefix = "aims.reset."
    private static let sentKey = "sentResetReminders"
    private let center = UNUserNotificationCenter.current()
    private var scheduled: [String: Date] = [:]

    func start() { center.delegate = self }

    func update(_ snapshot: UsageSnapshot?, providerTitles: [String: String], now: Date = .now) {
        guard let snapshot else { return }
        let plan = ResetReminderPlan.make(snapshot.resetDeadlines, now: now)
        let wanted = Dictionary(
            plan.upcoming.map { (Self.prefix + $0.id, $0.fireDate) }, uniquingKeysWith: { a, _ in a })
        let sent = Set(UserDefaults.standard.stringArray(forKey: Self.sentKey) ?? [])
        let due = plan.due.filter { !sent.contains($0.id) }
        guard wanted != scheduled || !due.isEmpty else { return }
        scheduled = wanted
        Task {
            guard (try? await center.requestAuthorization(options: [.alert, .sound])) == true else { return }
            let stale = await center.pendingNotificationRequests().map(\.identifier)
                .filter { $0.hasPrefix(Self.prefix) && wanted[$0] == nil }
            center.removePendingNotificationRequests(withIdentifiers: stale)
            for reminder in plan.upcoming {
                let date = Calendar.current.dateComponents(
                    [.year, .month, .day, .hour, .minute, .second], from: reminder.fireDate)
                try? await center.add(
                    request(
                        reminder, titles: providerTitles, from: reminder.fireDate,
                        trigger: UNCalendarNotificationTrigger(dateMatching: date, repeats: false)))
            }
            for reminder in due {
                try? await center.add(request(reminder, titles: providerTitles, from: now, trigger: nil))
            }
            // macOS delivers a scheduled reminder itself; once its time passes it must not be sent again as due.
            let current = Set(plan.due.map(\.id) + plan.upcoming.map(\.id))
            let handled = sent.intersection(current).union(due.map(\.id)).union(plan.upcoming.map(\.id))
            UserDefaults.standard.set(Array(handled), forKey: Self.sentKey)
        }
    }

    private func request(
        _ reminder: ResetReminder, titles: [String: String], from sendDate: Date, trigger: UNNotificationTrigger?
    ) -> UNNotificationRequest {
        let deadline = reminder.deadline
        let provider = titles[deadline.providerID] ?? deadline.providerID
        let left = Self.timeLeft(until: deadline.date, from: sendDate)
        let content = UNMutableNotificationContent()
        content.title = deadline.banked ? "\(provider) banked reset expires \(left)" : "\(deadline.title) \(left)"
        content.body =
            deadline.banked
            ? "\(deadline.rowID) · \(deadline.title) expires \(deadline.date.formatted(date: .abbreviated, time: .shortened)). Use it before then or it is lost."
            : "\(provider) · \(deadline.rowID) · \(deadline.date.formatted(date: .abbreviated, time: .shortened))"
        content.sound = .default
        return UNNotificationRequest(identifier: Self.prefix + reminder.id, content: content, trigger: trigger)
    }

    static func timeLeft(until date: Date, from now: Date) -> String {
        let days = Int((date.timeIntervalSince(now) / 86_400).rounded())
        return days <= 0 ? "today" : days == 1 ? "in 1 day" : "in \(days) days"
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        [.banner, .sound]
    }
}
