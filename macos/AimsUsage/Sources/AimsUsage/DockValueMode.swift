import Foundation
import UsageCore

enum DockValueMode: String, CaseIterable, Identifiable {
    case used
    case remaining

    var id: String { rawValue }
    var title: String { self == .used ? "Used" : "Remaining" }
    var legend: String { "% " + title.lowercased() }
    var selectionDescription: String { self == .used ? "Highest used" : "Lowest remaining" }

    func balance(_ amount: UsageAmount, locale: Locale) -> String {
        self == .used ? amount.usageRatio(locale: locale) : amount.remainingLabel(locale: locale)
    }

    func balanceDetails(_ amount: UsageAmount, locale: Locale) -> String {
        let used = amount.usedLabel(locale: locale) + " used"
        let remaining = amount.remainingLabel(locale: locale)
        return self == .used ? used + " · " + remaining : remaining + " · " + used
    }

    func percent(fromUsed used: Double) -> Double {
        self == .used ? used : max(0, 100 - used)
    }
}
