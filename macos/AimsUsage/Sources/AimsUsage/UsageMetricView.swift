import SwiftUI
import UsageCore

struct UsageMetricView: View {
    let reading: WindowReading
    let tint: Color
    let now: Date
    let trend: UsageTrend
    var valueMode: DockValueMode = .used
    var labelOverride: String?
    var shortLabel: String?
    @Environment(\.inspectableTrends) private var inspectable
    @Environment(\.allowWrappedInspection) private var allowWrappedInspection
    @Environment(\.controlSize) private var controlSize
    private var isMini: Bool { controlSize == .mini }

    private var window: UsageWindow { reading.window }
    private var label: String { labelOverride ?? WindowText.label(window) }
    private var displayLabel: String { isMini ? (shortLabel ?? label) : label }
    var displayPercent: Double? { reading.percent.map(valueMode.percent) }
    var value: String {
        displayPercent.map(DockSummary.formatted) ?? (reading.blocked ? "Blocked" : "—")
    }

    private var valueColor: Color {
        if reading.dimmed { return .secondary }
        if valueMode == .remaining && reading.level != .normal {
            return UsagePalette.accent(reading, tint: tint)
        }
        return .primary
    }

    var body: some View {
        if inspectable {
            metric
        } else {
            metric.help(WindowText.help(reading, label: nil))
        }
    }

    private var metric: some View {
        VStack(alignment: .leading, spacing: isMini ? 2 : 3) {
            if trend.isVisible {
                ViewThatFits(in: .horizontal) {
                    heading(inlineTrend: true).fixedSize(horizontal: false, vertical: true)
                    VStack(spacing: 2) {
                        heading(inlineTrend: false)
                        if !inspectable || allowWrappedInspection {
                            UsageSparkline(trend: trend, tint: tint, label: label)
                        }
                    }
                }
            } else {
                heading(inlineTrend: false)
            }
            GeometryReader { geometry in
                Capsule().fill(tint.opacity(0.12))
                    .overlay(alignment: .leading) {
                        Capsule().fill(UsagePalette.accent(reading, tint: tint)).frame(
                            width: geometry.size.width * min(1, max(0, (displayPercent ?? 0) / 100)))
                    }
            }.frame(height: isMini ? 3 : 4).accessibilityHidden(true)
            Text(
                reading.isReset || window.resetsAt == nil
                    ? WindowText.reset(reading, now: now) : "Reset \(WindowText.reset(reading, now: now))"
            )
            .font(.system(size: isMini ? 10 : 11, weight: .regular)).monospacedDigit()
            .foregroundStyle(.secondary).lineLimit(1)
            .help(WindowText.help(reading, label: nil))
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(WindowText.accessibility(reading, label: label, now: now, valueMode: valueMode))
        .accessibilityValue(trend.isVisible ? trend.accessibilityLabel(window: label) : "")
    }

    private func heading(inlineTrend: Bool) -> some View {
        HStack(spacing: 5) {
            Text(displayLabel).foregroundStyle(.secondary)
                .lineLimit(isMini ? 1 : 2).allowsTightening(true).minimumScaleFactor(0.9).help(label)
                .fixedSize(horizontal: inlineTrend, vertical: true)
            if inlineTrend {
                UsageSparkline(trend: trend, tint: tint, label: label)
                    .frame(minWidth: 40, idealWidth: 44, maxWidth: 96)
                    .frame(maxWidth: .infinity, alignment: .leading)
            } else {
                Spacer(minLength: 0)
            }
            Text(value).fontWeight(.semibold).monospacedDigit().fixedSize()
                .foregroundStyle(valueColor)
        }.font(.system(size: isMini ? 11 : 12))
    }
}

/// The words around a window.
enum WindowText {
    static func label(_ window: UsageWindow) -> String {
        switch window.label {
        case "month": "Monthly"
        case "budget": "Budget"
        case "rolling": "Rolling"
        default: window.label
        }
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

    static func accessibility(_ reading: WindowReading, label: String, now: Date, valueMode: DockValueMode) -> String {
        let usage =
            reading.isReset
            ? "reset passed, waiting for a new reading"
            : reading.percent.map {
                String(format: "%.0f percent ", valueMode.percent(fromUsed: $0)) + valueMode.title.lowercased()
            } ?? (reading.blocked ? "blocked, percentage unavailable" : "usage unavailable")
        let reset =
            reading.isReset ? "" : reading.window.resetsAt == nil ? ", reset not reported" : ", reset in \(Self.reset(reading, now: now))"
        return "\(label), \(usage)\(reset)\(reading.state.note(now: now).map { ", " + $0 } ?? "")"
    }
}
