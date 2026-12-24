import SwiftUI
import UsageCore

/// Local to Profiles. Account identities never enter the settings search index.
struct ProfileFilter: Equatable {
    var text = ""
    var onlyAttention = false

    func matches(_ fields: String?...) -> Bool {
        let terms = text.split(whereSeparator: \.isWhitespace)
        return terms.allSatisfy { term in
            fields.contains { $0?.localizedStandardContains(String(term)) == true }
        }
    }
}

struct ProfileDirectory {
    struct Group: Identifiable {
        let tool: ToolAccounts
        let profiles: [AccountStatus]
        var id: String { tool.id }
    }

    var groups: [Group] = []
    var singles: [UsageProvider] = []
    var attentionCount = 0
    var isEmpty: Bool { groups.isEmpty && singles.isEmpty }

    init(
        tools: [ToolAccounts], providers: [UsageProvider], filter: ProfileFilter,
        verification: (String, AccountStatus) -> VerifiedAccount?
    ) {
        for tool in tools {
            if tool.profiles.isEmpty {
                let native = AccountCapabilities(tool).hasNativeAccount
                    ? Self.nativeUsage(tool.id, in: providers) : nil
                let needsAttention = native.map { AccountAvailability($0).needsAttention } ?? false
                guard filter.matches(tool.tool, tool.title) else { continue }
                if needsAttention { attentionCount += 1 }
                if !filter.onlyAttention || needsAttention {
                    groups.append(Group(tool: tool, profiles: []))
                }
                continue
            }
            var matches: [AccountStatus] = []
            for profile in tool.profiles {
                guard filter.matches(tool.tool, tool.title, profile.name, profile.email, profile.plan) else { continue }
                let check = verification(tool.id, profile)
                let needsAttention = AccountAvailability(profile).needsAttention
                    || profile.loginEnd(at: .now) != nil
                    || check?.match == false || check?.error != nil
                if needsAttention { attentionCount += 1 }
                if !filter.onlyAttention || needsAttention { matches.append(profile) }
            }
            // Actions always receive the complete tool, even when only one profile is visible.
            if !matches.isEmpty { groups.append(Group(tool: tool, profiles: matches)) }
        }
        let managed = Set(tools.map(\.id)).union(["claude", "codex"])
        for provider in providers where provider.isDiscovered && !managed.contains(provider.id) {
            let cli = provider.id == "kiro" ? "kiro-cli" : provider.id
            guard filter.matches(provider.id, provider.name, cli, provider.rows.compactMap(\.plan).first) else { continue }
            let needsAttention = AccountAvailability(provider).needsAttention
            if needsAttention { attentionCount += 1 }
            if !filter.onlyAttention || needsAttention { singles.append(provider) }
        }
    }

    static func nativeUsage(_ id: String, in providers: [UsageProvider]) -> UsageProvider? {
        providers.first { $0.id == id && !$0.rows.contains { $0.profile != nil } }
    }
}

struct ProfileFilterBar: View {
    @Binding var filter: ProfileFilter
    let attentionCount: Int
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: 12) {
            HStack(spacing: 6) {
                Image(systemName: "line.3.horizontal.decrease").foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                TextField("Filter by provider, name or email", text: $filter.text)
                    .textFieldStyle(.plain).focused($focused)
                    .onExitCommand {
                        if filter.text.isEmpty { focused = false } else { filter.text = "" }
                    }
                if !filter.text.isEmpty {
                    Button { filter.text = ""; focused = true } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }.buttonStyle(.plain).accessibilityLabel("Clear profile filter")
                }
            }
            .padding(.horizontal, 10).frame(height: 30)
            .background(.quaternary.opacity(0.45), in: RoundedRectangle(cornerRadius: 8))
            .overlay {
                RoundedRectangle(cornerRadius: 8)
                    .strokeBorder(focused ? Color.accentColor : .primary.opacity(0.08), lineWidth: focused ? 2 : 1)
                    .allowsHitTesting(false)
            }
            .contentShape(Rectangle()).onTapGesture { focused = true }
            Toggle(isOn: $filter.onlyAttention) {
                HStack(spacing: 6) {
                    Image(systemName: "exclamationmark.circle.fill")
                        .foregroundStyle(filter.onlyAttention ? Color.primary : .orange)
                        .accessibilityHidden(true)
                    ZStack {
                        Text("Needs attention (00)").hidden().accessibilityHidden(true)
                        Text("Needs attention (\(attentionCount))")
                    }.monospacedDigit()
                }.fixedSize()
            }
            .toggleStyle(.button).accessibilityLabel("Needs attention (\(attentionCount))")
            .help(filter.onlyAttention ? "Include profiles without issues" : "Show sign-in, verification and update issues")
            .disabled(attentionCount == 0 && !filter.onlyAttention)
        }
    }
}
