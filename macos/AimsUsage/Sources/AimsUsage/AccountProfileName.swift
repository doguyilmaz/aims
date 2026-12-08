enum AccountProfileName {
    static func isValid(_ name: String) -> Bool {
        name.wholeMatch(of: /[A-Za-z0-9](?:[A-Za-z0-9_.-]{0,38}[A-Za-z0-9])?/) != nil
    }

    static func suggestion(avoiding names: [String]) -> String {
        let taken = Set(names.map { $0.lowercased() })
        return ["personal", "work"].first { !taken.contains($0) } ?? ""
    }
}
