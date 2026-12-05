import SwiftUI
import UsageCore

struct GaugeMetric: View {
    let reading: WindowReading
    let tint: Color
    let now: Date

    private var label: String { WindowText.label(reading.window) }

    var body: some View {
        HStack(spacing: 5) {
            UsageGauge(reading: reading, tint: tint, size: 28)
            VStack(alignment: .leading, spacing: 1) {
                Text(label).font(.system(size: 11, weight: .medium)).lineLimit(1)
                Text(reading.blocked && reading.percent == nil ? "Blocked" : WindowText.reset(reading, now: now))
                    .font(.system(size: 10)).monospacedDigit()
                    .foregroundStyle(.secondary).lineLimit(1)
                    .fixedSize(horizontal: true, vertical: false)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .help(WindowText.help(reading, label: label))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(WindowText.accessibility(reading, label: label, now: now))
    }
}
