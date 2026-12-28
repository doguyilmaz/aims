import Foundation

/// One provider's accounts, as aims status --json --meters reports them.
public struct ToolAccounts: Decodable, Identifiable, Sendable {
    public let tool: String
    public let title: String
    public let installed: Bool
    public let profiles: [AccountStatus]
    public let kind: String?
    public let capabilities: Set<String>?
    /// How aims picks among usable accounts: "order" or "reset-first". nil from an aims without strategies.
    public let strategy: String?
    /// Automatic choice at the last status check. Older CLIs may omit it.
    public let nextSession: String?

    public var id: String { tool }

    public static func decode(_ data: Data) throws -> [Self] {
        try aimsDecoder().decode([Self].self, from: data)
    }

    /// Keep example login dates and limits relative to when the preview opened.
    public static func decodePreview(_ data: Data, now: Date) throws -> [Self] {
        struct Header: Decodable { let previewGeneratedAt: Date? }
        guard let start = try aimsDecoder().decode([Header].self, from: data).first?.previewGeneratedAt
        else { return try decode(data) }
        return try aimsDecoder(dateOffset: now.timeIntervalSince(start)).decode([Self].self, from: data)
    }

    private enum CodingKeys: String, CodingKey {
        case tool, title, installed, profiles, strategy, nextSession, kind, capabilities
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        tool = try c.decode(String.self, forKey: .tool)
        title = try c.decode(String.self, forKey: .title)
        installed = try c.decode(Bool.self, forKey: .installed)
        profiles = try c.decodeIfPresent([AccountStatus].self, forKey: .profiles) ?? []
        strategy = try c.decodeIfPresent(String.self, forKey: .strategy)
        nextSession = try c.decodeIfPresent(String.self, forKey: .nextSession)
        kind = try c.decodeIfPresent(String.self, forKey: .kind)
        capabilities = try c.decodeIfPresent(Set<String>.self, forKey: .capabilities)
    }
}

public struct AccountStatus: Decodable, Identifiable, Sendable {
    public let name: String
    public let active: Bool
    public let pinned: Bool
    public let existing: Bool
    public let dir: String
    public let email: String?
    public let plan: String?
    public let method: String?
    public let loggedIn: Bool?
    /// The tool's saved account details are another login's.
    public let stale: Bool?
    public let usable: Bool
    public let reasons: [String]?
    public let readyAt: Date?
    /// Models without room while the account's others work; nil from an older CLI or without any.
    public let modelLimits: [ModelLimit]?
    public let lastUsed: Date?
    public let sameAs: String?
    public let needsLogin: Bool
    /// When the sign-in ends for good; nil when the tool doesn't say.
    public let loginEndsAt: Date?
    public let verified: VerifiedAccount?
    /// Out of automatic choices (aims hold); nil from a CLI without aims hold.
    public let held: Bool?
    /// The usage at which each window counts as limited; nil from a CLI without them.
    public let thresholds: FailoverThresholds?
    /// The account's own thresholds; a 0 window follows the global one.
    public let ownThresholds: FailoverThresholds

    public var id: String { name }

    private enum CodingKeys: String, CodingKey {
        case name, active, pinned, existing, dir, email, plan, method, loggedIn, stale, usable, reasons, readyAt, modelLimits, lastUsed, sameAs,
            needsLogin, loginEndsAt, verified, held, thresholds, ownThresholds
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decode(String.self, forKey: .name)
        active = try c.decode(Bool.self, forKey: .active)
        pinned = try c.decode(Bool.self, forKey: .pinned)
        existing = try c.decodeIfPresent(Bool.self, forKey: .existing) ?? false
        dir = try c.decode(String.self, forKey: .dir)
        email = try c.decodeIfPresent(String.self, forKey: .email)
        plan = try c.decodeIfPresent(String.self, forKey: .plan)
        method = try c.decodeIfPresent(String.self, forKey: .method)
        loggedIn = try c.decodeIfPresent(Bool.self, forKey: .loggedIn)
        stale = try c.decodeIfPresent(Bool.self, forKey: .stale)
        usable = try c.decode(Bool.self, forKey: .usable)
        reasons = try c.decodeIfPresent([String].self, forKey: .reasons)
        readyAt = try c.decodeIfPresent(Date.self, forKey: .readyAt)
        modelLimits = try c.decodeIfPresent([ModelLimit].self, forKey: .modelLimits)
        lastUsed = try c.decodeIfPresent(Date.self, forKey: .lastUsed)
        sameAs = try c.decodeIfPresent(String.self, forKey: .sameAs)
        needsLogin = try c.decodeIfPresent(Bool.self, forKey: .needsLogin) ?? false
        loginEndsAt = try c.decodeIfPresent(Date.self, forKey: .loginEndsAt)
        verified = try c.decodeIfPresent(VerifiedAccount.self, forKey: .verified)
        held = try c.decodeIfPresent(Bool.self, forKey: .held)
        thresholds = try c.decodeIfPresent(FailoverThresholds.self, forKey: .thresholds)
        ownThresholds = try c.decodeIfPresent(FailoverThresholds.self, forKey: .ownThresholds) ?? .init(short: 0, weekly: 0)
    }
}

/// A model that reached a limit of its own.
public struct ModelLimit: Decodable, Sendable, Equatable {
    public let model: String
    public let readyAt: Date?
    /// The provider's message, when a session hit the limit.
    public let detail: String?
}

/// Usage percentages at which aims treats a window as limited: weekly for the
/// weekly window, short for the five-hour one and every other.
public struct FailoverThresholds: Decodable, Sendable, Equatable {
    public let short: Double
    public let weekly: Double

    public init(short: Double, weekly: Double) {
        self.short = short
        self.weekly = weekly
    }

    private enum CodingKeys: String, CodingKey {
        case short = "5h"
        case weekly = "7d"
    }

    /// aims failover threshold --json.
    public static func decode(_ data: Data) throws -> Self { try JSONDecoder().decode(Self.self, from: data) }
}

/// What the provider said about a login (aims status --verify).
public struct VerifiedAccount: Decodable, Sendable, Equatable {
    public let email: String?
    public let plan: String?
    public let match: Bool
    public let error: String?
}

extension AccountStatus {
    /// The model limits that still hold.
    public func modelLimits(at now: Date) -> [ModelLimit] {
        (modelLimits ?? []).filter { $0.readyAt.map { $0 > now } ?? true }
    }

    /// The date to show while the sign-in still works but ends soon.
    public func loginEnd(at now: Date) -> Date? {
        !needsLogin && loggedIn != false && LoginEnd.isSoon(loginEndsAt, now: now) ? loginEndsAt : nil
    }

    /// The plan's short name, as aims status prints it: "self_serve_business_prolite" is "business".
    public static func shortPlan(_ plan: String) -> String {
        let p = plan.lowercased()
        for kind in ["enterprise", "business", "team", "edu", "max", "pro", "plus", "free"] where p.contains(kind) {
            return kind
        }
        return p.replacingOccurrences(of: "_", with: " ")
    }
}
