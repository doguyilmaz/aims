import Foundation
import UsageCore

struct DockTile: Identifiable {
    struct ID: Hashable {
        let providerID: String
        var account: DockAccountFocus?

        /// What the tile's card shows: every row, or a split tile's own account
        /// with its model limits ("work/fable"), which have no tile of their own.
        func shown(in provider: UsageProvider) -> UsageProvider {
            guard case .account(let name)? = account else { return provider }
            let own = Set(DockAccountFocus.account(name).rows(in: provider).map(\.id))
            let tiles = DockAccountFocus.splittable(in: provider)
            let rows = provider.rows.filter {
                own.contains($0.id) || $0.id.hasPrefix(name + "/") && !tiles.contains(.account($0.id))
            }
            return rows.isEmpty ? provider : provider.with(rows: rows)
        }
    }

    let provider: UsageProvider
    let id: ID
    let monogram: String?

    static func tiles(for provider: UsageProvider, split: Bool) -> [Self] {
        let accounts = split ? DockAccountFocus.splittable(in: provider) : []
        guard accounts.count > 1 else {
            return [Self(provider: provider, id: ID(providerID: provider.id), monogram: nil)]
        }
        let names = accounts.map { $0.title(in: provider).uppercased() }
        let counts = Dictionary(grouping: names, by: { $0.prefix(1) })
        var taken = Set<String>()
        return zip(accounts, names).map { account, name in
            let initial = name.prefix(1)
            var mark = String(initial)
            if counts[initial]?.count != 1 {
                let candidates = name.dropFirst().filter { !$0.isWhitespace }.map { String(initial) + String($0) }
                mark = candidates.first { !taken.contains($0) } ?? String(initial) + "1"
                var suffix = 2
                while taken.contains(mark) {
                    mark = String(initial) + String(suffix)
                    suffix += 1
                }
            }
            taken.insert(mark)
            return Self(provider: provider, id: ID(providerID: provider.id, account: account), monogram: mark)
        }
    }
}

struct DockTiles {
    struct Group: Identifiable {
        let start: Int
        var tiles: [DockTile]
        var id: DockTile.ID { tiles[0].id }
        var split: Bool { id.account != nil }
    }

    private(set) var groups: [Group] = []
    private(set) var slotCount = 0
    private(set) var metrics: DockMetrics

    init(model: UsageModel) {
        metrics = model.dockMetrics
        for provider in model.displayProviders {
            let tiles = DockTile.tiles(for: provider, split: model.dockAccount(for: provider) == .split)
            if tiles.count == 1, groups.last?.split == false {
                groups[groups.count - 1].tiles += tiles
            } else {
                if !groups.isEmpty {
                    if slotCount % metrics.columns != 0 { slotCount += 1 }
                    metrics.groupStarts.append(slotCount)
                }
                groups.append(Group(start: slotCount, tiles: tiles))
            }
            slotCount += tiles.count
        }
    }

    func index(of id: DockTile.ID) -> Int? {
        for group in groups {
            if let offset = group.tiles.firstIndex(where: { $0.id == id }) { return group.start + offset }
        }
        return nil
    }

    /// The tile for `id`, or the provider's first tile when its accounts were split or merged since.
    func current(_ id: DockTile.ID) -> DockTile? {
        let tiles = groups.lazy.flatMap(\.tiles)
        return tiles.first { $0.id == id } ?? tiles.first { $0.id.providerID == id.providerID }
    }

    func focused(_ id: DockTile.ID?) -> DockTile? {
        groups.lazy.flatMap(\.tiles).first { $0.id == id } ?? groups.first?.tiles.first
    }
}

extension UsageModel {
    var dockTiles: DockTiles { DockTiles(model: self) }

    func dockFrame(in screen: CGRect) -> CGRect {
        let layout = dockTiles
        return layout.metrics.frame(in: screen, count: layout.slotCount, side: edgeDockSide, position: edgeDockPosition)
    }
}
