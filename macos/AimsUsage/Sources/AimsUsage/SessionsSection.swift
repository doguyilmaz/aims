import AppKit
import SwiftUI
import UsageCore

/// The sessions aims started that still run, in the dashboard: shown only when there is one.
struct SessionsSection: View {
    let sessions: SessionsModel
    @State private var pendingMove: PendingMove?

    var body: some View {
        if !sessions.sessions.isEmpty {
            TimelineView(.periodic(from: .now, by: 30)) { context in
                VStack(alignment: .leading, spacing: 8) {
                    Text("Sessions").font(.system(size: 13, weight: .semibold)).frame(height: 22)
                    ForEach(sessions.sessions) { session in
                        SessionRow(
                            session: session, sessions: sessions, now: context.date,
                            requestMove: { pendingMove = PendingMove(session: session, to: $0) })
                    }
                }.frame(maxWidth: .infinity, alignment: .leading)
            }
            .alert(
                pendingMove.map { "Move this \(Self.toolTitle($0.session.tool)) session to \($0.to)?" } ?? "",
                isPresented: Binding(get: { pendingMove != nil }, set: { if !$0 { pendingMove = nil } }),
                presenting: pendingMove
            ) { move in
                Button("Move") { Task { await sessions.move(move.session, to: move.to) } }
                Button("Cancel", role: .cancel) {}
            } message: { move in
                Text(Self.moveExplanation(move.session, to: move.to))
            }
        }
    }

    static func toolTitle(_ tool: String) -> String {
        switch tool {
        case "claude": "Claude Code"
        case "codex": "Codex"
        default: tool
        }
    }

    static func moveExplanation(_ session: SessionStatus, to profile: String) -> String {
        "aims restarts \(toolTitle(session.tool)) on \(profile) and resumes this conversation there, "
            + "as soon as the session is idle (after the current turn). "
            + "Text typed into it but not sent yet is lost. The conversation then stays on \(profile) while it works."
    }
}

private struct PendingMove: Equatable {
    let session: SessionStatus
    let to: String
}

private struct SessionRow: View {
    let session: SessionStatus
    let sessions: SessionsModel
    let now: Date
    let requestMove: (String) -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 10) {
            ProviderMark(id: session.tool, size: 18)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 4) {
                    Text(Self.displayName(session.profile)).font(.system(size: 12, weight: .medium))
                    if let folder {
                        Text("·").foregroundStyle(.secondary)
                        Text(folder).foregroundStyle(.secondary).truncationMode(.head).help(session.dir ?? folder)
                    }
                }.font(.system(size: 12)).lineLimit(1)
                if let error = sessions.moveErrors[session.pid] {
                    Text(error).font(.system(size: 11)).foregroundStyle(.orange).lineLimit(2).help(error)
                } else if let timing = session.timing(now: now) {
                    Text(timing).font(.system(size: 11)).foregroundStyle(.secondary).lineLimit(1)
                }
            }.layoutPriority(1)
            Spacer(minLength: 6)
            SessionStateChip(session: session, now: now, asking: sessions.moving.contains(session.pid))
            actions
        }
        .frame(minHeight: 34)
        .accessibilityElement(children: .combine)
    }

    private var folder: String? {
        guard let dir = session.dir, !dir.isEmpty else { return nil }
        return SessionStatus.abbreviatedPath(dir, home: FileManager.default.homeDirectoryForCurrentUser.path)
    }

    private var actions: some View {
        Menu {
            if let dir = session.dir, !dir.isEmpty {
                Button("Reveal Folder", systemImage: "folder") {
                    let path = (dir as NSString).expandingTildeInPath
                    NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: path)])
                }
            }
            if let command = session.resumeCommand {
                Button("Copy Resume Command", systemImage: "doc.on.doc") {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(command, forType: .string)
                }.help(command)
            }
            if session.isWatched {
                Divider()
                Menu("Move to…") {
                    let targets = sessions.targets(for: session)
                    if targets.isEmpty {
                        Text("No other account")
                    }
                    ForEach(targets) { account in
                        Button(account.usable ? account.name : "\(account.name) · \(Self.reason(account))") {
                            requestMove(account.name)
                        }.disabled(!account.usable || sessions.readOnly)
                    }
                }.disabled(session.state == .moving || sessions.moving.contains(session.pid))
            }
        } label: {
            UsageControlSymbol(icon: .more).frame(width: 20, height: 20).foregroundStyle(.secondary)
        }
        .menuStyle(.borderlessButton).menuIndicator(.hidden).frame(width: 20)
        .help("Session actions").accessibilityLabel("Session actions")
    }

    private static func reason(_ account: AccountStatus) -> String {
        account.needsLogin ? "needs login" : account.reasons?.first ?? "not usable now"
    }

    static func displayName(_ name: String) -> String { name.prefix(1).uppercased() + name.dropFirst() }
}

/// What a session is doing, as a small chip.
struct SessionStateChip: View {
    let session: SessionStatus
    let now: Date
    var asking = false

    var body: some View {
        let (text, tint) = Self.label(session, now: now, asking: asking)
        Text(text).font(.system(size: 10, weight: .medium)).lineLimit(1)
            .padding(.horizontal, 6).padding(.vertical, 2)
            .background(tint.opacity(0.15), in: Capsule()).foregroundStyle(tint)
            .help(Self.help(session))
    }

    static func label(_ session: SessionStatus, now: Date, asking: Bool = false) -> (String, Color) {
        if asking { return ("Asking…", .blue) }
        switch session.mode {
        case .pinned: return ("Pinned", .blue)
        case .unwatched, .other: return ("Auto off", .secondary)
        case .watched: break
        }
        switch session.state {
        case .running: return ("Running", .green)
        case .idle: return ("Idle", .secondary)
        case .waiting:
            guard let waiting = session.waiting else { return ("Waiting", .orange) }
            let label = waiting.on == session.profile || waiting.on.isEmpty ? "Waits" : "Waits for \(waiting.on)"
            if let at = waiting.at, at > now {
                return ("\(label) · \(at.formatted(date: .omitted, time: .shortened))", .orange)
            }
            return (label, .orange)
        case .moving:
            if let to = session.moving?.to, to != session.profile { return ("Moving to \(to)", .blue) }
            return ("Restarting", .blue)
        case .other(let raw): return (raw.prefix(1).uppercased() + raw.dropFirst(), .secondary)
        case nil: return ("Auto", .secondary)
        }
    }

    static func help(_ session: SessionStatus) -> String {
        switch session.mode {
        case .pinned: return "Started as \(session.tool)@\(session.profile): it stays on this account."
        case .unwatched, .other: return "aims does not move this session between accounts."
        case .watched:
            if session.state == .waiting {
                let on = session.waiting.map { " on \($0.on)" } ?? ""
                let at = session.waiting?.at.map { " at \($0.formatted(date: .abbreviated, time: .shortened))" } ?? ""
                return "Every account is limited; the conversation goes on\(on)\(at)."
            }
            return "aims moves this session to another account at a limit."
        }
    }
}
