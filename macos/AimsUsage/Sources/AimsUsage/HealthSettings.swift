import SwiftUI

struct HealthSettings: View {
    let model: UsageModel
    @Binding var page: SettingsPage
    let showProfiles: (SettingsTarget) -> Void

    private var health: HealthModel { model.health }
    private var isPreview: Bool { model.fixtureURL != nil }

    static let previewReport: DoctorReport? = {
        guard Bundle.main.object(forInfoDictionaryKey: "AimsUsagePreview") as? Bool == true,
            let url = Bundle.main.url(forResource: "doctor-preview", withExtension: "json"),
            let data = try? Data(contentsOf: url) else { return nil }
        return try? JSONDecoder().decode(DoctorReport.self, from: data)
    }()

    var body: some View {
        Form {
            if isPreview {
                Text(Self.previewReport == nil ? "Health checks are unavailable in preview." :
                    "Preview data · Live checks and changes are disabled.")
                    .font(.callout).foregroundStyle(.secondary)
            } else {
                controls
                if let error = health.error {
                    Label("Health check couldn’t finish", systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.orange).help(error)
                }
            }
            if let report = isPreview ? Self.previewReport : health.report {
                if page == .tools {
                    providersSection(report.providers).disabled(isPreview)
                } else {
                    let diagnostics = report.diagnostics.filter { $0.status.needsAttention }
                        + report.diagnostics.filter { !$0.status.needsAttention }
                    setupSection(report, showsVersion: diagnostics.isEmpty).disabled(isPreview)
                    if !diagnostics.isEmpty {
                        let byTitle = Dictionary(grouping: diagnostics, by: \.diagnosticTitle)
                        Section {
                            ForEach(Array(diagnostics.enumerated()), id: \.offset) { _, check in
                                HStack {
                                    Label {
                                        VStack(alignment: .leading, spacing: 3) {
                                            Text(check.diagnosticTitle)
                                            if (byTitle[check.diagnosticTitle]?.count ?? 0) > 1 {
                                                Text(check.message)
                                                    .font(.caption).foregroundStyle(.secondary)
                                                    .lineLimit(2).truncationMode(.middle)
                                            }
                                        }
                                    } icon: {
                                        HealthStatusIcon(status: check.status)
                                    }
                                    .help(check.message)
                                    Spacer(minLength: 8)
                                    if let target = check.affectedProfile {
                                        Button("View profile") { showProfiles(target) }
                                            .buttonStyle(.link).controlSize(.small)
                                            .accessibilityLabel("View profile for \(check.diagnosticTitle)")
                                    }
                                    HealthActionButton(check: check, health: health).disabled(isPreview)
                                }
                            }
                        } header: {
                            Text("Check details")
                        } footer: {
                            versionFooter(report)
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .task {
            if !isPreview { await health.refresh() }
        }
        .task(id: health.report?.updatesPending) {
            if !isPreview, health.report?.updatesPending == true {
                guard (try? await Task.sleep(for: .seconds(5))) != nil else { return }
                await health.recheckAfterChange()
            }
        }
    }

    private var controls: some View {
        HStack {
            Button("Recheck") { Task { await health.refresh() } }
            Button("Check sign-ins") {
                page = .checks
                Task { await health.refresh(checkLogins: true) }
            }
            .help("Check whether accounts are signed in. This may access the keychain.")
            if health.report?.profileCount == 0 && model.setupSkipped {
                Button("Show setup again") { model.resetSetup() }
            }
            if health.isBusy { ProgressView().controlSize(.small).padding(.leading, 4) }
        }
        .disabled(health.isBusy)
    }

    private func providersSection(_ providers: [DoctorReport.Provider]) -> some View {
        Section("Providers") {
            if providers.isEmpty {
                Text("No supported providers found.").foregroundStyle(.secondary)
            }
            ForEach(providers) { provider in
                DoctorProviderRow(provider: provider, model: model).settingsTarget(.provider(provider.id))
            }
        }
    }

    private func setupSection(_ report: DoctorReport, showsVersion: Bool) -> some View {
        Section {
            ForEach(report.integrations) { integration in
                HStack {
                    HealthStatusIcon(status: integration.check.status)
                    Text(integration.title)
                    Spacer()
                    Text(integration.summary).foregroundStyle(.secondary)
                    HealthActionButton(check: integration.check, health: health)
                }.settingsTarget(integration.id == "keepalive" ? .renewal : .shell)
            }
        } header: {
            Text("Setup")
        } footer: {
            if showsVersion { versionFooter(report) }
        }
    }

    @ViewBuilder private func versionFooter(_ report: DoctorReport) -> some View {
        if let version = report.displayVersion, let fullVersion = report.aimsVersion {
            Text("aims \(version)").font(.caption).foregroundStyle(.secondary)
                .help("aims \(fullVersion)")
        }
    }
}
