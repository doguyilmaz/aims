import SwiftUI
import UsageCore

/// What a conversation stops and starts loading in another folder, before it goes there.
struct FolderMoveSheet: View {
    let session: SessionStatus
    let change: FolderMove
    let move: ([String]) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var notes: [Note]
    @State private var choosesNotes = false

    private struct Note: Identifiable {
        let id: String
        var copied = false
    }

    init(session: SessionStatus, change: FolderMove, move: @escaping ([String]) -> Void) {
        self.session = session
        self.change = change
        self.move = move
        _notes = State(initialValue: change.memory.map { Note(id: $0) })
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 9) {
                ProviderMark(id: session.tool, size: 22)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Move this conversation to \(Self.name(change.to))?").font(.headline)
                        .lineLimit(2).truncationMode(.middle)
                    HStack(spacing: 4) {
                        Text(Self.short(change.from))
                        Text("→").accessibilityLabel("to")
                        Text(Self.short(change.to))
                    }.font(.caption).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                        .help("\(change.from) → \(change.to)")
                }
            }
            ViewThatFits(in: .vertical) {
                changes
                ScrollView { changes.padding(.trailing, 12) }.scrollIndicatorsFlash(onAppear: true)
            }.frame(maxHeight: 340)
            if !notes.isEmpty { memory }
            Text(Self.explanation(session)).font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Move") {
                    dismiss()
                    move(notes.filter(\.copied).map(\.id))
                }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(20).frame(width: 400)
    }

    private var changes: some View {
        VStack(alignment: .leading, spacing: 14) {
            if change.drops.isEmpty && change.loads.isEmpty {
                Text("The instructions, settings, MCP servers and memory stay the same.").font(.callout)
            }
            items("No longer loads", change.drops)
            items("Loads", change.loads)
            if !change.warnings.isEmpty {
                section("Expect") {
                    ForEach(change.warnings, id: \.self) { warning in
                        row(warning, symbol: "info.circle").fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
        }.frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private func items(_ title: String, _ items: [FolderMove.Item]) -> some View {
        if !items.isEmpty {
            section(title) {
                ForEach(items, id: \.self) { item in
                    HStack(spacing: 8) {
                        row(item.name, symbol: Self.symbol(item.kind)).lineLimit(1).layoutPriority(1)
                            .accessibilityLabel("\(Self.title(item.kind)): \(item.name)")
                        Spacer(minLength: 8)
                        Text(Self.place(item)).font(.caption).foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.middle)
                    }.help("\(Self.title(item.kind)) · \(item.path)")
                }
            }
        }
    }

    private func section(_ title: String, @ViewBuilder rows: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
            rows().font(.callout)
        }
    }

    /// Every note at once, or some of them. The box shows a dash for some.
    private var memory: some View {
        HStack {
            let copied = notes.count(where: \.copied)
            Toggle(sources: $notes, isOn: \.copied) {
                Text(notes.count == 1 ? "Copy the memory note “\(notes[0].id)”"
                    : copied == 0 || copied == notes.count ? "Copy \(notes.count) memory notes"
                    : "Copy \(copied) of \(notes.count) memory notes")
                    .lineLimit(1).truncationMode(.middle)
            }.help("The project it leaves keeps them.")
            if notes.count > 1 {
                Spacer()
                Button("Choose…") { choosesNotes = true }.buttonStyle(.link)
                    .popover(isPresented: $choosesNotes, arrowEdge: .trailing) {
                        ScrollView {
                            VStack(alignment: .leading, spacing: 6) {
                                ForEach($notes) { $note in
                                    Toggle(isOn: $note.copied) { Text(note.id).lineLimit(1).truncationMode(.middle) }
                                        .help(note.id)
                                }
                            }.padding(12).frame(maxWidth: .infinity, alignment: .leading)
                        }.frame(width: 260, height: min(CGFloat(notes.count) * 24 + 20, 300))
                    }
            }
        }.font(.callout)
    }

    private func row(_ text: String, symbol: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Image(systemName: symbol).frame(width: 18).foregroundStyle(.secondary).accessibilityHidden(true)
            Text(text)
        }
    }

    static func symbol(_ kind: String) -> String {
        switch kind {
        case "instructions": "doc.text"
        case "settings": "gearshape"
        case "mcp": "puzzlepiece.extension"
        case "memory": "note.text"
        default: "circle"
        }
    }

    static func title(_ kind: String) -> String {
        switch kind {
        case "instructions": "Instructions"
        case "settings": "Settings"
        case "mcp": "MCP server"
        case "memory": "Memory"
        default: kind
        }
    }

    /// Where an item comes from, without what its name says already.
    static func place(_ item: FolderMove.Item) -> String {
        switch item.kind {
        case "memory": title(item.kind)
        case "instructions", "settings": short((item.path as NSString).deletingLastPathComponent)
        default: short(item.path)
        }
    }

    static func name(_ path: String) -> String { (path as NSString).lastPathComponent }

    static func short(_ path: String) -> String {
        path.isEmpty ? "unknown folder" : SessionStatus.abbreviatedPath(path, home: FileManager.default.homeDirectoryForCurrentUser.path)
    }

    static func explanation(_ session: SessionStatus) -> String {
        "aims restarts \(SessionsSection.toolTitle(session.tool)) there as soon as the session is idle (after the current turn). "
            + "Text typed into it but not sent yet is lost."
    }
}
