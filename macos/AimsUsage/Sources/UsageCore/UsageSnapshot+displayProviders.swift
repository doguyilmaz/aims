extension UsageSnapshot {
    public var displayProviders: [UsageProvider] { displayProviders(order: []) }

    /// Providers in the user's order; those it does not name follow in the default order.
    public func displayProviders(order: [String]) -> [UsageProvider] {
        let rank = ["claude": 0, "codex": 1, "kiro": 2, "grok": 3, "agy": 4, "opencode": Int.max]
        func key(_ id: String) -> (Int, Int) { (order.firstIndex(of: id) ?? Int.max, rank[id] ?? 5) }
        return providers.enumerated().sorted { left, right in
            let lhs = key(left.element.id)
            let rhs = key(right.element.id)
            return lhs == rhs ? left.offset < right.offset : lhs < rhs
        }.map(\.element)
    }
}
