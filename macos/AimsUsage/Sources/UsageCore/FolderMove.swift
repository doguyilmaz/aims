import Foundation

/// What changes when a conversation goes on in another folder, from aims move --check --json.
public struct FolderMove: Decodable, Sendable, Equatable {
    /// One thing a session takes from the folder it runs in.
    public struct Item: Decodable, Sendable, Hashable {
        /// instructions, settings, mcp or memory.
        public let kind: String
        /// The file's name, the MCP server's, or how many notes there are.
        public let name: String
        public let path: String

        public init(kind: String, name: String, path: String) {
            self.kind = kind
            self.name = name
            self.path = path
        }
    }

    public let from: String
    public let to: String
    public let drops: [Item]
    public let loads: [Item]
    public let warnings: [String]
    /// The notes of the old project that the new one does not have.
    public let memory: [String]

    public init(from: String, to: String, drops: [Item] = [], loads: [Item] = [], warnings: [String] = [], memory: [String] = []) {
        self.from = from
        self.to = to
        self.drops = drops
        self.loads = loads
        self.warnings = warnings
        self.memory = memory
    }

    public static func decode(_ data: Data) throws -> Self { try JSONDecoder().decode(Self.self, from: data) }

    /// The arguments that copy these notes along. aims reads each value as a line of CSV.
    public static func arguments(copying notes: [String]) -> [String] {
        notes.flatMap { note in
            let quoted = note.contains { ",\"".contains($0) || $0.isNewline }
            return ["--notes", quoted ? "\"\(note.replacingOccurrences(of: "\"", with: "\"\""))\"" : note]
        }
    }
}
