import SwiftUI
import UsageCore

struct DockAccountSelector: View {
    @Bindable var model: UsageModel
    let provider: UsageProvider
    var label: String?
    @Environment(\.controlSize) private var controlSize
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var hovered: DockAccountFocus?
    private var isMini: Bool { controlSize == .mini }

    var body: some View {
        let selected = model.dockAccount(for: provider)
        let options = DockAccountFocus.options(for: provider, including: selected)
        HStack(spacing: isMini ? 6 : 8) {
            Text(label ?? ProviderStyle.rowNoun(provider).capitalized).font(.system(size: isMini ? 10 : 11)).foregroundStyle(.secondary)
            ViewThatFits(in: .horizontal) {
                if options.count <= 5 {
                    let chip = Capsule(style: .circular)
                    HStack(spacing: 4) {
                        ForEach(options) { account in
                            Button {
                                model.setDockAccount(account, for: provider)
                            } label: {
                                Text(account.title(in: provider)).font(
                                    .system(size: isMini ? 10 : 11, weight: selected == account ? .semibold : .regular)
                                )
                                .lineLimit(1).fixedSize().padding(.horizontal, isMini ? 7 : 8).padding(
                                    .vertical, isMini ? 3 : 4
                                )
                                .background(
                                    selected == account
                                        ? ProviderStyle.tint(provider.id).opacity(0.2) : Color.primary.opacity(hovered == account ? 0.12 : 0.05),
                                    in: chip
                                )
                                .overlay(
                                    chip.strokeBorder(Color.primary.opacity(selected == account ? 0.2 : 0.07), lineWidth: 1))
                            }
                            .buttonStyle(.plain)
                            .onHover { inside in
                                if inside { hovered = account } else if hovered == account { hovered = nil }
                            }
                            .accessibilityLabel(
                                "\(ProviderStyle.title(provider)) Dock account, \(account.title(in: provider))"
                            )
                            .accessibilityAddTraits(selected == account ? .isSelected : [])
                            .help(help(for: account))
                        }
                    }.fixedSize()
                    .animation(reduceMotion ? nil : .easeOut(duration: 0.12), value: selected)
                    .animation(reduceMotion ? nil : .easeOut(duration: 0.1), value: hovered)
                }
                Picker(
                    "\(ProviderStyle.title(provider)) Dock account",
                    selection: Binding(
                        get: { model.dockAccount(for: provider) },
                        set: { model.setDockAccount($0, for: provider) })
                ) {
                    ForEach(options) { account in
                        Text(account.menuTitle(in: provider)).tag(account)
                    }
                }
                .labelsHidden().pickerStyle(.menu).help(help(for: selected))
            }.frame(height: isMini ? 24 : 28)
        }
    }

    private func help(for account: DockAccountFocus) -> String {
        switch account {
        case .all: model.autoLimitHint
        case .split: "Show a separate indicator for each account or pool."
        case .account(let id): "Show \(id) usage in Edge Dock. This is a display preference."
        }
    }
}
