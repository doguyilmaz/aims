import SwiftUI

enum AnalyticsLabel {
    static func provider(_ id: String) -> String {
        id == "agy" ? "Antigravity" : id == "opencode" ? "OpenCode" : id.capitalized
    }

    static func app(_ id: String) -> String {
        switch id {
        case "vscode": "VS Code"
        case "sdk": "Agent SDK"
        default: id.split(separator: "-").map(\.capitalized).joined(separator: " ")
        }
    }

    static func group(_ name: String, by group: String) -> String {
        switch group {
        case "provider": provider(name)
        case "account": account(name)
        case "app": app(name)
        default: name
        }
    }

    static func remaining(_ percent: Double) -> String {
        let tiny = percent > 0 && percent < 0.1
        let label = ((tiny ? 0.1 : percent) / 100).formatted(.percent.precision(.fractionLength(0...1)))
        return (tiny ? "<" : "") + label + " left"
    }

    static func account(_ value: String) -> String {
        guard let slash = value.firstIndex(of: "/") else { return value }
        let name = String(value[value.index(after: slash)...])
        let display = ["personal", "work", "credits"].contains(name) ? name.capitalized : name
        return provider(String(value[..<slash])) + " · " + display
    }
}

struct CapacityOverview: View {
    let report: TokenReport
    let filter: String
    let rows: [TokenReport.Window]
    let live: Int

    var body: some View {
        HStack(spacing: 12) {
            if filter.isEmpty {
                count("Ready accounts", report.Ready, "checkmark.circle", .green)
                    .help("Claude and Codex accounts available for routing. Matching account identities count once.")
            } else if filter == "claude" || filter == "codex" {
                count("Ready profiles", rows.filter { $0.State == "ready" }.count, "checkmark.circle", .green)
                    .help("Profiles available for routing. Multiple profiles can share one account.")
            } else {
                count("Measured", rows.filter { $0.State == "measured" }.count, "gauge.with.dots.needle.50percent", AnalyticsPalette.tint(filter))
                    .help("Current readings with a known percentage and no reported limit.")
            }
            let limited = rows.filter { $0.State == "limited" }.count
            count("Limited", limited, "pause.circle", limited > 0 ? .orange : .secondary)
                .help("Readings at a provider limit, routing threshold or cooldown.")
            count("Live sessions", live, "terminal", .secondary)
                .help("Active sessions started through Aims.")
        }.padding(.vertical, 5)
    }

    private func count(_ title: String, _ value: Int, _ icon: String, _ tint: Color) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 5) {
                Image(systemName: icon).foregroundStyle(tint).accessibilityHidden(true)
                Text(title).foregroundStyle(.secondary)
            }.font(.callout)
            Text(value.formatted()).font(.system(size: 23, weight: .semibold, design: .rounded)).monospacedDigit()
        }.frame(maxWidth: .infinity, alignment: .leading).accessibilityElement(children: .combine)
    }
}

struct CapacitySummary: View {
    let row: TokenReport.Window
    let age: String

    private var provider: String { String(row.Account.prefix { $0 != "/" }) }
    private var stateColor: Color {
        switch row.State {
        case "ready": .green
        case "limited", "sign in", "CLI missing": .orange
        case "measured": AnalyticsPalette.tint(provider)
        default: .secondary
        }
    }

    private func time(_ ms: Int64) -> String {
        let d = Date(timeIntervalSince1970: Double(ms) / 1000)
        return d.formatted(date: Calendar.current.isDateInToday(d) ? .omitted : .abbreviated, time: .shortened)
    }

    private var summary: String {
        [row.Window, row.Source, age].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                ProviderMark(id: provider, size: 20)
                VStack(alignment: .leading, spacing: 3) {
                    Text(row.Account.contains("/") ? AnalyticsLabel.account(row.Account) : AnalyticsLabel.provider(provider))
                        .fontWeight(.medium).lineLimit(1).truncationMode(.middle).help(row.Account)
                    Text(summary).lineLimit(1).truncationMode(.middle).font(.caption).foregroundStyle(.secondary).help(summary)
                }
                Spacer(minLength: 2)
                VStack(alignment: .trailing, spacing: 4) {
                    HStack(spacing: 5) {
                        Circle().fill(stateColor).frame(width: 6, height: 6)
                        Text(row.State == "CLI missing" ? row.State : row.State.capitalized)
                            .font(.callout).foregroundStyle(.secondary)
                        if let left = row.Remaining {
                            UsageTrack(fraction: left / 100, color: row.State == "stale" ? .secondary : AnalyticsPalette.tint(provider))
                                .frame(width: 88).padding(.leading, 7).accessibilityLabel("Remaining quota")
                            Text(AnalyticsLabel.remaining(left))
                                .monospacedDigit().fontWeight(.medium).frame(minWidth: 65, alignment: .trailing)
                        }
                    }
                    if row.Reset > 0 {
                        Text("Reset \(time(row.Reset))").font(.caption).foregroundStyle(.secondary)
                    }
                }.fixedSize()
            }
            if let pace = row.Pace {
                Label("~\(pace.formatted(.number.precision(.fractionLength(0...1)))) points/h"
                    + (row.Limit > 0 ? " · projected limit \(time(row.Limit))" : ""), systemImage: "chart.line.uptrend.xyaxis")
                    .font(.caption).foregroundStyle(.secondary).padding(.leading, 28)
                    .help("Based on three rising samples in the same quota window. Forecasts never change routing.")
            }
            if let balance = row.balanceLabel, !balance.isEmpty && balance != "0 banked resets" {
                Text(balance).font(.callout).padding(.leading, 28)
            }
        }.padding(.vertical, 4)
            .help([row.Account, summary, row.balanceLabel ?? ""].filter { !$0.isEmpty }.joined(separator: " · "))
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
