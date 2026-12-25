import Foundation
import UsageCore

/// Presentation only. Each window and reset alert keeps its original row ID.
struct ProviderCardEntry: Identifiable {
    let row: UsageRow
    let go: UsageRow?
    let title: String
    let limits: OpenCodeLimits?
    var id: String { row.id }
    var sources: [UsageRow] { if let go { [go, row] } else { [row] } }
    var windows: [(source: String, window: UsageWindow, label: String?)] {
        sources.flatMap { source in
            (source.windows ?? []).map { (source.id, $0, metricLabel($0, source: source)) }
        }
    }

    // Keep history and reset keys independent of compact display labels.
    private func metricLabel(_ window: UsageWindow, source: UsageRow) -> String? {
        if limits == .console, window.label == "model" {
            let parts = source.name.components(separatedBy: " · ")
            if parts.count == (source.profile == nil ? 2 : 3), let model = parts.last, !model.isEmpty {
                return model
            }
            return source.name
        }
        guard limits == .both else { return nil }
        if window.label == "budget" { return nil }
        let label = DockWindowFocus.normalized(window.label)
        let period = label == "month" ? "1mo" : label
        return (source.limitKind == "go" ? "Go " : "Budget ") + period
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
            let kind = OpenCodeLimits(row: row)
            let isModel = kind == .console && row.windows?.first?.label == "model"
            let showFullName = kind == nil || (kind == .console && peers.count > 1 && !isModel)
            let name = showFullName ? ProviderStyle.accountName(row) : title(row)
            return Self(row: row, go: nil, title: name, limits: kind)
        }
    }

    private static func title(_ row: UsageRow) -> String {
        if let profile = row.profile, !profile.isEmpty { return ProviderStyle.displayName(profile) }
        if row.limitKind == "console", row.windows?.first?.label == "model" {
            let parts = row.name.components(separatedBy: " · ")
            if parts.count == 2 { return ProviderStyle.displayName(parts[0]) }
        }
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
              budget.windows?.first?.label != "model", go.error == nil, budget.error == nil, go.amount == nil else { return nil }
        return (go, budget)
    }
}
