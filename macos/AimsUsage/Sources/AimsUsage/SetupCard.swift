import SwiftUI

struct SetupCard: View {
    private typealias Step = UsageModel.SetupStep

    let model: UsageModel
    let report: DoctorReport
    let openGuide: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Button("Get started", systemImage: "sparkles", action: openGuide)
                    .buttonStyle(.link).font(.headline)
                Spacer()
                if canFinish {
                    Button("Done") { model.resetSetup() }
                } else {
                    Button("Skip setup") {
                        model.skipSetup()
                    }
                    .buttonStyle(.plain).foregroundStyle(.secondary)
                }
            }
            let providers = report.providers
            if providers.isEmpty {
                Text("Install a provider CLI or check where Aims looks for it.").foregroundStyle(.secondary)
                Button("Open setup guide", action: openGuide).buttonStyle(.borderedProminent)
            } else if !report.accountsAdded {
                ForEach(providers) { provider in
                    DoctorProviderRow(provider: provider, model: model, setup: true)
                }
            }
            if report.accountsAdded {
                Text("Profile saved. You can skip these integrations.").foregroundStyle(.secondary)
            }
            ForEach(providers.isEmpty ? [] : report.integrations) { integration in
                if let id = Step(rawValue: integration.id) {
                    step(id, integration.title, done: integration.isOn) {
                        HStack {
                            Text(integration.summary).foregroundStyle(.secondary)
                            HealthActionButton(check: integration.check, health: model.health)
                        }
                    }
                }
            }
            if let error = model.health.error {
                Label("Health check couldn’t finish", systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.orange).font(.caption).help(error)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(14)
        .background(.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 10))
        .controlSize(.small)
        .onAppear {
            if report.profileCount == 0 && !model.setupInProgress { model.setupInProgress = true }
        }
    }

    private var canFinish: Bool {
        report.accountsAdded && report.integrations.allSatisfy { integration in
            integration.isOn || Step(rawValue: integration.id).map(model.skippedSetupSteps.contains) == true
        }
    }

    private func step<Content: View>(
        _ id: Step, _ title: String, done: Bool = false, @ViewBuilder content: () -> Content
    ) -> some View {
        let isSkipped = !done && model.skippedSetupSteps.contains(id)
        return VStack(alignment: .leading, spacing: 5) {
            HStack {
                Label(title, systemImage: done ? "checkmark.circle.fill" : isSkipped ? "minus.circle" : "circle")
                    .foregroundStyle(isSkipped ? .secondary : .primary)
                Spacer()
                if !done {
                    Button(isSkipped ? "Undo" : "Skip") {
                        if isSkipped {
                            model.skippedSetupSteps.remove(id)
                        } else {
                            model.skippedSetupSteps.insert(id)
                        }
                    }
                    .buttonStyle(.plain).foregroundStyle(.secondary)
                    .accessibilityLabel(isSkipped ? "Undo skip for \(title)" : "Skip \(title)")
                }
            }
            if !isSkipped { content() }
        }
    }
}
