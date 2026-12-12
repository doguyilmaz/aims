import Foundation
import UsageCore

enum DockAccountFocus: Hashable, Identifiable {
    case all
    case account(String)

    init(savedValue: String?) {
        if let savedValue, savedValue.hasPrefix("account:"), savedValue.count > 8 {
            self = .account(String(savedValue.dropFirst(8)))
        } else {
            self = .all
        }
    }

    var id: String {
        switch self {
        case .all: "all"
        case .account(let id): "account:\(id)"
        }
    }

    static func supports(_ provider: UsageProvider) -> Bool {
        provider.id == "claude" || provider.id == "codex" || hasProfiles(in: provider)
    }

    func canChoose(in provider: UsageProvider) -> Bool {
        guard Self.supports(provider) else { return false }
        if self != .all { return true }
        return Self.hasProfiles(in: provider) ? Set(provider.rows.map(\.profile)).count > 1 : provider.rows.count > 1
    }

    func rows(in provider: UsageProvider) -> [UsageRow] {
        switch self {
        case .all: return provider.rows
        case .account(let id):
            return if Self.hasProfiles(in: provider) {
                provider.rows.filter { $0.profile == id }
            } else {
                provider.rows.filter { $0.id == id }
            }
        }
    }

    func title(in provider: UsageProvider) -> String {
        switch self {
        case .all: return "All"
        case .account(let id):
            let rows = rows(in: provider)
            guard let row = rows.first else { return "Missing" }
            if let profile = row.profile { return ProviderStyle.displayName(profile) }
            return row.name.isEmpty ? id : ProviderStyle.accountName(row)
        }
    }

    /// The focused account's initial.
    func monogram(in provider: UsageProvider) -> String? {
        guard self != .all, !rows(in: provider).isEmpty else { return nil }
        return title(in: provider).first?.uppercased()
    }

    static func options(for provider: UsageProvider, including selected: Self) -> [Self] {
        var seen = Set<String>()
        var choices: [Self] = [.all]
        let ids = hasProfiles(in: provider) ? provider.rows.compactMap(\.profile) : provider.rows.map(\.id)
        for id in ids where !id.isEmpty && seen.insert(id).inserted {
            choices.append(.account(id))
        }
        if !choices.contains(selected) { choices.append(selected) }
        return choices
    }

    private static func hasProfiles(in provider: UsageProvider) -> Bool {
        provider.rows.contains { $0.profile != nil }
    }
}
