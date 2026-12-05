import Foundation

/// One tool's accounts, as aims status --json reports them.
public struct ToolAccounts: Decodable, Identifiable, Sendable {
    public let tool: String
    public let title: String
    public let installed: Bool
    public let profiles: [AccountStatus]

    public var id: String { tool }

    public static func decode(_ data: Data) throws -> [Self] {
        try aimsDecoder().decode([Self].self, from: data)
    }

    private enum CodingKeys: String, CodingKey { case tool, title, installed, profiles }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        tool = try c.decode(String.self, forKey: .tool)
        title = try c.decode(String.self, forKey: .title)
        installed = try c.decode(Bool.self, forKey: .installed)
        profiles = try c.decodeIfPresent([AccountStatus].self, forKey: .profiles) ?? []
    }
}

public struct AccountStatus: Decodable, Identifiable, Sendable {
    public let name: String
    public let active: Bool
    public let pinned: Bool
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
    public let lastUsed: Date?
    public let sameAs: String?
    public let needsLogin: Bool
    public let verified: VerifiedAccount?

    public var id: String { name }

    private enum CodingKeys: String, CodingKey {
        case name, active, pinned, dir, email, plan, method, loggedIn, stale, usable, reasons, readyAt, lastUsed, sameAs,
            needsLogin, verified
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decode(String.self, forKey: .name)
        active = try c.decode(Bool.self, forKey: .active)
        pinned = try c.decode(Bool.self, forKey: .pinned)
        dir = try c.decode(String.self, forKey: .dir)
        email = try c.decodeIfPresent(String.self, forKey: .email)
        plan = try c.decodeIfPresent(String.self, forKey: .plan)
        method = try c.decodeIfPresent(String.self, forKey: .method)
        loggedIn = try c.decodeIfPresent(Bool.self, forKey: .loggedIn)
        stale = try c.decodeIfPresent(Bool.self, forKey: .stale)
        usable = try c.decode(Bool.self, forKey: .usable)
        reasons = try c.decodeIfPresent([String].self, forKey: .reasons)
        readyAt = try c.decodeIfPresent(Date.self, forKey: .readyAt)
        lastUsed = try c.decodeIfPresent(Date.self, forKey: .lastUsed)
        sameAs = try c.decodeIfPresent(String.self, forKey: .sameAs)
        needsLogin = try c.decodeIfPresent(Bool.self, forKey: .needsLogin) ?? false
        verified = try c.decodeIfPresent(VerifiedAccount.self, forKey: .verified)
    }
}

/// What the provider said about a login (aims status --verify).
public struct VerifiedAccount: Decodable, Sendable, Equatable {
    public let email: String?
    public let plan: String?
    public let match: Bool
    public let error: String?
}

extension AccountStatus {
    /// The plan's short name, as aims status prints it: "self_serve_business_prolite" is "business".
    public static func shortPlan(_ plan: String) -> String {
        let p = plan.lowercased()
        for kind in ["enterprise", "business", "team", "edu", "max", "pro", "plus", "free"] where p.contains(kind) {
            return kind
        }
        return p.replacingOccurrences(of: "_", with: " ")
    }
}
