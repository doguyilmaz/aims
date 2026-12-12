import UsageCore

/// Presentation only. Each window and reset alert keeps its original row ID.
struct ProviderCardEntry: Identifiable {
    let row: UsageRow
    let go: UsageRow?
    let title: String
    let limits: OpenCodeLimits?
    var id: String { row.id }
    var sources: [UsageRow] { if let go { [go, row] } else { [row] } }
    var windows: [(source: String, window: UsageWindow)] {
        sources.flatMap { source in (source.windows ?? []).map { (source.id, $0) } }
    }

    static func entries(for provider: UsageProvider) -> [Self] {
        guard provider.id == "opencode" else {
            return provider.rows.map { Self(row: $0, go: nil, title: ProviderStyle.accountName($0), limits: nil) }
        }
        let profiles = Dictionary(grouping: provider.rows, by: \.profile)
        return provider.rows.compactMap { row in
            let peers = profiles[row.profile] ?? []
            if let pair = pairedLimits(peers) {
                guard row.limitKind == "go" else { return nil }
                return Self(row: pair.budget, go: pair.go, title: title(pair.budget), limits: .both)
            }
            // Model-specific budgets still need their individual names.
            let kind = OpenCodeLimits(row: row)
            let separateBudget = kind == .console && peers.count > 1
            return Self(row: row, go: nil, title: separateBudget ? ProviderStyle.accountName(row) : title(row), limits: kind)
        }
    }

    private static func title(_ row: UsageRow) -> String {
        if let profile = row.profile, !profile.isEmpty { return ProviderStyle.displayName(profile) }
        let suffix = " · Go"
        if row.limitKind == "go", row.name.hasSuffix(suffix) {
            let workspace = String(row.name.dropLast(suffix.count))
            return workspace.isEmpty ? "OpenCode" : ProviderStyle.displayName(workspace)
        }
        return ProviderStyle.accountName(row)
    }

    /// Pair only an unambiguous workspace budget and Go reading from one
    /// observation. Different errors, model budgets and partial rows stay separate.
    private static func pairedLimits(_ rows: [UsageRow]) -> (go: UsageRow, budget: UsageRow)? {
        guard rows.count == 2, let go = rows.first(where: { $0.limitKind == "go" }),
              let budget = rows.first(where: { $0.limitKind == "console" }),
              go.name == budget.name + " · Go", go.observedAt != nil, go.observedAt == budget.observedAt,
              go.source == budget.source, go.errorKind == nil, budget.errorKind == nil,
              go.windows?.isEmpty == false, budget.windows?.count == 1,
              go.error == nil, budget.error == nil, go.amount == nil else { return nil }
        return (go, budget)
    }
}
