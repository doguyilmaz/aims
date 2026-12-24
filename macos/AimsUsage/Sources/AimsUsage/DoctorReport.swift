import Foundation
import UsageCore

struct DoctorReport: Decodable {
    let schemaVersion: String
    let aimsVersion: String?
    let checks: [Check]
    let profileCount: Int?
    let updatesPending: Bool?

    var needsAttention: Bool { checks.contains { $0.status.needsAttention } }
    var accountsAdded: Bool { (profileCount ?? 0) > 0 }
    // Native sign-ins are separate from managed profiles. This is cached evidence,
    // not a live sign-in check.
    var hasNativeAccount: Bool { providers.contains { $0.nativeAccount?.signedIn == true } }

    var displayVersion: String? { aimsVersion?.components(separatedBy: "+").first }

    var providers: [Provider] {
        let byProvider = Dictionary(grouping: checks) { $0.id.prefix(while: { $0 != "/" }) }
        return checks.compactMap { binary in
            guard let tool = binary.tool, tool.installed, binary.id == tool.id + "/binary" else { return nil }
            let related = byProvider[tool.id[...]] ?? []
            let profiles = related.first { $0.id == tool.id + "/profiles" }
            let nativeAccount = related.first { $0.id == tool.id + "/account" && $0.nativeSignIn != nil }
            let knownEmpty = profiles?.status == .info || (profileCount == 0 && AccountCapabilities(tool).hasProfiles)
            let names = profiles?.profileNames ?? (knownEmpty ? [] : nil)
            let status: Status
            if related.contains(where: { $0.status == .fail }) {
                status = .fail
            } else if related.contains(where: { $0.status == .warn }) {
                status = .warn
            } else {
                status = nativeAccount?.status ?? (names?.isEmpty == true ? .info : binary.status)
            }
            return Provider(
                tool: tool, accountNames: names, nativeAccount: nativeAccount,
                status: status, installationDetail: binary.message, update: binary.update)
        }
    }

    var integrations: [Integration] {
        [("shell", "Shell integration"), ("keepalive", "Provider sign-in renewal")].compactMap { id, title in
            check(id).map { Integration(title: title, check: $0) }
        }
    }

    var diagnostics: [Check] {
        checks.filter { check in
            switch check.id {
            case "aims", "macos-app", "shell", "keepalive": return false
            default: break
            }
            if check.id.hasSuffix("/profiles") || check.nativeSignIn != nil { return false }
            return check.status != .ok || check.id.hasSuffix("/login")
        }
    }

    struct Provider: Identifiable {
        let tool: ToolAccounts
        let accountNames: [String]?
        let nativeAccount: Check?
        let status: Status
        let installationDetail: String
        let update: Check.Update?

        var id: String { tool.id }
        var title: String { tool.id == "claude" ? "Claude" : tool.title }

        var summary: String {
            if let signedIn = nativeAccount?.signedIn {
                return signedIn ? "Installed · Signed in" : "Installed · Not signed in"
            }
            return switch accountNames?.count {
            case 0: "Installed · No accounts yet"
            case 1: "Installed · 1 account"
            case let count?: "Installed · \(count) accounts"
            case nil: "Installed"
            }
        }
    }

    struct Integration: Identifiable {
        let title: String
        let check: Check

        var id: String { check.id }
        var isOn: Bool { check.status == .ok }
        var summary: String { isOn ? "On" : "Off" }
    }

    func check(_ id: String) -> Check? { checks.first { $0.id == id } }

    func showsSetup(skipped: Bool, isPreview: Bool, inProgress: Bool) -> Bool {
        !skipped && !isPreview && !hasNativeAccount && (profileCount == 0 || (accountsAdded && inProgress))
    }

    struct Check: Decodable {
        let id: String
        let status: Status
        let message: String
        let command: String?
        let tool: ToolAccounts?
        let profileNames: [String]?
        let nativeSignIn: NativeSignIn?
        let signedIn: Bool?
        let update: Update?

        struct Update: Decodable {
            let current: String
            let latest: String?
            let executable: String
            let arguments: [String]

            var isAvailable: Bool {
                guard let latest else { return false }
                let (currentCore, currentPrerelease) = Self.precedence(current)
                let (latestCore, latestPrerelease) = Self.precedence(latest)
                let coreOrder = latestCore.compare(currentCore, options: .numeric)
                if coreOrder != .orderedSame { return coreOrder == .orderedDescending }
                if currentPrerelease.isEmpty || latestPrerelease.isEmpty {
                    return !currentPrerelease.isEmpty && latestPrerelease.isEmpty
                }
                for (current, latest) in zip(currentPrerelease, latestPrerelease) where current != latest {
                    let currentNumeric = current.allSatisfy(\.isNumber)
                    let latestNumeric = latest.allSatisfy(\.isNumber)
                    if currentNumeric != latestNumeric { return currentNumeric }
                    return currentNumeric ? latest.compare(current, options: .numeric) == .orderedDescending : latest > current
                }
                return latestPrerelease.count > currentPrerelease.count
            }

            var summary: String? {
                guard isAvailable, let latest else { return nil }
                return "Update available · \(current) → \(latest)"
            }

            var actionTitle: String { "Update" }
            var command: String {
                ([executable] + arguments).map(Shell.quote).joined(separator: " ")
            }

            private static func precedence(_ version: String) -> (String, [Substring]) {
                let version = version.split(separator: "+", maxSplits: 1, omittingEmptySubsequences: false)[0]
                let parts = version.split(separator: "-", maxSplits: 1, omittingEmptySubsequences: false)
                return (String(parts[0]), parts.dropFirst().first?.split(separator: ".") ?? [])
            }
        }

        static let updatingLabel = "Updating"
        static let updateErrorLabel = "Update couldn’t finish"
        static let updateMenuLabel = "Update options"

        struct NativeSignIn: Decodable {
            let executable: String
            let arguments: [String]
        }

        var affectedProfile: SettingsTarget? {
            let parts = id.split(separator: "/", omittingEmptySubsequences: false)
            guard status.needsAttention, parts.count == 3, !parts[1].isEmpty,
                ["login", "login-end", "duplicate-login", "storage", "home", "isolation"].contains(parts[2])
            else { return nil }
            guard let provider = ProviderInstallation.supported.first(where: { $0.id == parts[0] }) else { return nil }
            return .profile(provider.id, String(parts[1]))
        }

        var diagnosticTitle: String {
            let parts = id.split(separator: "/")
            let providerID = parts.first.map(String.init)
            let provider = ProviderInstallation.supported.first { $0.id == providerID }?.name
            let category = parts.dropFirst().first
            let providerChecks: [Substring] = ["binary", "environment", "routing", "skill", "mcp", "settings"]
            let account = parts.count > 2 && !providerChecks.contains(parts[1]) ? String(parts[1]) : nil
            let subject = [provider, account].compactMap { $0 }.joined(separator: " · ")
            let title: String
            switch (parts.first, category, parts.last) {
            case ("usage-cache", _, _): title = "Recent usage"
            case ("usage-history", _, _): title = "Usage history"
            case ("statusline", "chain", _): title = "Status line settings"
            case ("meter-profiles", _, _): title = "Account settings couldn’t be read"
            case ("bridge", _, _): title = "Terminal shortcuts"
            case (_, "binary", _): title = "Provider is missing"
            case (_, "environment", _): title = "Terminal sign-in settings"
            case (_, "routing", _): title = "Terminal account selection"
            case (_, "skill", _): title = "Aims integration"
            case (_, "mcp", _): title = "Aims connection"
            case (_, "settings", _): title = "Provider settings"
            case (_, _, "login"):
                switch status {
                case .ok: title = "Sign-in confirmed"
                case .info: title = "Sign-in couldn’t be confirmed"
                case .warn: title = "Sign-in details are out of date"
                case .fail: title = "Sign-in required"
                }
            case (_, _, "login-end"): title = "Sign-in ends soon"
            case (_, _, "duplicate-login"): title = "Accounts share a sign-in"
            case (_, _, "purge"): title = "Account removal is pending"
            case (_, _, "storage"), (_, _, "home"), (_, _, "isolation"): title = "Account storage settings"
            default: title = provider == nil ? "Additional check" : "Account sharing"
            }
            return subject.isEmpty ? title : "\(subject) · \(title)"
        }

        var action: Action? {
            if let nativeSignIn, nativeSignIn.executable.hasPrefix("/") {
                guard signedIn != true else { return nil }
                return .terminal(nativeSignIn.arguments, executable: nativeSignIn.executable)
            }
            guard !id.hasSuffix("/profiles"), let command, command != "aims app install" else { return nil }
            let words = command.split(whereSeparator: \.isWhitespace).map(String.init)
            guard words.first == "aims", words.count > 1 else { return nil }
            let arguments = Array(words.dropFirst())
            switch arguments {
            case ["setup", "--shell"]:
                return .background(arguments + ["--no-skill", "--no-mcp"])
            case ["keepalive", "on"], ["doctor", "--fix"]:
                return .background(arguments)
            default:
                return .terminal(arguments)
            }
        }
    }

    enum Action: Hashable {
        case background([String])
        case terminal([String], executable: String? = nil)

        var title: String {
            switch self {
            case .background(["setup", "--shell", "--no-skill", "--no-mcp"]): "Enable shell integration"
            case .background(["keepalive", "on"]): "Enable renewal"
            case .background(["doctor", "--fix"]): "Fix"
            case .terminal(["app", "open"], nil): "Open Aims Usage"
            case .terminal(["bridge"], nil): "Check terminal routing"
            case .terminal(["bridge", "install"], nil): "Install terminal shortcuts"
            case .terminal(let arguments, nil) where arguments.starts(with: ["login"]): "Sign in"
            case .terminal(let arguments, nil) where arguments.starts(with: ["rm"]): "Finish removing account"
            case .terminal(let arguments, nil) where arguments.starts(with: ["setup", "--no-mcp"]): "Set up Aims integration"
            case .terminal(let arguments, nil) where arguments.starts(with: ["setup", "--no-skill"]): "Connect Aims"
            case .terminal(_, .some): "Sign in"
            default: "Open in Terminal"
            }
        }
    }

    enum Status: String, Decodable {
        case ok, info, warn, fail

        init(from decoder: any Decoder) throws {
            let container = try decoder.singleValueContainer()
            let value = try container.decode(String.self)
            if let status = Self(rawValue: value) {
                self = status
            } else if value == "problem" {
                self = .fail
            } else {
                throw DecodingError.dataCorruptedError(in: container, debugDescription: "Unknown doctor status: \(value)")
            }
        }

        var needsAttention: Bool { self == .warn || self == .fail }
    }
}
