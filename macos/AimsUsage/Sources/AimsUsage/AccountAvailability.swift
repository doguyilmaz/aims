import Foundation
import UsageCore

enum AccountAvailability: Equatable {
    case ready
    case needsLogin
    case limited(until: Date?, detail: String?)
    case paused
    case unchecked
    case duplicate(String)
    case earlierLogin
    case readingUnavailable(String?)
    case needsUpdate(String?)

    init(_ account: AccountStatus, now: Date = .now) {
        if account.needsLogin || account.loggedIn == false {
            self = .needsLogin
        } else if account.stale == true {
            self = .earlierLogin
        } else if let other = account.sameAs {
            self = .duplicate(other)
        } else if account.held == true {
            self = .paused
        } else if account.usable {
            self = .ready
        } else if account.loggedIn == nil, account.reasons?.isEmpty != false {
            self = .unchecked
        } else {
            self = .limited(
                until: account.readyAt.flatMap { $0 > now ? $0 : nil },
                detail: account.reasons?.joined(separator: ", "))
        }
    }

    init(_ provider: UsageProvider, now: Date = .now) {
        let issue = ([provider.issue] + provider.rows.map(\.issue)).compactMap { $0 }.max()
        let error = provider.issue == issue
            ? provider.error : provider.rows.first { $0.issue == issue }?.error
        if issue == .signIn {
            self = .needsLogin
        } else if issue == .update {
            self = .needsUpdate(error)
        } else if issue != nil || provider.rows.isEmpty {
            self = .readingUnavailable(error)
        } else {
            let blocked = provider.rows.flatMap { row in
                let state = ReadingState(row: row, provider: provider, now: now)
                return (row.windows ?? []).filter { WindowReading(window: $0, state: state, now: now).blocked }
            }
            if !blocked.isEmpty {
                let resets = blocked.compactMap(\.resetsAt)
                self = .limited(until: resets.count == blocked.count ? resets.max() : nil, detail: nil)
            } else {
                self = .ready
            }
        }
    }

    var text: String {
        switch self {
        case .ready: "Ready"
        case .needsLogin: "Needs login"
        case .limited(let until?, _): "Limited until \(until.formatted(date: .abbreviated, time: .shortened))"
        case .limited: "Limited"
        case .paused: "Paused"
        case .unchecked: "Not checked yet"
        case .duplicate(let name): "Same account as \(name)"
        case .earlierLogin: "Shows an earlier login’s details"
        case .readingUnavailable: "Reading unavailable"
        case .needsUpdate: "Needs update"
        }
    }

    var detail: String? {
        switch self {
        case .limited(_, let detail), .readingUnavailable(let detail), .needsUpdate(let detail): detail
        case .earlierLogin: "Log in again to refresh these account details."
        default: nil
        }
    }

    var needsAttention: Bool {
        switch self {
        case .needsLogin, .duplicate, .earlierLogin, .needsUpdate: true
        default: false
        }
    }
}
