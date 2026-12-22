import Foundation

/// The tools a conversation can go on in once every account of its own is
/// limited, as aims failover tools --json reports them.
public struct OnwardTools: Decodable, Sendable, Equatable {
    /// One tool, and whether it can take a conversation now.
    public struct State: Decodable, Identifiable, Sendable, Equatable {
        public let id: String
        public let title: String
        /// The account it would go on with; nil for the tool's own login.
        public let account: String?
        public let installed: Bool
        public let usable: Bool
        /// What keeps it from taking one.
        public let why: String?

        /// "Codex on work", or "Grok".
        public var place: String { Self.place(title, account: account) }
        /// What aims move takes to go on there.
        public var target: String { account.map { "\(id)@\($0)" } ?? id }

        public static func place(_ title: String, account: String?) -> String {
            guard let account, !account.isEmpty else { return title }
            return "\(title) on \(account)"
        }
    }

    /// The IDs the user chose, in order. While empty, conversations wait for a reset.
    public let tools: [String]
    public let states: [State]

    /// The chosen tools in order.
    public var chosen: [State] { tools.compactMap { id in states.first { $0.id == id } } }
    /// The installed tools the user has not chosen.
    public var others: [State] { states.filter { $0.installed && !tools.contains($0.id) } }

    public static func decode(_ data: Data) throws -> Self { try JSONDecoder().decode(Self.self, from: data) }
}
