import Testing
@testable import AimsUsage

@Test @MainActor func accountProfileNamesMatchTheCLI() {
    for valid in ["a", "7", "work-laptop", "A.B_0", String(repeating: "x", count: 40)] {
        #expect(AccountProfileName.isValid(valid), "Rejected \(valid)")
    }
    for invalid in [
        "", "-work", "work-", ".work", "work_", "work space", " work", "work\n", "café",
        String(repeating: "x", count: 41),
    ] {
        #expect(!AccountProfileName.isValid(invalid), "Accepted \(invalid.debugDescription)")
    }
}
