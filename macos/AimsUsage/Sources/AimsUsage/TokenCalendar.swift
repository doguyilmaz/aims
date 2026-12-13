import SwiftUI

/// The CLI supplies consecutive local date labels. Interpret the first as a
/// date-only Gregorian day, so DST and the viewer's time zone cannot shift rows.
struct TokenCalendarLayout: Equatable {
    let offset: Int
    let count: Int
    var weeks: Int { (offset + count + 6) / 7 }

    init?(first: String, count: Int) {
        let style = Date.ISO8601FormatStyle().year().month().day()
        guard (1...366).contains(count), let start = try? style.parse(first),
              style.format(start) == first else { return nil }
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = .gmt
        offset = (calendar.component(.weekday, from: start) + 5) % 7
        self.count = count
    }

    func cell(at index: Int, size: CGSize) -> CGRect {
        let slot = offset + index
        let pitch = (size.width + 2) / CGFloat(weeks)
        let rowPitch = (size.height + 2) / 7
        return CGRect(x: CGFloat(slot / 7) * pitch, y: CGFloat(slot % 7) * rowPitch,
                      width: max(1, pitch - 2), height: rowPitch - 2)
    }

    func index(week: Int, row: Int) -> Int? {
        guard (0..<weeks).contains(week), (0..<7).contains(row) else { return nil }
        let i = week * 7 + row - offset
        return (0..<count).contains(i) ? i : nil
    }

    func index(at point: CGPoint, size: CGSize) -> Int? {
        guard let week = TokenStrip.index(at: point.x, width: size.width, gap: 2, count: weeks),
              let row = TokenStrip.index(at: point.y, width: size.height, gap: 2, count: 7) else { return nil }
        return index(week: week, row: row)
    }
}

/// One drawing surface and pointer region for the entire year. Only the
/// highlighted day changes on hover, never the selected report or its period.
struct TokenCalendar: View {
    let days: [TokenReport.Metric]
    let unit: ActivityUnit
    let layout: TokenCalendarLayout
    let tint: Color
    @State private var hovered: Int?

    private let weekdays = ["Mon", "", "Wed", "", "Fri", "", "Sun"]
    private var height: CGFloat { layout.weeks > 26 ? 82 : 103 }

    var body: some View {
        let peak = days.map(unit.value).max() ?? 0
        HStack(alignment: .bottom, spacing: 6) {
            VStack(spacing: 2) {
                ForEach(weekdays.indices, id: \.self) { row in
                    Text(weekdays[row])
                        .font(.system(size: 10)).foregroundStyle(.secondary)
                        .frame(height: (height - 12) / 7)
                }
            }.frame(width: 25, height: height).accessibilityHidden(true)
            GeometryReader { geo in
                let pitch = (geo.size.width + 2) / CGFloat(layout.weeks)
                Canvas { context, size in
                    for i in days.indices {
                        let box = layout.cell(at: i, size: size)
                        let path = Path(roundedRect: box, cornerRadius: min(3, box.width / 4))
                        let value = unit.value(days[i])
                        let color = value <= 0 ? Color.secondary.opacity(0.13) :
                            tint.opacity(0.18 + 0.82 * value / peak)
                        context.fill(path, with: .color(color))
                        if hovered == i {
                            context.fill(Path(ellipseIn: CGRect(x: box.midX - 1.6, y: box.midY - 1.6,
                                                                width: 3.2, height: 3.2)), with: .color(.primary))
                        }
                    }
                }
                .overlay(alignment: .topLeading) {
                    Canvas { context, size in
                        var next: CGFloat = 0
                        for i in days.indices where i == 0 || days[i].Name.hasSuffix("-01") {
                            let x = CGFloat((i + layout.offset) / 7) * pitch
                            guard x >= next, x + 21 <= size.width,
                                  let month = Int(days[i].Name.dropFirst(5).prefix(2)), (1...12).contains(month) else { continue }
                            if i == 0, let boundary = days.prefix(31).firstIndex(where: { $0.Name.hasSuffix("-01") }),
                               boundary > 0, CGFloat((boundary + layout.offset) / 7) * pitch < 30 { continue }
                            let name = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"][month - 1]
                            context.draw(Text(name).font(.system(size: 10)).foregroundStyle(.secondary),
                                         at: CGPoint(x: x, y: 0), anchor: .topLeading)
                            next = x + 26
                        }
                    }.frame(height: 15).offset(y: -16)
                }
                .activityHit { anchor in
                    guard let hovered, days.indices.contains(hovered) else { return nil }
                    return ActivityHit(chart: anchor, cell: layout.cell(at: hovered, size: geo.size),
                                       day: days[hovered], unit: unit, tint: tint)
                }
                .contentShape(Rectangle())
                .onContinuousHover { phase in
                    let next: Int?
                    switch phase {
                    case .active(let point): next = layout.index(at: point, size: geo.size)
                    case .ended: next = nil
                    }
                    if next != hovered { hovered = next }
                }
                .accessibilityChildren {
                    ForEach(days.indices, id: \.self) { i in
                        Text(unit.caption(days[i]))
                    }
                }
            }.frame(height: height)
        }
        .padding(.top, 16)
        .onChange(of: days.first?.Name) { hovered = nil }
        .onChange(of: layout) { hovered = nil }
        .onChange(of: unit) { hovered = nil }
        .onChange(of: tint) { hovered = nil }
    }
}
