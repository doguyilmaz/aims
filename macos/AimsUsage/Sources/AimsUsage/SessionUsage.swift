import CryptoKit
import Foundation
import UsageCore

extension TokenReport.Session {
    static func conversationKey(_ id: String) -> String {
        SHA256.hash(data: Data(id.utf8)).prefix(16).map { String(format: "%02x", $0) }.joined()
    }

    func matches(_ session: SessionStatus, preview: Bool) -> Bool {
        guard PID == session.pid, session.isWatched, session.profile == Account, session.tool == Provider,
              let id = session.conversation, !id.isEmpty, let start = session.started,
              Self.conversationKey(id) == Session else { return false }
        // The fixture is rebased each time it is read. The live PID must always
        // match the launch timestamp (Go truncates sub-millisecond precision).
        return preview || abs(start.timeIntervalSince1970 * 1000 - Double(Started)) < 1.01
    }

    var tokenLabel: String? {
        guard let n = Tokens, n > 0 else { return nil }
        return n.formatted(.number.notation(.compactName)) + " tokens" + (Partial == true ? "*" : "")
    }

    var tokenHelp: String {
        guard let n = Tokens else { return "No verified token records for this session." }
        var text = "\(n.formatted()) recorded tokens for this conversation since launch, across verified account changes. Excludes child agents."
        if let stamp = LastTokenAt, stamp > 0 {
            let date = Date(timeIntervalSince1970: Double(stamp) / 1000)
            text += " Last record " + date.formatted(date: .abbreviated, time: .shortened) + "."
        }
        if Partial == true { text += " Some records could not be verified." }
        return text
    }
}

extension TokenReport {
    func reading(for session: SessionStatus, preview: Bool) -> Session? {
        guard Settings.Enabled,
              let entry = Live.first(where: { $0.PID == session.pid }),
              entry.matches(session, preview: preview) else { return nil }
        return entry
    }

    func capacityRows(for filter: String) -> [Window] {
        guard !filter.isEmpty else { return Capacity }
        return Capacity.filter { $0.Account == filter || $0.Account.hasPrefix(filter + "/") }
    }

    func sessions(for filter: String) -> [Session] {
        filter.isEmpty ? Live : Live.filter { $0.Provider == filter }
    }

    func timeline(for filter: String) -> [Event] {
        filter.isEmpty ? Events : Events.filter { $0.Provider == filter }
    }
}

/// The CLI lists the oldest first. Keep that order and clamp after sessions close.
struct SessionPage {
    static let size = 4
    let index, last, heightInRows: Int
    let range: Range<Int>

    init(count: Int, requested: Int) {
        last = max(0, count - 1) / Self.size
        index = min(max(0, requested), last)
        // Spread the remainder over the first pages so the last page is
        // at most one row shorter, even with five or nine sessions.
        let base = count / (last + 1)
        let extra = count % (last + 1)
        heightInRows = base + (extra > 0 ? 1 : 0)
        let start = index * base + min(index, extra)
        range = start..<(start + base + (index < extra ? 1 : 0))
    }
}
