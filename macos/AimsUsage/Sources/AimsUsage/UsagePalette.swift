import SwiftUI
import UsageCore

enum UsagePalette {
    static func card(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? .white.opacity(0.045) : .white.opacity(0.80)
    }
    static func border(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? .white.opacity(0.09) : .black.opacity(0.07)
    }
    /// The bar or ring colour; only a reading that may warn turns orange or red.
    static func accent(_ reading: WindowReading, tint: Color) -> Color {
        if reading.dimmed { return tint.opacity(0.5) }
        return switch reading.level {
        case .critical: .red
        case .near: .orange
        case .normal: tint
        }
    }
}
