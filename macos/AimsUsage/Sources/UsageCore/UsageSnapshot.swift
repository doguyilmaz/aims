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
        try decode(data, using: aimsDecoder())
    }

    /// Keep the bundled example's observation ages, countdowns and trend lines in sync.
    public static func decodePreview(_ data: Data, now: Date) throws -> Self {
        struct Header: Decodable { let generatedAt: Date }
        let header = try aimsDecoder().decode(Header.self, from: data)
        let offset = now.timeIntervalSince(header.generatedAt)
        let decoder = aimsDecoder(dateOffset: offset)
        decoder.userInfo[.previewDateOffset] = offset
        return try decode(data, using: decoder)
    }

    private static func decode(_ data: Data, using decoder: JSONDecoder) throws -> Self {
        let snapshot = try decoder.decode(Self.self, from: data)
        guard snapshot.schemaVersion == 1 else { throw UsageError.unsupportedSchema }
        return snapshot
    }
}

extension CodingUserInfoKey {
    static let previewDateOffset = CodingUserInfoKey(rawValue: "previewDateOffset")!
}

/// Decodes aims JSON, whose timestamps are RFC 3339 with or without fractional seconds.
package func aimsDecoder(dateOffset: TimeInterval = 0) -> JSONDecoder {
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .custom { decoder in
        let value = try decoder.singleValueContainer().decode(String.self)
        for fractional in [true, false] {
            let style = Date.ISO8601FormatStyle(includingFractionalSeconds: fractional)
            if let date = try? style.parse(value) { return date.addingTimeInterval(dateOffset) }
        }
        throw DecodingError.dataCorrupted(
            .init(codingPath: decoder.codingPath, debugDescription: "Invalid usage timestamp"))
    }
    return decoder
}
