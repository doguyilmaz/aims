import Foundation
import Observation
import UsageCore

@MainActor @Observable
final class HealthModel {
    private(set) var report: DoctorReport?
    private(set) var error: String?
    private(set) var isBusy = false
    private(set) var terminalActions: Set<DoctorReport.Action> = []
    private(set) var updatingProviders: Set<String> = []
    private(set) var updateErrors: [String: String] = [:]
    private var pendingBridgeRepairs: Set<String> = []
    private var lastReportAt: ContinuousClock.Instant?
    private var generation = 0
    private var recheckPending = false
    private let run: @MainActor ([String], Set<Int32>) async throws -> Data
    private let runProviderUpdate: @MainActor (DoctorReport.Check.Update) async throws -> Void
    private let openInTerminal: @MainActor ([String], String?) async throws -> Void

    init(
        run: @escaping @MainActor ([String], Set<Int32>) async throws -> Data,
        openInTerminal: @escaping @MainActor ([String], String?) async throws -> Void,
        runProviderUpdate: @escaping @MainActor (DoctorReport.Check.Update) async throws -> Void
    ) {
        self.run = run
        self.openInTerminal = openInTerminal
        self.runProviderUpdate = runProviderUpdate
    }

    var needsAttention: Bool { report?.needsAttention == true }

    func reset() {
        generation += 1
        report = nil
        lastReportAt = nil
        error = nil
        isBusy = false
        recheckPending = false
        pendingBridgeRepairs.removeAll()
        updateErrors.removeAll()
    }

    // Launch and opening the guide often happen together. Reuse the just-read
    // local report without throttling explicit rechecks or account changes.
    func refreshForGuide() async {
        if let lastReportAt, ContinuousClock.now < lastReportAt.advanced(by: .seconds(2)) { return }
        await refresh()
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

    func updateProvider(_ id: String) async {
        guard let update = report?.check(id + "/binary")?.update, update.executable.hasPrefix("/"),
            !update.arguments.isEmpty, update.latest == nil || update.isAvailable,
            updatingProviders.insert(id).inserted else { return }
        let generation = self.generation
        updateErrors[id] = nil
        defer { updatingProviders.remove(id) }
        do {
            try await runProviderUpdate(update)
        } catch {
            if generation == self.generation {
                updateErrors[id] = switch error {
                case UsageError.commandFailed(let code, nil): "The updater exited with status \(code)."
                case UsageError.timedOut: "The updater timed out."
                default: error.localizedDescription
                }
            }
        }
        if generation == self.generation {
            pendingBridgeRepairs.insert(id)
            await recheckAfterChange()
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
            let pendingBridgeRepairs = self.pendingBridgeRepairs
            var report = try await read(arguments)
            if pendingBridgeRepairs.contains(where: { report.check("bridge/" + $0 + "/native") != nil }) {
                report = try await read(["doctor", "--fix", "--bridge-only", "--json"])
            }
            try Task.checkCancellation()
            guard generation == self.generation else { return }
            self.pendingBridgeRepairs.subtract(pendingBridgeRepairs)
            self.report = report
            lastReportAt = .now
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
