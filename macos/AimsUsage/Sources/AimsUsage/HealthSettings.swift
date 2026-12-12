import SwiftUI

struct HealthSettings: View {
    let model: UsageModel
    @Binding var page: SettingsPage

    private var health: HealthModel { model.health }
    private var isPreview: Bool { model.fixtureURL != nil }

    var body: some View {
        Form {
            if isPreview {
                Text("Health checks are unavailable in preview.").foregroundStyle(.secondary)
            } else {
                controls
                if let error = health.error {
                    Label("Health check couldn’t finish", systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.orange).help(error)
                }
                if let report = health.report {
                    if page == .tools {
                        providersSection(report.providers)
                    } else {
                        let diagnostics = report.diagnostics
                        setupSection(report, showsVersion: diagnostics.isEmpty)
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
                                        HealthActionButton(check: check, health: health)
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
        }
        .formStyle(.grouped)
        .task {
            if !isPreview { await health.refresh() }
        }
        .task(id: health.report?.updatesPending) {
            if health.report?.updatesPending == true {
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
