import SwiftUI
import UsageCore

/// Never reconstruct reset ranking from UI percentages or cached windows.
struct SessionChoice {
    let name: String
    let reason: String

    init?(_ tool: ToolAccounts) {
        guard tool.installed, let name = tool.nextSession, !name.isEmpty,
            let profile = tool.profiles.first(where: { $0.name == name }),
            profile.usable, profile.held != true, !profile.needsLogin, profile.loggedIn != false
        else { return nil }
        self.name = name
        if profile.stale == true || profile.loggedIn == nil {
            reason = "Aims selected this profile, but its current sign-in hasn’t been confirmed."
            return
        }
        switch tool.strategy {
        case "reset-first":
            reason = "Aims checks weekly resets first, then 5h resets. Account order breaks ties."
        case "order" where profile.pinned:
            reason = "This account is pinned and available."
        case "order" where profile.active:
            reason = "Your default account is available."
        case "order":
            reason = "This is the first available account in the current order."
        default:
            reason = "Aims selected this account at the last check."
        }
    }
}

struct SessionChoiceButton: View {
    let choice: SessionChoice
    let showProfiles: () -> Void
    @State private var showing = false

    var body: some View {
        Button { showing.toggle() } label: {
            HStack(spacing: 5) {
                Text("Next session").foregroundStyle(.secondary).fixedSize()
                Text(choice.name).fontWeight(.semibold).lineLimit(1).truncationMode(.middle)
                Image(systemName: "info.circle").foregroundStyle(.tint)
            }
            .font(.callout).padding(.horizontal, 8).frame(height: 22)
            .background(.quaternary.opacity(0.55), in: Capsule()).contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .help("Why Aims selected \(choice.name)")
        .popover(isPresented: $showing, arrowEdge: .leading) {
            VStack(alignment: .leading, spacing: 9) {
                Label(choice.name, systemImage: "arrow.triangle.branch").font(.headline)
                Text(choice.reason)
                Text("Based on the last check. A project order or an explicit profile can change this choice.")
                    .font(.callout).foregroundStyle(.secondary)
                Divider()
                Button("View profile") {
                    showing = false
                    showProfiles()
                }.buttonStyle(.link)
            }.padding(16).frame(width: 286).fixedSize(horizontal: false, vertical: true)
        }
    }
}
