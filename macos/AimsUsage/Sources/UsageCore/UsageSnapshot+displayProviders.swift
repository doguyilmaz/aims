extension UsageSnapshot {
    public var displayProviders: [UsageProvider] { displayProviders(order: []) }

    /// Discovered, visible providers in the user's order. Providers without a saved position follow in default order.
    public func displayProviders(order: [String], hidden: Set<String> = []) -> [UsageProvider] {
        let rank = ["claude": 0, "codex": 1, "kiro": 2, "grok": 3, "agy": 4, "opencode": Int.max]
        func key(_ id: String) -> (Int, Int) { (order.firstIndex(of: id) ?? Int.max, rank[id] ?? 5) }
        let visible = providers.enumerated().filter { $0.element.isDiscovered && !hidden.contains($0.element.id) }
        return visible.sorted { left, right in
            let lhs = key(left.element.id)
            let rhs = key(right.element.id)
            return lhs == rhs ? left.offset < right.offset : lhs < rhs
        }.map(\.element)
    }
}
