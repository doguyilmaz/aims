import Foundation

public struct UsageSnapshot: Decodable, Sendable {
    public let schemaVersion: Int
    public let generatedAt: Date
    public let providers: [UsageProvider]
    public let customResets: [CustomReset]?
    public let customResetsError: String?
    /// Only `aims usage --json --history` reports it; older aims versions never do.
    public let history: UsageHistory?

    private enum CodingKeys: String, CodingKey {
        case schemaVersion, generatedAt, providers, customResets, customResetsError, history
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        schemaVersion = try container.decode(Int.self, forKey: .schemaVersion)
        generatedAt = try container.decode(Date.self, forKey: .generatedAt)
        providers = try container.decode([UsageProvider].self, forKey: .providers)
        customResets = try container.decodeIfPresent([CustomReset].self, forKey: .customResets)
        customResetsError = try container.decodeIfPresent(String.self, forKey: .customResetsError)
        // A trend line is optional: a history this version cannot read must not hide the usage.
        history = try? container.decodeIfPresent(UsageHistory.self, forKey: .history)
    }

    public static func decode(_ data: Data) throws -> Self {
        let snapshot = try aimsDecoder().decode(Self.self, from: data)
        guard snapshot.schemaVersion == 1 else { throw UsageError.unsupportedSchema }
        return snapshot
    }
}

/// Decodes aims JSON, whose timestamps are RFC 3339 with or without fractional seconds.
func aimsDecoder() -> JSONDecoder {
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .custom { decoder in
        let value = try decoder.singleValueContainer().decode(String.self)
        for fractional in [true, false] {
            let style = Date.ISO8601FormatStyle(includingFractionalSeconds: fractional)
            if let date = try? style.parse(value) { return date }
        }
        throw DecodingError.dataCorrupted(
            .init(codingPath: decoder.codingPath, debugDescription: "Invalid usage timestamp"))
    }
    return decoder
}
