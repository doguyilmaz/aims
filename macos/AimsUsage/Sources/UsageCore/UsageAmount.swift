import Foundation

public struct UsageAmount: Decodable, Sendable {
    public let used: Decimal
    public let limit: Decimal
    public let unit: String

    public var isOverLimit: Bool { used > limit }

    public func remainingLabel(locale: Locale) -> String {
        let remaining = abs(limit - used)
        let value = formatted(remaining, locale: locale, fractionDigits: remaining >= 1 ? 0 : 2)
        let amount = isCurrency ? value : "\(value) \(unit)"
        return isOverLimit ? "Over by \(amount)" : "\(amount) left"
    }

    public func usedLabel(locale: Locale) -> String {
        let usage = "\(formatted(used, locale: locale)) of \(formatted(limit, locale: locale))"
        return isCurrency ? usage : "\(usage) \(unit)"
    }

    private var isCurrency: Bool {
        unit == unit.uppercased() && Locale.Currency(unit).isISOCurrency
    }

    private func formatted(_ value: Decimal, locale: Locale, fractionDigits: Int = 2) -> String {
        if isCurrency { return value.formatted(.currency(code: unit).locale(locale)) }
        return value.formatted(.number.precision(.fractionLength(0...fractionDigits)).locale(locale))
    }
}
