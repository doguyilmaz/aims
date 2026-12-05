import SwiftUI
import UsageCore

struct UsageMetricView: View {
    let reading: WindowReading
    let style: UsageDisplayStyle
    let tint: Color
    let now: Date
    @Environment(\.controlSize) private var controlSize
    private var isMini: Bool { controlSize == .mini }

    private var window: UsageWindow { reading.window }
    private var value: String {
        reading.percent.map { $0 >= 1_000 ? "999+%" : String(format: "%.0f%%", $0) }
            ?? (reading.blocked ? "Blocked" : "—")
    }
    private var label: String { WindowText.label(window) }

    var body: some View {
        Group {
            if style == .gauges {
                VStack(spacing: 2) {
                    UsageGauge(reading: reading, tint: tint, size: 44)
                    Text(label).font(.system(size: 11, weight: .medium)).lineLimit(1).frame(height: 13)
                    Text(reading.blocked && reading.percent == nil ? "Blocked" : WindowText.reset(reading, now: now))
                        .font(.system(size: 11)).foregroundStyle(.secondary)
                        .monospacedDigit().lineLimit(1).frame(height: 13)
                }
            } else {
                VStack(alignment: .leading, spacing: isMini ? 2 : 3) {
                    HStack(spacing: 4) {
                        Text(label).foregroundStyle(.secondary).lineLimit(isMini ? 1 : nil).help(label)
                        Spacer(minLength: 0)
                        Text(value).fontWeight(.semibold).monospacedDigit().fixedSize()
                            .foregroundStyle(reading.dimmed ? .secondary : .primary)
                    }.font(.system(size: isMini ? 11 : 12))
                    GeometryReader { geometry in
                        Capsule().fill(tint.opacity(0.12))
                            .overlay(alignment: .leading) {
                                Capsule().fill(UsagePalette.accent(reading, tint: tint)).frame(
                                    width: geometry.size.width * min(1, max(0, (reading.percent ?? 0) / 100)))
                            }
                    }.frame(height: isMini ? 3 : 4).accessibilityHidden(true)
                    Text(
                        reading.isReset || window.resetsAt == nil
                            ? WindowText.reset(reading, now: now) : "Reset \(WindowText.reset(reading, now: now))"
                    )
                    .font(.system(size: isMini ? 10 : 11)).monospacedDigit()
                    .foregroundStyle(.secondary).lineLimit(1)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .help(WindowText.help(reading, label: nil))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(WindowText.accessibility(reading, label: label, now: now))
    }
}

/// The words around a window, shared by the compact and gauge metrics.
enum WindowText {
    static func label(_ window: UsageWindow) -> String {
        window.label == "month" ? "Monthly" : window.label == "budget" ? "Budget" : window.label
    }

    static func reset(_ reading: WindowReading, now: Date) -> String {
        guard let date = reading.window.resetsAt else { return "Not reported" }
        if reading.isReset { return "Reset passed" }
        return ResetPresentation.countdown(to: date, now: now).replacingOccurrences(of: "in ", with: "")
    }

    static func help(_ reading: WindowReading, label: String?) -> String {
        guard let resetsAt = reading.window.resetsAt else {
            return "The provider hasn't reported a reset time for this window."
        }
        let date = resetsAt.formatted(date: .complete, time: .complete)
        if reading.isReset { return "Reset \(date). Waiting for a new provider reading." }
        return [label.map { "\($0) · Resets \(date)" } ?? "Resets \(date)", reading.state.detail]
            .compactMap { $0 }.joined(separator: ". ")
    }

    static func accessibility(_ reading: WindowReading, label: String, now: Date) -> String {
        let usage =
            reading.isReset
            ? "reset passed, waiting for a new reading"
            : reading.percent.map { String(format: "%.0f percent used", $0) }
                ?? (reading.blocked ? "blocked, percentage unavailable" : "usage unavailable")
        let reset =
            reading.isReset ? "" : reading.window.resetsAt == nil ? ", reset not reported" : ", reset in \(Self.reset(reading, now: now))"
        return "\(label), \(usage)\(reset)\(reading.state.note(now: now).map { ", " + $0 } ?? "")"
    }
}
