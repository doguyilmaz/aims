import SwiftUI

enum GettingStartedStage: Equatable {
    case checking, unavailable, install, connect, configured

    init(_ report: DoctorReport?, failed: Bool = false) {
        guard !failed, let report else {
            self = failed ? .unavailable : .checking
            return
        }
        if report.profileCount == nil { self = .unavailable }
        else if report.providers.isEmpty { self = .install }
        else if report.accountsAdded || report.hasNativeAccount { self = .configured }
        else { self = .connect }
    }

    var symbol: String {
        switch self {
        case .checking: "magnifyingglass"
        case .unavailable: "exclamationmark.triangle.fill"
        case .install: "arrow.down.circle"
        case .connect: "person.crop.circle.badge.plus"
        case .configured: "person.2"
        }
    }

    var shouldIntroduce: Bool { self == .install || self == .connect || self == .unavailable }
}

extension UsageModel {
    func shouldPresentGuide(firstLaunch: Bool, pinned: Bool) -> Bool {
        firstLaunch && !pinned && !setupSkipped && fixtureURL == nil &&
            GettingStartedStage(health.report, failed: health.error != nil).shouldIntroduce
    }
}

struct GettingStarted: View {
    let model: UsageModel
    let open: (SettingsPage) -> Void
    @State private var selection: String?
    private var stageColor: Color { stage == .unavailable ? .orange : .accentColor }
    private var preview: Bool { model.fixtureURL != nil }
    private var health: HealthModel { model.health }
    private var report: DoctorReport? { preview ? HealthSettings.previewReport : health.report }
    private var stage: GettingStartedStage {
        GettingStartedStage(report, failed: preview ? report == nil : health.error != nil)
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 13) {
                    Image(nsImage: AimsBrandMark.menuImage).resizable().scaledToFit()
                        .foregroundStyle(.white).frame(width: 28, height: 24)
                        .frame(width: 48, height: 48)
                        .background(LinearGradient(colors: [.indigo, .blue], startPoint: .topLeading,
                            endPoint: .bottomTrailing), in: .rect(cornerRadius: 13))
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 3) {
                        Text("Welcome to Aims").font(.title.weight(.semibold)).accessibilityAddTraits(.isHeader)
                        Text(subtitle)
                            .font(.callout).foregroundStyle(.secondary)
                    }
                    Spacer(minLength: 0)
                    if !preview && !model.setupSkipped && stage.shouldIntroduce {
                        Button("Skip setup") { model.skipSetup(); open(.general) }
                            .controlSize(.small).help("Hide the setup card. Get started remains in the sidebar.")
                    }
                }
                VStack(alignment: .leading, spacing: 12) {
                    HStack {
                        Image(systemName: stage.symbol)
                            .foregroundStyle(stageColor)
                            .accessibilityHidden(true)
                        Text(heading).font(.headline).accessibilityAddTraits(.isHeader)
                        Spacer()
                        if !preview {
                            if health.isBusy { ProgressView().controlSize(.small) }
                            Button("Recheck", systemImage: "arrow.clockwise") {
                                Task {
                                    await health.refresh()
                                    await model.reloadCached()
                                }
                            }.disabled(health.isBusy).controlSize(.small)
                            .help("Look for installed tools and local accounts without checking sign-ins.")
                        }
                    }
                    connection
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(stageColor.opacity(0.065), in: .rect(cornerRadius: 14))
                .overlay { RoundedRectangle(cornerRadius: 14).strokeBorder(stageColor.opacity(0.16)) }

                VStack(alignment: .leading, spacing: 9) {
                    HStack {
                        Text("Make it yours").font(.headline).accessibilityAddTraits(.isHeader)
                        Spacer()
                        Button(preview || model.isDemo ? "General settings" : "Open at login settings") { open(.general) }.buttonStyle(.link).font(.callout)
                    }
                    VStack(spacing: 0) {
                        route(.activity, "Local token history", "Optional tracking on this Mac. No prompts or replies are saved.")
                        Divider().padding(.leading, 49)
                        route(.placement, "Edge Dock", "See quotas at the screen edge and choose where the Dock appears.")
                        Divider().padding(.leading, 49)
                        route(.checks, "Terminal & sign-ins", "Review shell integration, sign-in renewal and account health.")
                    }
                    .background(.quaternary.opacity(0.45), in: .rect(cornerRadius: 12))
                }
            }
            .padding(20).frame(maxWidth: 700, alignment: .leading)
            .frame(maxWidth: .infinity)
        }
        .task {
            if !preview { await health.refreshForGuide() }
        }
    }

    private var subtitle: String {
        if preview { return "Preview data · No live changes" }
        if model.isDemo { return "Demo · Simulated providers and accounts" }
        return "Manage AI accounts and check usage from the menu bar."
    }

    private var heading: String {
        switch stage {
        case .checking: "Looking for providers…"
        case .unavailable: "Couldn’t check your setup"
        case .install: "Install a provider CLI"
        case .connect: "Connect your first account"
        case .configured: "Your accounts"
        }
    }

    @ViewBuilder private var connection: some View {
        switch stage {
        case .checking:
            Text("Checking this Mac for supported command-line tools.").foregroundStyle(.secondary)
        case .unavailable:
            Text(preview || model.isDemo ? "The sample setup report is unavailable." : "Check the Aims executable and data folder, then choose Recheck.")
                .help(health.error ?? "").foregroundStyle(.secondary)
            HStack {
                if !model.isDemo && !preview {
                    Button("Check paths") { open(.terminal) }.buttonStyle(.borderedProminent)
                }
                Button("Open Health") { open(.checks) }.buttonStyle(.link)
            }
        case .install:
            Text("Aims couldn’t find a supported command-line tool. Install one, then choose Recheck.")
                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 12) {
                Button("View providers") { open(.providers) }.buttonStyle(.borderedProminent)
                if !model.isDemo {
                    Button("Already installed? Check paths") { open(.terminal) }.buttonStyle(.link)
                }
            }
        case .connect:
            if let providers = report?.providers, let provider = providers.first(where: { $0.id == selection }) ?? providers.first {
                HStack(spacing: 6) {
                    ForEach(providers) { item in
                        let chosen = provider.id == item.id
                        Button { selection = item.id } label: {
                            ProviderMark(id: item.id, size: 19).frame(width: 40, height: 34)
                                .background(.background.opacity(chosen ? 0.9 : 0.3), in: .rect(cornerRadius: 8))
                                .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(chosen ? Color.accentColor : .clear, lineWidth: 1.5) }
                                .contentShape(Rectangle())
                        }.buttonStyle(.plain).help(item.title).accessibilityLabel(item.title)
                            .accessibilityAddTraits(chosen ? .isSelected : [])
                    }
                    Spacer()
                    Button("All providers") { open(.providers) }.buttonStyle(.link)
                }
                DoctorProviderRow(provider: provider, model: model, setup: true)
                    .id(provider.id).disabled(preview)
                if provider.nativeAccount != nil {
                    Text("Sign in through \(provider.title), then refresh usage from the menu bar.")
                        .font(.callout).foregroundStyle(.secondary)
                } else {
                    HStack {
                        Text("Continue in Terminal to sign in.").font(.callout).foregroundStyle(.secondary)
                        Spacer()
                        Button("Manage profiles") { open(.profiles) }.buttonStyle(.link)
                    }
                }
            }
        case .configured:
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 4) {
                    let count = report?.profileCount ?? 0
                    let providers = report?.providers.filter { $0.accountNames?.isEmpty == false || $0.nativeAccount?.signedIn == true } ?? []
                    Text(count == 0 ? "Native sign-in found" : count == 1 ? "1 saved profile" : "\(count) saved profiles")
                        .font(.title3.weight(.medium))
                    if !providers.isEmpty {
                        HStack(spacing: 8) {
                            ForEach(providers) { provider in
                                ProviderMark(id: provider.id, size: 17)
                                    .help(provider.title).accessibilityLabel(provider.title)
                            }
                        }
                        .padding(.vertical, 3)
                    }
                    Text("Check sign-in status in Health.").font(.callout).foregroundStyle(.secondary)
                }
                Spacer()
                Button(report?.accountsAdded == true ? "Manage profiles" : "View accounts") { open(.profiles) }
                    .buttonStyle(.borderedProminent)
            }
        }
    }

    private func route(_ page: SettingsPage, _ title: String, _ subtitle: String) -> some View {
        Button { open(page) } label: {
            HStack(spacing: 12) {
                SettingsGlyph(page: page)
                VStack(alignment: .leading, spacing: 3) {
                    Text(title).fontWeight(.medium)
                    Text(subtitle).font(.callout).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
                Image(systemName: "chevron.right").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
            }
            .multilineTextAlignment(.leading)
            .padding(.horizontal, 14).padding(.vertical, 11).contentShape(Rectangle())
        }
        .buttonStyle(.plain).help(page.path)
    }
}
