import Foundation
import Observation
import UsageCore

@MainActor @Observable
final class UsageModel {
    let updater = AppUpdater()
    let analytics = AnalyticsStore()
    var snapshot: UsageSnapshot? {
        didSet {
            summaryDate = Date()
            presentationDidChange?()
        }
    }
    var presentationDidChange: (@MainActor () -> Void)?
    var providerOrder: [String] {
        didSet {
            pathDefaults.set(providerOrder, forKey: "providerOrder")
            presentationDidChange?()
        }
    }
    var quotaOrder: QuotaOrder {
        didSet {
            pathDefaults.set(quotaOrder.rawValue, forKey: "quotaOrder")
            refreshDisplayOrder()
        }
    }
    var quotaPeriod: QuotaPeriod {
        didSet {
            pathDefaults.set(quotaPeriod.rawValue, forKey: "quotaPeriod")
            refreshDisplayOrder()
        }
    }

    // Freeze positions only. A new snapshot must still replace the readings.
    enum Interaction { case dock, peek, options, overview, providers }
    private var interactions: Set<Interaction> = []
    private var heldOrder: [String]?

    func holdOrder(_ reason: Interaction, _ active: Bool) {
        if active {
            if interactions.isEmpty && quotaOrder != .manual { heldOrder = rankedProviders.map(\.id) }
            interactions.insert(reason)
        } else if interactions.remove(reason) != nil, interactions.isEmpty {
            heldOrder = nil
        }
    }

    private func refreshDisplayOrder() {
        heldOrder = interactions.isEmpty || quotaOrder == .manual ? nil : rankedProviders.map(\.id)
        presentationDidChange?()
    }

    func orderingBasis(_ provider: UsageProvider) -> (row: UsageRow, point: QuotaPoint)? {
        guard error == nil else { return nil }
        return quotaOrder.best(in: provider, account: dockAccount(for: provider), period: quotaPeriod, now: summaryDate)
    }

    private var rankedProviders: [UsageProvider] {
        guard quotaOrder != .manual else { return orderedProviders }
        return orderedProviders.map { ($0, orderingBasis($0)?.point) }
            .sorted { quotaOrder.precedes($0.1, $1.1) }.map(\.0)
    }

    var presentedProviders: [UsageProvider] {
        guard let heldOrder else { return rankedProviders }
        return orderedProviders.sorted {
            (heldOrder.firstIndex(of: $0.id) ?? .max) < (heldOrder.firstIndex(of: $1.id) ?? .max)
        }
    }

    /// Providers the user hid from the menu, overview and Edge Dock. Display-only: aims still fetches them.
    var hiddenProviders: Set<String> {
        didSet {
            pathDefaults.set(hiddenProviders.sorted(), forKey: "hiddenProviders")
            presentationDidChange?()
        }
    }
    /// Discovered providers in the user's order, including those switched off in Settings.
    var orderedProviders: [UsageProvider] { snapshot?.displayProviders(order: providerOrder) ?? [] }
    var displayProviders: [UsageProvider] {
        presentedProviders.filter { !hiddenProviders.contains($0.id) }
    }
    /// True when usage loaded with providers but the user hid all of them.
    var allProvidersHidden: Bool { displayProviders.isEmpty && !orderedProviders.isEmpty }
    @ObservationIgnored var settingsOpened = false
    /// Settings section to show the next time the Settings window appears.
    var requestedSettingsSection: UsageSettingsSection?

    func isProviderHidden(_ id: String) -> Bool { hiddenProviders.contains(id) }

    func setProvider(_ id: String, hidden: Bool) {
        if hidden { hiddenProviders.insert(id) } else { hiddenProviders.remove(id) }
    }

    func moveProviders(from source: IndexSet, to destination: Int) {
        guard quotaOrder == .manual else { return }
        var ids = orderedProviders.map(\.id)
        ids.move(fromOffsets: source, toOffset: destination)
        let discovered = Set(ids)
        var remaining = ids[...]
        let reordered = providerOrder.map { id in
            discovered.contains(id) ? remaining.popFirst() ?? id : id
        }
        providerOrder = reordered + remaining
    }
    var dockVisibilityDidChange: (@MainActor (Bool) -> Void)?
    var dockConfigurationDidChange: (@MainActor () -> Void)?
    var dockPositionDidChange: (@MainActor () -> Void)?
    var dockBehaviorDidChange: (@MainActor () -> Void)?
    var dockTile: DockTile.ID? {
        didSet { holdOrder(.peek, dockTile != nil) }
    }
    var dockProvider: String? {
        get { dockTile?.providerID }
        set { dockTile = newValue.map { DockTile.ID(providerID: $0) } }
    }
    @ObservationIgnored var dockScrollOffset: CGFloat = 0
    @ObservationIgnored var dockDidScroll: (() -> Void)?
    var dockPeekPinned = false
    private(set) var showInDock: Bool
    private(set) var dockIconFailed = false

    func restoreDockIcon(apply: (Bool) -> Bool) {
        dockIconFailed = !apply(showInDock)
        if dockIconFailed { showInDock.toggle() }
    }

    func setDockIcon(_ visible: Bool, apply: (Bool) -> Bool) {
        dockIconFailed = !apply(visible)
        guard !dockIconFailed else { return }
        showInDock = visible
        pathDefaults.set(visible, forKey: "showInDock")
    }

    var showDockTokens: Bool {
        didSet { pathDefaults.set(showDockTokens, forKey: "showDockTokens") }
    }
    var dockDisplays: [DockDisplay] = []
    var edgeDockDisplay = DockDisplaySelection(savedValue: UserDefaults.standard.string(forKey: "edgeDockDisplay")) {
        didSet {
            UserDefaults.standard.set(edgeDockDisplay.id, forKey: "edgeDockDisplay")
            dockConfigurationDidChange?()
        }
    }
    var edgeDockPinned: Bool {
        didSet {
            pathDefaults.set(edgeDockPinned, forKey: "edgeDockPinned")
            dockBehaviorDidChange?()
        }
    }
    var edgeDockSecondLimit: DockSecondLimit {
        didSet { pathDefaults.set(edgeDockSecondLimit.rawValue, forKey: "edgeDockSecondLimit") }
    }
    var edgeDockValueMode: DockValueMode {
        didSet { pathDefaults.set(edgeDockValueMode.rawValue, forKey: "edgeDockValueMode") }
    }
    private var edgeDockWindowFocus =
        UserDefaults.standard.dictionary(forKey: "edgeDockWindowFocus") as? [String: String] ?? [:]
    {
        didSet { UserDefaults.standard.set(edgeDockWindowFocus, forKey: "edgeDockWindowFocus") }
    }
    private var edgeDockAccountFocus: [String: String] {
        didSet {
            pathDefaults.set(edgeDockAccountFocus, forKey: "edgeDockAccountFocus")
        }
    }
    var edgeDockResetThresholds = DockResetThresholds.remembered(in: .standard) {
        didSet {
            UserDefaults.standard.set(edgeDockResetThresholds.yellowDays, forKey: "edgeDockResetYellowDays")
            UserDefaults.standard.set(edgeDockResetThresholds.redDays, forKey: "edgeDockResetRedDays")
        }
    }

    private var verticalPosition: Double
    private var horizontalPosition: Double
    private var stripLift: Double
    var edgeDockLift: Double {
        get { stripLift }
        set { moveStrip(to: CGPoint(x: horizontalPosition, y: newValue), save: true) }
    }

    @ObservationIgnored private(set) var movingStrip = false

    func moveStrip(to position: CGPoint, save: Bool) {
        movingStrip = true
        horizontalPosition = EdgeDockLayout.normalizedPosition(position.x)
        stripLift = EdgeDockLayout.normalizedPosition(position.y)
        if save { finishStripMove() }
        dockPositionDidChange?()
    }

    // A disappearing display can interrupt the drag before mouseUp. Persist the
    // last position without triggering a layout pass while tearing down the Dock.
    func finishStripMove() {
        guard movingStrip else { return }
        movingStrip = false
        pathDefaults.set(horizontalPosition, forKey: "edgeDockHorizontalPosition")
        pathDefaults.set(stripLift, forKey: "edgeDockLift")
    }

    var edgeDockPosition: Double {
        get { edgeDockStyle.horizontal ? horizontalPosition : verticalPosition }
        set {
            let position = EdgeDockLayout.normalizedPosition(newValue)
            if edgeDockStyle.horizontal {
                horizontalPosition = position
                pathDefaults.set(position, forKey: "edgeDockHorizontalPosition")
            } else {
                verticalPosition = position
                pathDefaults.set(position, forKey: "edgeDockPosition")
            }
            dockPositionDidChange?()
        }
    }
    var edgeDockSide = EdgeDockSide(rawValue: UserDefaults.standard.string(forKey: "edgeDockSide") ?? "") ?? .right {
        didSet {
            UserDefaults.standard.set(edgeDockSide.rawValue, forKey: "edgeDockSide")
            dockConfigurationDidChange?()
        }
    }
    var edgeDockStyle: EdgeDockStyle {
        didSet {
            finishStripMove()
            pathDefaults.set(edgeDockStyle.rawValue, forKey: "edgeDockStyle")
            dockConfigurationDidChange?()
        }
    }
    var edgeDockSpacing: EdgeDockSpacing {
        didSet {
            pathDefaults.set(edgeDockSpacing.rawValue, forKey: "edgeDockSpacing")
            if edgeDockFloating { dockConfigurationDidChange?() }
        }
    }
    private var floatingOverrides: [String: Bool]
    func floats(_ style: EdgeDockStyle) -> Bool {
        floatingOverrides[style.rawValue] ?? style.floatsByDefault
    }
    var edgeDockFloating: Bool {
        get { floats(edgeDockStyle) }
        set {
            floatingOverrides[edgeDockStyle.rawValue] = newValue == edgeDockStyle.floatsByDefault ? nil : newValue
            pathDefaults.set(floatingOverrides, forKey: "edgeDockFloatingOverrides")
            dockConfigurationDidChange?()
        }
    }
    var edgeDockExpanded: Bool {
        didSet {
            pathDefaults.set(edgeDockExpanded, forKey: "edgeDockExpanded")
            dockConfigurationDidChange?()
        }
    }
    var edgeDockOpaque: Bool {
        didSet {
            pathDefaults.set(edgeDockOpaque, forKey: "edgeDockOpaque")
            dockConfigurationDidChange?()
        }
    }
    var edgeDockReduceMotion: Bool {
        didSet { pathDefaults.set(edgeDockReduceMotion, forKey: "edgeDockReduceMotion") }
    }
    var dockMetrics: DockMetrics {
        DockMetrics(
            style: edgeDockStyle, size: edgeDockSize, wide: edgeDockExpanded || dockProvider != nil,
            floatingOverride: edgeDockFloating, lift: stripLift, spacing: edgeDockSpacing)
    }
    var edgeDockSize: EdgeDockSize {
        didSet {
            pathDefaults.set(edgeDockSize.rawValue, forKey: "edgeDockSize")
            dockConfigurationDidChange?()
        }
    }
    var edgeDockAutoHide = UserDefaults.standard.object(forKey: "edgeDockAutoHide") as? Bool ?? true {
        didSet {
            UserDefaults.standard.set(edgeDockAutoHide, forKey: "edgeDockAutoHide")
            dockBehaviorDidChange?()
        }
    }
    var edgeDockMarkerStyle = EdgeDockMarkerStyle(
        savedValue: UserDefaults.standard.string(forKey: "edgeDockMarkerStyle"))
    {
        didSet {
            UserDefaults.standard.set(edgeDockMarkerStyle.rawValue, forKey: "edgeDockMarkerStyle")
            dockConfigurationDidChange?()
        }
    }
    var edgeDockEnabled = UserDefaults.standard.object(forKey: "edgeDockEnabled") as? Bool ?? true {
        didSet {
            UserDefaults.standard.set(edgeDockEnabled, forKey: "edgeDockEnabled")
            dockVisibilityDidChange?(edgeDockEnabled)
        }
    }
    var error: String?
    private(set) var summaryDate = Date()
    var isRefreshing = false
    var overviewPresentation: UsageOverviewPresentation = .hidden {
        didSet {
            if !overviewPresentation.isVisible { holdOrder(.overview, false) }
            if overviewPresentation != oldValue { dockBehaviorDidChange?() }
            if overviewPresentation.isVisible && !oldValue.isVisible { readHistoryIfDue() }
        }
    }
    /// The overview and standard Dock details share the last 14 days of each window.
    /// Cached reads include history at most every `historyInterval`.
    private(set) var history = UsageHistory.empty
    static let historyInterval: Duration = .seconds(15 * 60)
    private var lastHistoryRead: ContinuousClock.Instant?
    private var historyDue: Bool {
        lastHistoryRead.map { ContinuousClock.now >= $0.advanced(by: Self.historyInterval) } ?? true
    }
    private(set) var configHome: String
    private(set) var additionalPaths: String
    private let pathDefaults: UserDefaults
    var setupSkipped: Bool {
        didSet { pathDefaults.set(setupSkipped, forKey: "setupSkipped") }
    }
    var skippedSetupSteps: Set<SetupStep> {
        didSet { pathDefaults.set(skippedSetupSteps.map(\.rawValue).sorted(), forKey: "skippedSetupSteps") }
    }
    var setupInProgress: Bool {
        didSet { pathDefaults.set(setupInProgress, forKey: "setupInProgress") }
    }

    enum SetupStep: String {
        case tools, accounts, shell, keepalive
    }

    func skipSetup() {
        setupInProgress = false
        setupSkipped = true
    }

    func resetSetup() {
        skippedSetupSteps = []
        setupInProgress = false
        setupSkipped = false
    }

    @ObservationIgnored lazy var health = HealthModel(
        run: { [weak self] arguments, statuses in
            guard let self else { throw CancellationError() }
            return try await self.runBundledAims(arguments, additionalSuccessStatuses: statuses)
        },
        openInTerminal: { [weak self] arguments, executable in
            guard let self else { throw CancellationError() }
            let command = if let executable {
                AccountTerminalCommand(
                    executable: URL(fileURLWithPath: executable), arguments: arguments,
                    configHome: self.configHome, additionalPaths: self.additionalPaths)
            } else {
                try self.terminalLoginCommand(arguments)
            }
            let script = try await command.open()
            try await AccountTerminalCommand.waitForExit(script)
        },
        runProviderUpdate: { [weak self] update in
            guard let self else { throw CancellationError() }
            let executable: URL
            let arguments: [String]
            if self.isDemo {
                guard let bundled = self.bundledExecutable else { throw UsageError.missingCLI }
                executable = bundled
                arguments = ["demo-provider-update", update.executable] + update.arguments
            } else {
                executable = URL(fileURLWithPath: update.executable)
                arguments = update.arguments
            }
            _ = try await UsageCommand(combinesOutput: true, timeout: .seconds(900)).run(
                executable: executable, arguments: arguments, configHome: self.configHome,
                additionalPaths: self.additionalPaths)
        })
    private var command: UsageCommand?
    private var shuttingDown = false
    private var retryProviderRefreshAt: ContinuousClock.Instant?
    private var providerFailures = 0
    private var providerRefreshError: String?
    private let previewFixture: URL?
    private let commandRunner: (@MainActor ([String]) async throws -> Data)?

    init(
        configHomeOverride: String? = nil, pathDefaults: UserDefaults = .standard,
        previewFixture: URL? = nil, commandRunner: (@MainActor ([String]) async throws -> Data)? = nil
    ) {
        self.pathDefaults = pathDefaults
        self.previewFixture = previewFixture
        quotaOrder = QuotaOrder(rawValue: pathDefaults.string(forKey: "quotaOrder") ?? "") ?? .manual
        quotaPeriod = QuotaPeriod(rawValue: pathDefaults.string(forKey: "quotaPeriod") ?? "") ?? .long
        edgeDockAccountFocus = pathDefaults.dictionary(forKey: "edgeDockAccountFocus") as? [String: String] ?? [:]
        providerOrder = pathDefaults.stringArray(forKey: "providerOrder") ?? []
        hiddenProviders = Set(pathDefaults.stringArray(forKey: "hiddenProviders") ?? [])
        edgeDockSecondLimit = DockSecondLimit(rawValue: pathDefaults.string(forKey: "edgeDockSecondLimit") ?? "") ?? .off
        edgeDockValueMode = DockValueMode(rawValue: pathDefaults.string(forKey: "edgeDockValueMode") ?? "") ?? .used
        edgeDockPinned = pathDefaults.bool(forKey: "edgeDockPinned")
        verticalPosition = EdgeDockLayout.normalizedPosition(
            pathDefaults.object(forKey: "edgeDockPosition") as? Double ?? 0.5)
        stripLift = EdgeDockLayout.normalizedPosition(pathDefaults.double(forKey: "edgeDockLift"))
        horizontalPosition = EdgeDockLayout.normalizedPosition(
            pathDefaults.object(forKey: "edgeDockHorizontalPosition") as? Double ?? 0.5)
        edgeDockStyle = EdgeDockStyle(rawValue: pathDefaults.string(forKey: "edgeDockStyle") ?? "") ?? .rings
        edgeDockSpacing = EdgeDockSpacing(rawValue: pathDefaults.string(forKey: "edgeDockSpacing") ?? "") ?? .balanced
        floatingOverrides = pathDefaults.dictionary(forKey: "edgeDockFloatingOverrides") as? [String: Bool] ?? [:]
        edgeDockExpanded = pathDefaults.bool(forKey: "edgeDockExpanded")
        edgeDockOpaque = pathDefaults.bool(forKey: "edgeDockOpaque")
        edgeDockReduceMotion = pathDefaults.bool(forKey: "edgeDockReduceMotion")
        edgeDockSize = EdgeDockSize(rawValue: pathDefaults.string(forKey: "edgeDockSize") ?? "") ?? .standard
        showInDock = pathDefaults.bool(forKey: "showInDock")
        showDockTokens = pathDefaults.object(forKey: "showDockTokens") as? Bool ?? true
        setupSkipped = pathDefaults.bool(forKey: "setupSkipped")
        let skippedSteps = pathDefaults.stringArray(forKey: "skippedSetupSteps") ?? []
        skippedSetupSteps = Set(skippedSteps.compactMap(SetupStep.init(rawValue:)))
        setupInProgress = pathDefaults.bool(forKey: "setupInProgress")
        automaticRefresh = pathDefaults.object(forKey: "automaticRefresh") as? Bool ?? true
        additionalPaths = pathDefaults.string(forKey: "additionalPaths") ?? ""
        executablePath = pathDefaults.string(forKey: "executablePath") ?? ""
        self.commandRunner = commandRunner
        if Self.demoBundle {
            configHome = Bundle.main.bundleURL.deletingLastPathComponent().appendingPathComponent("data").path
            additionalPaths = ""
            executablePath = ""
            automaticRefresh = false
            return
        }
        if let configHomeOverride {
            configHome = configHomeOverride
            return
        }
        let stored = pathDefaults.string(forKey: "configHome")
        configHome = stored ?? ProcessInfo.processInfo.environment["AIMS_HOME"] ?? ""
        if stored == nil && !configHome.isEmpty { pathDefaults.set(configHome, forKey: "configHome") }
    }

    /// Duo always shows both limits, so the setting does not change it.
    var dockSecondLimit: DockSecondLimit { edgeDockStyle == .dual ? .off : edgeDockSecondLimit }

    var autoLimitHint: String {
        "With All, Auto limit shows the available account or pool with the most remaining quota for the period."
    }

    func dockSummary(for provider: UsageProvider, now: Date, tile: DockTile? = nil) -> DockSummary {
        let focus = dockFocus(for: provider.id)
        let selection = tile?.id.account ?? dockAccount(for: provider)
        let account: DockAccountFocus = selection == .split ? .all : selection
        let ranked: (row: UsageRow, point: QuotaPoint)?
        if focus != .automatic || error != nil {
            ranked = nil
        } else if account == .all {
            ranked = QuotaOrder.most.best(in: provider, account: account, period: quotaPeriod, now: now)
        } else {
            ranked = quotaOrder.best(in: provider, account: account, period: quotaPeriod, now: summaryDate)
        }
        return DockSummary(
            provider: provider, now: now, globalError: error, focus: focus, valueMode: edgeDockValueMode,
            account: account, deadlines: snapshot?.resetDeadlines ?? [],
            resetThresholds: edgeDockResetThresholds, ranked: ranked,
            secondLimit: dockSecondLimit, splitMonogram: tile?.monogram)
    }

    func dockFocus(for providerID: String) -> DockWindowFocus {
        DockWindowFocus(savedValue: edgeDockWindowFocus[providerID])
    }

    func dockAccount(for provider: UsageProvider) -> DockAccountFocus {
        guard DockAccountFocus.supports(provider) else { return .all }
        let account = DockAccountFocus(savedValue: edgeDockAccountFocus[provider.id])
        return account == .split && !account.canChoose(in: provider) ? .all : account
    }

    func switchDockAccount(on tile: DockTile) {
        if let account = tile.id.account {
            setDockAccount(account, for: tile.provider)
        } else {
            cycleDockAccount(for: tile.provider)
        }
    }

    func cycleDockAccount(for provider: UsageProvider) {
        let current = dockAccount(for: provider)
        guard current.canChoose(in: provider) else { return }
        let options = DockAccountFocus.options(for: provider, including: current).filter { $0 != .split }
        let next = options.drop(while: { $0 != current }).dropFirst().first ?? .all
        setDockAccount(next, for: provider)
    }

    func setDockAccount(_ account: DockAccountFocus, for provider: UsageProvider) {
        guard DockAccountFocus.supports(provider) else { return }
        let previous = dockAccount(for: provider)
        if account == .split {
            guard account.canChoose(in: provider) else { return }
            edgeDockAccountFocus[provider.id] = account.id
        } else if account == .all {
            edgeDockAccountFocus.removeValue(forKey: provider.id)
        } else if case .account(let id) = account, !id.isEmpty {
            edgeDockAccountFocus[provider.id] = account.id
        }
        if previous == .split || account == .split { dockBehaviorDidChange?() }
    }

    func setDockFocus(_ focus: DockWindowFocus, for providerID: String) {
        if focus == .automatic {
            edgeDockWindowFocus.removeValue(forKey: providerID)
        } else {
            edgeDockWindowFocus[providerID] = focus.id
        }
    }

    func applyPaths(configHome: String, additionalPaths: String, executablePath: String) async -> Bool {
        guard !isRefreshing, !shuttingDown, fixtureURL == nil, !isDemo else { return false }
        isRefreshing = true
        defer {
            isRefreshing = false
            command = nil
        }
        do {
            let home = FileManager.default.homeDirectoryForCurrentUser.path
            let selectedHome = try UsageEnvironment.homePath(configHome, homeDirectory: home)
            if !selectedHome.isEmpty {
                var isDirectory: ObjCBool = false
                guard FileManager.default.fileExists(atPath: selectedHome, isDirectory: &isDirectory),
                    isDirectory.boolValue
                else { throw UsageError.missingDataFolder }
            }
            _ = try UsageEnvironment.make(
                base: [:], homeDirectory: home, aimsHome: selectedHome, additionalPaths: additionalPaths)
            let candidate = try await loadSnapshot(
                live: false, configHome: selectedHome, additionalPaths: additionalPaths, executablePath: executablePath,
                history: true)
            try Task.checkCancellation()
            analytics.reset()
            if selectedHome != self.configHome { sessions = nil }
            self.configHome = selectedHome
            self.additionalPaths = additionalPaths
            self.executablePath = executablePath
            pathDefaults.set(selectedHome, forKey: "configHome")
            pathDefaults.set(additionalPaths, forKey: "additionalPaths")
            pathDefaults.set(executablePath, forKey: "executablePath")
            snapshot = candidate
            keepHistory(of: candidate)
            providerRefreshError = nil
            error = nil
            providerFailures = 0
            retryProviderRefreshAt = nil
            health.reset()
            if fixtureURL == nil { await health.refresh() }
            return true
        } catch is CancellationError {
            return false
        } catch {
            self.error = error.localizedDescription
            return false
        }
    }

    func shutdown() async {
        shuttingDown = true
        await command?.cancelAndWait()
    }
    var automaticRefresh: Bool {
        didSet { pathDefaults.set(automaticRefresh, forKey: "automaticRefresh") }
    }
    var showMenuPercent = UserDefaults.standard.object(forKey: "showMenuPercent") as? Bool ?? true {
        didSet { UserDefaults.standard.set(showMenuPercent, forKey: "showMenuPercent") }
    }
    private(set) var executablePath: String

    private static let demoBundle = Bundle.main.object(forInfoDictionaryKey: "AimsUsageDemo") as? Bool == true
    var isDemo: Bool { Self.demoBundle }

    var fixtureURL: URL? {
        if isDemo { return nil }
        if let previewFixture { return previewFixture }
        if let path = ProcessInfo.processInfo.environment["AIMS_USAGE_FIXTURE"] { return URL(fileURLWithPath: path) }
        if Bundle.main.object(forInfoDictionaryKey: "AimsUsagePreview") as? Bool == true {
            return Bundle.main.url(forResource: "usage-preview", withExtension: "json")
        }
        return nil
    }

    /// aims status --json in the preview build, or AIMS_STATUS_FIXTURE.
    var statusFixtureURL: URL? {
        if isDemo { return nil }
        if let path = ProcessInfo.processInfo.environment["AIMS_STATUS_FIXTURE"] { return URL(fileURLWithPath: path) }
        if Bundle.main.object(forInfoDictionaryKey: "AimsUsagePreview") as? Bool == true {
            return Bundle.main.url(forResource: "status-preview", withExtension: "json")
        }
        return nil
    }

    /// aims sessions --json in the preview build, or AIMS_SESSIONS_FIXTURE.
    var sessionsFixtureURL: URL? {
        if isDemo { return nil }
        if let path = ProcessInfo.processInfo.environment["AIMS_SESSIONS_FIXTURE"] { return URL(fileURLWithPath: path) }
        if Bundle.main.object(forInfoDictionaryKey: "AimsUsagePreview") as? Bool == true {
            return Bundle.main.url(forResource: "sessions-preview", withExtension: "json")
        }
        return nil
    }

    var menuSummary: String? { menuReading?.label(in: edgeDockValueMode) }

    var menuReading: MenuSummary? {
        guard showMenuPercent else { return nil }
        return MenuSummary.highest(snapshot: snapshot, now: summaryDate, globalError: error, hidden: hiddenProviders)
    }

    @ObservationIgnored private var sessions: SessionsModel?

    /// The open sessions the dashboard lists, made on first use.
    func sessionsModel() -> SessionsModel {
        if let sessions { return sessions }
        let sourceHome = configHome
        let made =
            sessionsFixtureURL.map { SessionsModel.preview(sessions: $0, status: statusFixtureURL) }
            ?? SessionsModel { [weak self] arguments in
                guard let self, self.configHome == sourceHome else { throw CancellationError() }
                return try await self.runAims(arguments)
            }
        sessions = made
        return made
    }

    func run() async {
        await readSnapshot(live: false, preserveRefreshError: false)
        if automaticRefresh && fixtureURL == nil { await refresh(force: false) }
        var tick = ContinuousClock.now
        while !Task.isCancelled {
            tick = max(tick.advanced(by: .seconds(60)), .now)
            do { try await Task.sleep(until: tick, clock: .continuous) } catch { return }
            summaryDate = Date()
            if automaticRefresh && fixtureURL == nil && providerRefreshDue {
                await refresh(force: false)
            } else {
                await reloadCached()
            }
        }
    }

    var providerRefreshInterval: Duration {
        .seconds(min(60 * (1 << providerFailures), 600))
    }

    var providerRefreshDue: Bool {
        retryProviderRefreshAt.map { ContinuousClock.now >= $0 } ?? true
    }

    // Other aims sessions/status hooks may update caches between API polls.
    // A local read must not clear a failed real request's error indication.
    func reloadCached() async { await readSnapshot(live: false, preserveRefreshError: true) }

    func reloadAccountUsage() async {
        lastHistoryRead = nil
        await reloadCached()
    }

    func refresh(force: Bool = true) async {
        await readSnapshot(live: true, force: force, preserveRefreshError: false)
    }

    func refresh(provider: String) async {
        await readSnapshot(live: true, provider: provider, preserveRefreshError: false)
    }

    /// Opening a panel with trends requests a cached read only if its history is due.
    func readHistoryIfDue() {
        guard historyDue, !isRefreshing, !shuttingDown else { return }
        Task { await reloadCached() }
    }

    func keepHistory(of reading: UsageSnapshot) {
        var history = reading.history ?? .empty
        history.asOf = reading.generatedAt
        self.history = history
        lastHistoryRead = .now
    }

    private func readSnapshot(live: Bool, provider: String? = nil, force: Bool = false, preserveRefreshError: Bool) async {
        guard !isRefreshing, !shuttingDown else { return }
        isRefreshing = true
        defer {
            isRefreshing = false
            command = nil
        }
        // A quota refresh stays as it was; the history comes with a cached read.
        let readsHistory = historyDue && !(live && provider == nil)
        do {
            let reading = try await loadSnapshot(
                live: live, provider: provider, configHome: configHome, additionalPaths: additionalPaths,
                executablePath: executablePath, history: readsHistory, force: force)
            try Task.checkCancellation()
            snapshot = reading
            if readsHistory { keepHistory(of: reading) }
            if live && provider == nil {
                providerFailures = 0
                retryProviderRefreshAt = nil
            }
            if !preserveRefreshError { providerRefreshError = nil }
            error = providerRefreshError
        } catch is CancellationError {
        } catch {
            if live { providerRefreshError = error.localizedDescription }
            if live && provider == nil {
                providerFailures = min(providerFailures + 1, 4)
                retryProviderRefreshAt = ContinuousClock.now.advanced(by: providerRefreshInterval)
            }
            self.error = error.localizedDescription
        }
    }

    private func loadSnapshot(
        live: Bool, provider: String? = nil, configHome: String, additionalPaths: String, executablePath: String,
        history: Bool = false, force: Bool = false
    ) async throws -> UsageSnapshot {
        if commandRunner == nil, let fixtureURL {
            let data = try Data(contentsOf: fixtureURL)
            if ProcessInfo.processInfo.environment["AIMS_USAGE_FIXTURE"] == nil {
                return try UsageSnapshot.decodePreview(data, now: Date())
            }
            return try UsageSnapshot.decode(data)
        }
        // `aims usage <provider> --json` reports only that provider, so the full snapshot is read afterwards from cache.
        if let provider {
            _ = try await runCommand(
                ["usage", provider, "--refresh", "--json"], configHome: configHome, additionalPaths: additionalPaths,
                executablePath: executablePath)
            try Task.checkCancellation()
        }
        let arguments = ["usage", "--json"] + (live && provider == nil ? ["--refresh"] : [])
        let extra = force ? ["--force"] : history ? ["--history"] : []
        do {
            let data = try await runCommand(
                arguments + extra, configHome: configHome, additionalPaths: additionalPaths,
                executablePath: executablePath, reportsErrors: force)
            return try UsageSnapshot.decode(data)
        } catch UsageError.commandFailed(_, let message)
            where history || (force && message?.contains("unknown flag: --force") == true)
        {
            try Task.checkCancellation()
            let data = try await runCommand(
                arguments, configHome: configHome, additionalPaths: additionalPaths, executablePath: executablePath)
            return try UsageSnapshot.decode(data)
        }
    }

    func addReminder(provider: String, row: String, label: String, at: Date) async -> Bool {
        await changeReminder([
            "usage", "reset", "add", provider, row, "--label", label, "--at", at.ISO8601Format(), "--json",
        ])
    }

    func removeReminder(id: String) async {
        _ = await changeReminder(["usage", "reset", "remove", id, "--json"])
    }

    private func changeReminder(_ arguments: [String]) async -> Bool {
        guard !isRefreshing, !shuttingDown, fixtureURL == nil else { return false }
        isRefreshing = true
        defer {
            isRefreshing = false
            command = nil
        }
        do {
            let data = try await runCommand(
                arguments, configHome: configHome, additionalPaths: additionalPaths, executablePath: executablePath)
            try Task.checkCancellation()
            snapshot = try UsageSnapshot.decode(data)
            error = providerRefreshError
            return true
        } catch is CancellationError {
            return false
        } catch {
            self.error = error.localizedDescription
            return false
        }
    }

    /// Runs another aims command with the paths the user chose, beside the usage reads.
    func runAims(_ arguments: [String]) async throws -> Data {
        if let commandRunner { return try await commandRunner(arguments) }
        return try await UsageCommand(reportsErrors: true).run(
            executable: executable(at: executablePath), arguments: arguments, configHome: configHome,
            additionalPaths: additionalPaths)
    }

    private func runBundledAims(_ arguments: [String], additionalSuccessStatuses: Set<Int32>) async throws -> Data {
        if let commandRunner { return try await commandRunner(arguments) }
        guard let bundledExecutable else { throw UsageError.missingCLI }
        return try await UsageCommand(reportsErrors: true, additionalSuccessStatuses: additionalSuccessStatuses).run(
            executable: bundledExecutable, arguments: arguments, configHome: configHome, additionalPaths: additionalPaths)
    }

    private func runCommand(
        _ arguments: [String], configHome: String, additionalPaths: String, executablePath: String,
        reportsErrors: Bool = false
    ) async throws -> Data {
        if let commandRunner { return try await commandRunner(arguments) }
        let command = UsageCommand(reportsErrors: reportsErrors)
        self.command = command
        return try await command.run(
            executable: executable(at: executablePath), arguments: arguments, configHome: configHome,
            additionalPaths: additionalPaths)
    }

    func terminalLoginCommand(_ arguments: [String]) throws -> AccountTerminalCommand {
        guard let bundledExecutable else { throw UsageError.missingCLI }
        return AccountTerminalCommand(
            executable: bundledExecutable, arguments: arguments, configHome: configHome, additionalPaths: additionalPaths)
    }

    private var bundledExecutable: URL? {
        guard let bundled = Bundle.main.url(forResource: "aims", withExtension: nil),
            FileManager.default.isExecutableFile(atPath: bundled.path)
        else { return nil }
        return bundled
    }

    private func executable(at executablePath: String) throws -> URL {
        if !executablePath.isEmpty {
            guard executablePath.hasPrefix("/"), FileManager.default.isExecutableFile(atPath: executablePath) else {
                throw UsageError.missingCLI
            }
            return URL(fileURLWithPath: executablePath)
        }
        if let bundledExecutable { return bundledExecutable }
        for path in ["/opt/homebrew/bin/aims", "/usr/local/bin/aims"]
        where FileManager.default.isExecutableFile(atPath: path) { return URL(fileURLWithPath: path) }
        throw UsageError.missingCLI
    }
}
