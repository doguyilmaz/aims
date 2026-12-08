enum AccountProfileName {
    static func isValid(_ name: String) -> Bool {
        name.wholeMatch(of: /[A-Za-z0-9](?:[A-Za-z0-9_.-]{0,38}[A-Za-z0-9])?/) != nil
    }
}
