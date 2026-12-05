extension UsageSnapshot {
    public var displayProviders: [UsageProvider] { displayProviders(order: []) }

    /// Providers in the user's order, without the ones the user hid; those the order does not name follow
    /// in the default order. Hiding is display-only and never changes what the snapshot reports.
    public func displayProviders(order: [String], hidden: Set<String> = []) -> [UsageProvider] {
        let rank = ["claude": 0, "codex": 1, "kiro": 2, "grok": 3, "agy": 4, "opencode": Int.max]
        func key(_ id: String) -> (Int, Int) { (order.firstIndex(of: id) ?? Int.max, rank[id] ?? 5) }
        return providers.enumerated().filter { !hidden.contains($0.element.id) }.sorted { left, right in
            let lhs = key(left.element.id)
            let rhs = key(right.element.id)
            return lhs == rhs ? left.offset < right.offset : lhs < rhs
        }.map(\.element)
    }
}
