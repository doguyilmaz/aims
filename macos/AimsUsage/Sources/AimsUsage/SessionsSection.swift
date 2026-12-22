import AppKit
import SwiftUI
import UsageCore

/// The sessions aims started that still run, in the dashboard: shown only when there is one.
struct SessionsSection: View {
    let sessions: SessionsModel
    let report: TokenReport?
    @State private var page = 0
    @State private var pendingMove: PendingMove?
    @State private var choosesFolder = false
    @State private var folderSession: SessionStatus?
    @State private var folderMove: PendingFolderMove?

    var body: some View {
        if !sessions.sessions.isEmpty {
            TimelineView(.periodic(from: .now, by: 30)) { context in
                VStack(alignment: .leading, spacing: 8) {
                    let count = sessions.sessions.count
                    let visible = SessionPage(count: count, requested: page)
                    HStack(spacing: 8) {
                        Text("Sessions").font(.system(size: 13, weight: .semibold))
                        if visible.last == 0 { Text("\(count)").font(.caption.monospacedDigit()).foregroundStyle(.secondary) }
                        Spacer()
                        if visible.last > 0 {
                            Text("\(visible.range.lowerBound + 1)–\(visible.range.upperBound) of \(count)")
                                .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                            pageButton("Previous sessions", "chevron.left", disabled: visible.index == 0) {
                                page = visible.index - 1
                            }
                            pageButton("Next sessions", "chevron.right", disabled: visible.index == visible.last) {
                                page = visible.index + 1
                            }
                        }
                    }.frame(height: 22)
                    .onChange(of: count) { page = visible.index }
                    ForEach(sessions.sessions[visible.range]) { session in
                        SessionRow(
                            session: session, sessions: sessions, now: context.date,
                            reading: report?.reading(for: session, preview: sessions.readOnly),
                            requestMove: { pendingMove = PendingMove(session: session, to: $0) },
                            requestFolder: {
                                folderSession = session
                                choosesFolder = true
                            })
                    }
                    if visible.last > 0 && visible.range.count < visible.heightInRows {
                        Color.clear.frame(height: CGFloat(visible.heightInRows - visible.range.count) * 42 - 8)
                            .accessibilityHidden(true)
                    }
                }.frame(maxWidth: .infinity, alignment: .leading)
            }
            .alert(
                pendingMove.map { "Move this \(Self.toolTitle($0.session.tool)) session to \($0.to.title)?" } ?? "",
                isPresented: Binding(get: { pendingMove != nil }, set: { if !$0 { pendingMove = nil } }),
                presenting: pendingMove
            ) { move in
                Button("Move") { Task { await sessions.move(move.session, to: move.to) } }
                Button("Cancel", role: .cancel) {}
            } message: { move in
                Text(Self.moveExplanation(move.session, to: move.to))
            }
            .fileImporter(isPresented: $choosesFolder, allowedContentTypes: [.folder]) { result in
                guard let session = folderSession, case .success(let folder) = result else { return }
                Task {
                    guard let change = await sessions.preview(session, in: folder.path) else { return }
                    folderMove = PendingFolderMove(session: session, change: change)
                }
            }
            .fileDialogMessage("Choose the folder this conversation goes on in.")
            .fileDialogConfirmationLabel("Choose")
            .fileDialogDefaultDirectory(folderSession?.dir.map { URL(filePath: $0).deletingLastPathComponent() })
            .sheet(item: $folderMove) { pending in
                FolderMoveSheet(session: pending.session, change: pending.change) { notes in
                    Task { await sessions.move(pending.session, by: pending.change, copying: notes) }
                }
            }
        }
    }

    private func pageButton(_ title: String, _ symbol: String, disabled: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol).font(.system(size: 11, weight: .medium))
                .frame(width: 24, height: 22).contentShape(Rectangle())
        }.buttonStyle(.plain).disabled(disabled).accessibilityLabel(title).help(title)
    }

    static func toolTitle(_ tool: String) -> String {
        switch tool {
        case "claude": "Claude Code"
        default: ProviderInstallation.supported.first { $0.id == tool }?.name ?? tool
        }
    }

    static func moveExplanation(_ session: SessionStatus, to target: MoveTarget) -> String {
        let own = toolTitle(session.tool)
        switch target {
        case .account(let profile):
            return "aims restarts \(own) on \(profile) and resumes this conversation there, "
                + "as soon as the session is idle (after the current turn). "
                + "Text typed into it but not sent yet is lost. The conversation then stays on \(profile) while it works."
        case .tool(let tool):
            return "\(own) ends after the current turn and \(tool.title) starts in the same folder. "
                + "It reads what was asked, done and said, and so does its provider. "
                + "Text you typed but did not send is lost."
        }
    }
}

private struct PendingMove: Equatable {
    let session: SessionStatus
    let to: MoveTarget
}

private struct PendingFolderMove: Identifiable {
    let session: SessionStatus
    let change: FolderMove
    var id: String { "\(session.pid) \(change.to)" }
}

private struct SessionRow: View {
    let session: SessionStatus
    let sessions: SessionsModel
    let now: Date
    let reading: TokenReport.Session?
    let requestMove: (MoveTarget) -> Void
    let requestFolder: () -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 7) {
            ProviderMark(id: session.tool, size: 18)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 4) {
                    Text(Self.displayName(session.profile)).font(.system(size: 12, weight: .medium))
                        .truncationMode(.middle).help(session.profile)
                    if let folder {
                        Text("·").foregroundStyle(.secondary)
                        Text(folder).foregroundStyle(.secondary).truncationMode(.head).help(session.dir ?? folder)
                    }
                }.font(.system(size: 12)).lineLimit(1)
                if let error = sessions.moveErrors[session.pid] {
                    Text(error).font(.system(size: 11)).foregroundStyle(.orange).lineLimit(2).help(error)
                } else {
                    HStack(spacing: 5) {
                        if let reading, let text = reading.tokenLabel {
                            Text(text).monospacedDigit().fontWeight(.medium).help(reading.tokenHelp).layoutPriority(1)
                        }
                        if let timing = session.timing(now: now) {
                            if reading?.tokenLabel != nil { Text("·").foregroundStyle(.secondary) }
                            ViewThatFits(in: .horizontal) {
                                Text(timing).fixedSize()
                                if let started = session.started {
                                    let elapsed = SessionStatus.duration(now.timeIntervalSince(started))
                                    Text("started \(elapsed)").fixedSize()
                                    Text(elapsed)
                                }
                            }.foregroundStyle(.secondary).help(timing).accessibilityLabel(timing)
                        }
                    }.font(.system(size: 11)).lineLimit(1)
                }
            }.frame(maxWidth: .infinity, alignment: .leading)
            SessionStateChip(session: session, now: now, asking: sessions.moving.contains(session.pid))
                .fixedSize(horizontal: true, vertical: false)
            actions
        }
        .frame(minHeight: 34)
        .accessibilityElement(children: .contain)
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
                    let tools = sessions.otherTools(for: session)
                    if targets.isEmpty && tools.isEmpty {
                        Text("No other account")
                    }
                    ForEach(targets) { account in
                        Button(account.usable ? account.name : "\(account.name) · \(Self.reason(account))") {
                            requestMove(.account(account.name))
                        }.disabled(!account.usable || sessions.readOnly)
                    }
                    if !tools.isEmpty {
                        Section("Other tools") {
                            ForEach(tools) { tool in
                                Button(tool.usable ? tool.place : "\(tool.title) · not usable now") {
                                    requestMove(.tool(tool))
                                }.disabled(!tool.usable || sessions.readOnly).help(tool.why ?? "")
                            }
                        }
                    }
                }.disabled(sessions.error != nil || session.state == .moving || sessions.moving.contains(session.pid))
                Button("Move to Folder…", action: requestFolder).disabled(!sessions.canChangeFolder(of: session))
                    .help(session.canChangeFolder ? "" : "An older aims started this session. Restart it to change its folder.")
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
        let display = text.count > 17 ? compact(text) : text
        Text(display).font(.system(size: 10, weight: .medium)).lineLimit(1)
            .padding(.horizontal, 6).padding(.vertical, 2)
            .background(tint.opacity(0.15), in: Capsule()).foregroundStyle(tint)
            .help(text + " · " + Self.help(session)).accessibilityLabel(text)
    }

    private func compact(_ text: String) -> String {
        switch session.state {
        case .waiting: return "Waiting"
        case .moving: return "Moving"
        default: return String(text.prefix(12)) + "…"
        }
    }

    static func label(_ session: SessionStatus, now: Date, asking: Bool = false) -> (String, Color) {
        if asking && session.state != .moving { return ("Asking…", .blue) }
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
            let account = session.moving.map(\.to).flatMap { $0 == session.profile || $0.isEmpty ? nil : $0 }
            let tool = session.moving?.tool.map {
                OnwardTools.State.place(SessionsSection.toolTitle($0), account: session.moving?.to)
            }
            let folder = session.moving?.dir.map(FolderMoveSheet.name)
            let to = [tool ?? account, folder].compactMap(\.self).joined(separator: " in ")
            return (to.isEmpty ? "Restarting" : "Moving to \(to)", .blue)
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
