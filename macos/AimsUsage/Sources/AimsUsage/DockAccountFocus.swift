import Foundation
import UsageCore

enum DockAccountFocus: Hashable, Identifiable {
    case all, split
    case account(String)

    init(savedValue: String?) {
        if savedValue == "split" {
            self = .split
        } else if let savedValue, savedValue.hasPrefix("account:"), savedValue.count > 8 {
            self = .account(String(savedValue.dropFirst(8)))
        } else {
            self = .all
        }
    }

    var id: String {
        switch self {
        case .all: "all"
        case .split: "split"
        case .account(let id): "account:\(id)"
        }
    }

    static func supports(_ provider: UsageProvider) -> Bool {
        provider.id == "claude" || provider.id == "codex" || provider.id == "agy" || hasProfiles(in: provider)
    }

    func canChoose(in provider: UsageProvider) -> Bool {
        guard Self.supports(provider) else { return false }
        if self == .split { return Self.splittable(in: provider).count > 1 }
        if self != .all { return true }
        return Self.hasProfiles(in: provider) ? Set(provider.rows.map(\.profile)).count > 1 : provider.rows.count > 1
    }

    func rows(in provider: UsageProvider) -> [UsageRow] {
        switch self {
        case .all, .split: return provider.rows
        case .account(let id):
            return if Self.hasProfiles(in: provider) {
                provider.rows.filter { $0.profile == id }
            } else {
                provider.rows.filter { $0.id == id }
            }
        }
    }

    /// The title where nothing nearby says what is being chosen.
    func menuTitle(in provider: UsageProvider) -> String {
        self == .all ? "All \(ProviderStyle.rowNoun(provider))s" : title(in: provider)
    }

    func title(in provider: UsageProvider) -> String {
        switch self {
        case .all: return "All"
        case .split: return "Split"
        case .account(let id):
            let rows = rows(in: provider)
            guard let row = rows.first else { return "Missing" }
            if let profile = row.profile { return ProviderStyle.displayName(profile) }
            return row.name.isEmpty ? id : ProviderStyle.accountName(row)
        }
    }

    /// The focused account's initial.
    func monogram(in provider: UsageProvider) -> String? {
        guard case .account = self, !rows(in: provider).isEmpty else { return nil }
        return title(in: provider).first?.uppercased()
    }

    static func splittable(in provider: UsageProvider) -> [Self] {
        guard supports(provider) else { return [] }
        let routed = provider.id == "claude" || provider.id == "codex"
        return accounts(in: provider).filter { account in
            guard case .account(let id) = account else { return false }
            return !routed || !id.contains("/")
        }
    }

    private static func accounts(in provider: UsageProvider) -> [Self] {
        var seen = Set<String>()
        let ids = hasProfiles(in: provider) ? provider.rows.compactMap(\.profile) : provider.rows.map(\.id)
        return ids.filter { !$0.isEmpty && seen.insert($0).inserted }.map(Self.account)
    }

    static func options(for provider: UsageProvider, including selected: Self) -> [Self] {
        var choices: [Self] = [.all]
        if splittable(in: provider).count > 1 { choices.append(.split) }
        choices += accounts(in: provider)
        if selected != .split && !choices.contains(selected) { choices.append(selected) }
        return choices
    }

    private static func hasProfiles(in provider: UsageProvider) -> Bool {
        provider.rows.contains { $0.profile != nil }
    }
}
