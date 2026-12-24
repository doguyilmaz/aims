import SwiftUI
import UsageCore

struct UsageReadingDetails: View {
    enum LabelStyle { case info, banked, compactBanked }
    let provider: UsageProvider
    let row: UsageRow
    let now: Date
    let remaining: String?
    var labelStyle: LabelStyle = .info
    var limits: OpenCodeLimits?
    @Environment(\.locale) private var locale
    @State private var presented = false
    @State private var hovered = false

    private var error: String? { row.actionableError ?? provider.error }

    var body: some View {
        Button {
            presented.toggle()
        } label: {
            if labelStyle != .info, let balance = row.bankedResets {
                HStack(spacing: 3) {
                    UsageControlSymbol(icon: .bankedReset, pointSize: 11)
                    Text(labelStyle == .banked ? "\(balance.available) banked" : "\(balance.available)")
                }
                .font(.system(size: 11)).foregroundStyle(ProviderStyle.tint(provider.id)).fixedSize()
            } else {
                UsageControlSymbol(icon: error != nil ? .warning : .info, pointSize: 12)
                    .foregroundStyle(error != nil ? Color.orange : hovered || presented ? .accentColor : .secondary)
                    .frame(width: 18, height: 18).contentShape(Rectangle())
            }
        }
        .buttonStyle(.plain)
        .background(Color.primary.opacity(hovered || presented ? 0.08 : 0), in: RoundedRectangle(cornerRadius: 5))
        .onHover { hovered = $0 }
        .help(error ?? row.rateLimitHelp(at: now) ?? "Reading details and banked resets for \(row.name)")
        .accessibilityLabel(
            "\(labelStyle == .info ? "Details" : "Banked resets") for \(ProviderStyle.title(provider)) \(row.name)"
        )
        .popover(isPresented: $presented) {
            ScrollView {
                VStack(alignment: .leading, spacing: 10) {
                    Text("\(ProviderStyle.title(provider)) · \(ProviderStyle.accountName(row))")
                        .font(.system(size: 13, weight: .semibold))
                    if let plan = row.plan { Text(plan).foregroundStyle(.secondary) }
                    if provider.id == "opencode", let limits = limits ?? OpenCodeLimits(row: row) {
                        Text(limits.help).foregroundStyle(.secondary)
                    }
                    if let remaining {
                        Text(remaining).fontWeight(.medium).textSelection(.enabled)
                    }
                    if let detail = row.detail ?? row.amount?.usedLabel(locale: locale) {
                        Text(detail).textSelection(.enabled)
                    }
                    if let models = row.sharedModels {
                        Text(models).textSelection(.enabled)
                    }
                    Text(
                        row.observedAt.map { "Reported \($0.formatted(date: .abbreviated, time: .shortened))" }
                            ?? "Observation time not reported"
                    )
                    .foregroundStyle(.secondary)
                    if let error {
                        Text(error).foregroundStyle(.orange).textSelection(.enabled)
                    } else if let wait = row.rateLimitHelp(at: now) {
                        Text(wait).foregroundStyle(.secondary).textSelection(.enabled)
                    }
                    if provider.id == "codex" || row.bankedResets != nil {
                        Divider()
                        ResetInventoryView(balance: row.bankedResets)
                    }
                }
                .font(.system(size: 12))
                .lineLimit(nil)
                .fixedSize(horizontal: false, vertical: true)
                .padding(16).frame(maxWidth: .infinity, alignment: .leading)
            }.frame(width: 290).frame(maxHeight: 360)
                .scrollIndicators(.automatic)
        }
    }
}

struct ResetAlertDetails: View {
    let provider: UsageProvider
    let row: UsageRow
    let alert: DockResetAlert
    let now: Date
    @Environment(\.colorScheme) private var colorScheme
    @State private var presented = false

    var body: some View {
        let note = alert.note(now: now)
        Button {
            presented.toggle()
        } label: {
            UsageControlSymbol(icon: alert.deadline.kind == .signIn ? .signIn : .warning, pointSize: 11)
                .foregroundStyle(DockResetBadge.rowTint(alert.tone, colorScheme: colorScheme)).fixedSize()
        }
        .buttonStyle(.plain)
        .help(note)
        .accessibilityLabel(note)
        .popover(isPresented: $presented) {
            VStack(alignment: .leading, spacing: 10) {
                Text("\(ProviderStyle.title(provider)) · \(ProviderStyle.accountName(row))")
                    .font(.system(size: 13, weight: .semibold))
                Text(note).textSelection(.enabled)
                if alert.deadline.kind == .signIn {
                    Text("aims login \(provider.id) \(row.id)").monospaced().textSelection(.enabled)
                }
            }
            .font(.system(size: 12))
            .lineLimit(nil)
            .fixedSize(horizontal: false, vertical: true)
            .padding(16).frame(width: 290, alignment: .leading)
        }
    }
}
