import Foundation
import Testing

@testable import UsageCore

@Test func formatsRemainingCreditsAndPreciseUsage() {
    let amount = UsageAmount(used: 3_774.83, limit: 5_000, unit: "credits")
    let locale = Locale(identifier: "en_US")
    #expect(amount.remainingLabel(locale: locale) == "1,225 credits left")
    #expect(amount.usedLabel(locale: locale) == "3,774.83 of 5,000 credits")
    #expect(!amount.isOverLimit)

    let fractional = UsageAmount(used: 4_999.95, limit: 5_000, unit: "credits")
    #expect(fractional.remainingLabel(locale: locale) == "0.05 credits left")
}

@Test func formatsCurrencyAndOverages() {
    let locale = Locale(identifier: "en_US")
    let amount = UsageAmount(used: 39.89, limit: 50, unit: "USD")
    #expect(amount.remainingLabel(locale: locale) == "$10.11 left")
    #expect(amount.usedLabel(locale: locale) == "$39.89 of $50.00")

    let over = UsageAmount(used: 51.25, limit: 50, unit: "USD")
    #expect(over.isOverLimit)
    #expect(over.remainingLabel(locale: locale) == "Over by $1.25")

    let blocked = UsageAmount(used: 0, limit: 0, unit: "USD")
    #expect(!blocked.isOverLimit)
    #expect(blocked.remainingLabel(locale: locale) == "$0.00 left")

    let euro = UsageAmount(used: 9.89, limit: 20, unit: "EUR")
    #expect(euro.remainingLabel(locale: Locale(identifier: "de_DE")) == "10,11\u{00A0}€ left")
}
