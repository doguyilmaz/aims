import Foundation
import UsageCore
import UserNotifications

/// Schedules macOS notifications ahead of banked-reset expiries, personal
/// reset reminders and sign-in ends, and sends a due one once.
@MainActor
final class ResetReminderNotifier: NSObject, UNUserNotificationCenterDelegate {
    private static let prefix = "aims.reset."
    private static let sentKey = "sentResetReminders"
    private let center = UNUserNotificationCenter.current()
    private let delivery = ResetDelivery()
    private var queued: (UsageSnapshot, [String: String], Date)?
    private var updating = false

    func start() { center.delegate = self }

    func update(_ snapshot: UsageSnapshot?, providerTitles: [String: String], now: Date = .now) {
        guard let snapshot else { return }
        queued = (snapshot, providerTitles, now)
        guard !updating else { return }
        updating = true
        Task {
            defer { updating = false }
            while let (snapshot, titles, time) = queued {
                queued = nil
                let sent = Set(UserDefaults.standard.stringArray(forKey: Self.sentKey) ?? [])
                let handled = await delivery.reconcile(
                    snapshot.resetDeadlines, now: time, sent: sent,
                    authorize: { (try? await self.center.requestAuthorization(options: [.alert, .sound])) == true },
                    removeStale: { wanted in
                        let stale = await self.center.pendingNotificationRequests().map(\.identifier)
                            .filter { $0.hasPrefix(Self.prefix) && !wanted.contains(String($0.dropFirst(Self.prefix.count))) }
                        if !stale.isEmpty { self.center.removePendingNotificationRequests(withIdentifiers: stale) }
                    },
                    enqueue: { reminder, upcoming in
                        let trigger: UNNotificationTrigger?
                        if upcoming {
                            let date = Calendar.current.dateComponents(
                                [.year, .month, .day, .hour, .minute, .second], from: reminder.fireDate)
                            trigger = UNCalendarNotificationTrigger(dateMatching: date, repeats: false)
                        } else { trigger = nil }
                        try await self.center.add(self.request(
                            reminder, titles: titles, from: upcoming ? reminder.fireDate : time, trigger: trigger))
                    })
                if handled != sent {
                    UserDefaults.standard.set(Array(handled), forKey: Self.sentKey)
                }
            }
        }
    }

    private func request(
        _ reminder: ResetReminder, titles: [String: String], from sendDate: Date, trigger: UNNotificationTrigger?
    ) -> UNNotificationRequest {
        let deadline = reminder.deadline
        let text = Self.text(
            deadline, provider: titles[deadline.providerID] ?? deadline.providerID,
            left: Self.timeLeft(until: deadline.date, from: sendDate))
        let content = UNMutableNotificationContent()
        content.title = text.title
        content.body = text.body
        content.sound = .default
        return UNNotificationRequest(identifier: Self.prefix + reminder.id, content: content, trigger: trigger)
    }

    static func text(_ deadline: ResetDeadline, provider: String, left: String) -> (title: String, body: String) {
        let date = deadline.date.formatted(date: .abbreviated, time: .shortened)
        return switch deadline.kind {
        case .banked:
            ("\(provider) banked reset expires \(left)",
             "\(deadline.rowID) · \(deadline.title) expires \(date). Use it before then or it is lost.")
        case .reminder: ("\(deadline.title) \(left)", "\(provider) · \(deadline.rowID) · \(date)")
        case .signIn:
            ("\(provider) sign-in ends \(left)",
             "\(deadline.rowID) · \(date). Log in again before then to keep using the account.")
        }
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

/// Only successful submissions count. A rejected request stays eligible for
/// the next snapshot, even when the dates themselves haven't changed.
@MainActor
final class ResetDelivery {
    private var scheduled: [String: Date] = [:]

    func reconcile(
        _ deadlines: [ResetDeadline], now: Date, sent: Set<String>,
        authorize: () async -> Bool,
        removeStale: (Set<String>) async -> Void,
        enqueue: (ResetReminder, Bool) async throws -> Void
    ) async -> Set<String> {
        let plan = ResetReminderPlan.make(deadlines, now: now)
        let wanted = Dictionary(plan.upcoming.map { ($0.id, $0.fireDate) }, uniquingKeysWith: { a, _ in a })
        var handled = sent.intersection(plan.due.map(\.id) + plan.upcoming.map(\.id))
        let due = plan.due.filter { !handled.contains($0.id) }
        guard wanted != scheduled || !due.isEmpty || sent != handled else { return handled }
        await removeStale(Set(wanted.keys))
        scheduled = scheduled.filter { wanted[$0.key] == $0.value }
        let upcoming = plan.upcoming.filter { scheduled[$0.id] != $0.fireDate }
        guard !upcoming.isEmpty || !due.isEmpty, await authorize() else { return handled }
        for reminder in upcoming + due {
            let pending = wanted[reminder.id] != nil
            do {
                try await enqueue(reminder, pending)
                if pending { scheduled[reminder.id] = reminder.fireDate }
                handled.insert(reminder.id)
            } catch {
                // A date may have changed under a previously accepted ID.
                handled.remove(reminder.id)
            }
        }
        return handled
    }
}
