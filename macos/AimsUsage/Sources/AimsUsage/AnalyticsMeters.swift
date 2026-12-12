import SwiftUI

enum AnalyticsLabel {
    static func provider(_ id: String) -> String {
        id == "agy" ? "Antigravity" : id == "opencode" ? "OpenCode" : id.capitalized
    }

    static func account(_ value: String) -> String {
        guard let slash = value.firstIndex(of: "/") else { return value }
        let name = String(value[value.index(after: slash)...])
        let display = ["personal", "work", "credits"].contains(name) ? name.capitalized : name
        return provider(String(value[..<slash])) + " · " + display
    }
}

struct CapacitySummary: View {
    let row: TokenReport.Window
    let age: String

    private var provider: String { String(row.Account.prefix { $0 != "/" }) }
    private var stateColor: Color {
        switch row.State {
        case "ready": .green
        case "limited", "sign in": .orange
        default: .secondary
        }
    }

    private func time(_ ms: Int64) -> String {
        let d = Date(timeIntervalSince1970: Double(ms) / 1000)
        return d.formatted(date: Calendar.current.isDateInToday(d) ? .omitted : .abbreviated, time: .shortened)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 7) {
                ProviderMark(id: provider, size: 16)
                Text(AnalyticsLabel.account(row.Account)).fontWeight(.medium).lineLimit(1).truncationMode(.middle).help(row.Account)
                Spacer(minLength: 4)
                Circle().fill(stateColor).frame(width: 6, height: 6)
                Text(row.State.capitalized).foregroundStyle(.secondary)
                if let left = row.Remaining {
                    Text("\((left / 100).formatted(.percent.precision(.fractionLength(0...1)))) left")
                        .monospacedDigit().fontWeight(.medium).padding(.leading, 5)
                }
            }
            if let left = row.Remaining {
                UsageTrack(fraction: left / 100, color: row.State == "stale" ? .secondary : AnalyticsPalette.tint(provider))
                    .accessibilityLabel("Remaining quota")
            }
            HStack {
                Text([row.Window, row.Source, age].filter { !$0.isEmpty }.joined(separator: " · ")).lineLimit(1)
                Spacer(minLength: 2)
                if row.Reset > 0 {
                    Text("Reset \(time(row.Reset))").fixedSize()
                }
            }.font(.callout).foregroundStyle(.secondary)
            if let pace = row.Pace {
                Text("~\(pace.formatted(.number.precision(.fractionLength(0...1)))) points/h"
                    + (row.Limit > 0 ? " · projected limit \(time(row.Limit))" : ""))
                    .font(.callout).foregroundStyle(.secondary)
            }
            if let balance = row.Balance, !balance.isEmpty { Text(balance).font(.callout) }
        }.padding(.vertical, 3)
    }
}

struct BudgetMeter: View {
    let title: String, amount: String, limit: String
    let value: Double?, maximum: Double

    var fraction: Double? {
        guard let value, maximum > 0, value >= 0 else { return nil }
        return min(value / maximum, 1)
    }

    var body: some View {
        VStack(spacing: 6) {
            HStack {
                Text(title)
                Spacer()
                HStack(spacing: 4) {
                    Text(amount).fontWeight(.semibold)
                    if maximum > 0 { Text("/ \(limit)").foregroundStyle(.secondary) }
                }.monospacedDigit()
            }
            if let fraction {
                UsageTrack(fraction: fraction, color: fraction >= 1 ? .orange : .accentColor)
                    .accessibilityLabel(title)
            }
        }.padding(.vertical, 3)
    }
}

struct UsageTrack: View {
    let fraction: Double
    let color: Color

    var body: some View {
        Capsule().fill(.secondary.opacity(0.14))
            .overlay(alignment: .leading) {
                if fraction > 0 {
                    GeometryReader { geometry in
                        Capsule().fill(color).frame(width: geometry.size.width * min(fraction, 1))
                    }
                }
            }
            .frame(height: 6)
            .accessibilityElement(children: .ignore)
            .accessibilityValue(fraction.formatted(.percent.precision(.fractionLength(0...1))))
    }
}
