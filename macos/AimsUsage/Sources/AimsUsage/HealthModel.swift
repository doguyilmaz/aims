import Foundation
import Observation

@MainActor @Observable
final class HealthModel {
    private(set) var report: DoctorReport?
    private(set) var error: String?
    private(set) var isBusy = false
    private(set) var terminalActions: Set<DoctorReport.Action> = []
    private var generation = 0
    private var recheckPending = false
    private let run: @MainActor ([String], Set<Int32>) async throws -> Data
    private let openInTerminal: @MainActor ([String], String?) async throws -> Void

    init(
        run: @escaping @MainActor ([String], Set<Int32>) async throws -> Data,
        openInTerminal: @escaping @MainActor ([String], String?) async throws -> Void
    ) {
        self.run = run
        self.openInTerminal = openInTerminal
    }

    var needsAttention: Bool { report?.needsAttention == true }

    func reset() {
        generation += 1
        report = nil
        error = nil
        isBusy = false
        recheckPending = false
    }

    func refresh(checkLogins: Bool = false) async {
        await update(checkLogins: checkLogins)
    }

    func recheckAfterChange() async {
        if isBusy {
            recheckPending = true
        } else {
            await refresh()
        }
    }

    func perform(_ action: DoctorReport.Action) async {
        switch action {
        case .background(let arguments):
            await update(repair: arguments)
        case .terminal(let arguments, let executable):
            guard terminalActions.insert(action).inserted else { return }
            defer { terminalActions.remove(action) }
            do {
                try await openInTerminal(arguments, executable)
                await recheckAfterChange()
            } catch is CancellationError {
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private func update(repair: [String]? = nil, checkLogins: Bool = false) async {
        guard !isBusy else { return }
        let generation = self.generation
        isBusy = true
        error = nil
        defer {
            if generation == self.generation {
                isBusy = false
                if recheckPending {
                    recheckPending = false
                    Task { await refresh() }
                }
            }
        }

        var repairError: String?
        if let repair {
            do {
                if repair == ["doctor", "--fix"] {
                    _ = try await read(repair + ["--json"])
                } else {
                    _ = try await run(repair, [])
                }
            } catch is CancellationError {
                return
            } catch {
                repairError = error.localizedDescription
            }
        }

        guard generation == self.generation else { return }
        do {
            let arguments = ["doctor", "--json"] + (checkLogins ? ["--logins"] : [])
            let report = try await read(arguments)
            try Task.checkCancellation()
            guard generation == self.generation else { return }
            self.report = report
            error = repairError
        } catch is CancellationError {
        } catch {
            guard generation == self.generation else { return }
            self.error = error.localizedDescription
        }
    }

    private func read(_ arguments: [String]) async throws -> DoctorReport {
        let data = try await run(arguments, [1])
        guard !data.isEmpty else { throw CocoaError(.fileReadUnknown) }
        return try JSONDecoder().decode(DoctorReport.self, from: data)
    }
}
