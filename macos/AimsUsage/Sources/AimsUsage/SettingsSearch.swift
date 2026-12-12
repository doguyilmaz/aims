import SwiftUI

/// A local index of actions. No account data or CLI calls are needed to search.
struct SettingsTopic: Identifiable, Equatable {
    let page: SettingsPage
    let title: String
    private let keywords: String
    var target: SettingsTarget?
    var id: String { title }

    init(_ page: SettingsPage, _ title: String, _ keywords: String, _ target: SettingsTarget? = nil) {
        self.target = target
        self.page = page
        self.title = title
        self.keywords = keywords
    }

    var location: String {
        if case let .provider(id) = target,
            let provider = ProviderInstallation.supported.first(where: { $0.id == id })
        {
            return page.path + " → " + provider.name
        }
        return page.path
    }

    static func catalog(loginItem: Bool, terminal: Bool, health: Bool, updates: Bool) -> [Self] {
        var topics: [Self] = []
        if loginItem {
            topics.append(Self(.general, "Open Aims Usage at login", "startup launch boot restart açılış başlangıç oturum otomatik başlat", .login))
        }
        topics += [
            Self(.general, "Show usage in the menu bar", "percent icon percentage menubar menü çubuğu kullanım", .menuBar),
            Self(.general, "Use slim scrollbars", "appearance scrolling kaydırma çubuğu", .scrollbars),
            Self(.general, "Refresh providers automatically", "quota check quotas rate frequency intervals cache manual sync dakika kota otomatik yenileme sıklığı", .refresh),
        ]
        if updates {
            topics.append(Self(.general, "Check for app updates", "automatically sparkle upgrade sürüm uygulama güncelleme", .updates))
        }
        topics += [
            Self(.providers, "Provider order and visibility", "show hide sort move install gizle göster sırala kurulum"),
            Self(.providers, "Dock account and usage window", "limit percentage quota 5h 7d weekly gösterge hesap kota windows limits"),
            Self(.placement, "Show Edge Dock", "enable disable sidebar turn off kenar göster kapat", .dock),
            Self(.placement, "Follow primary display", "monitor main screen ekran takip", .display),
            Self(.placement, "Screen edge", "left right sağ sol kenar", .edge),
            Self(.placement, "Dock size", "mini standard boyut küçük", .size),
            Self(.placement, "Vertical position", "center height konum yukarı aşağı hizala", .position),
            Self(.behavior, "Automatically hide Edge Dock", "hidden marker hover gizle işaretçi", .hide),
            Self(.behavior, "Pin Edge Dock", "always visible sabitle görünür", .pin),
            Self(.behavior, "Show used or remaining percentages", "values usage quota kalan yüzde kullanım", .percentages),
            Self(.behavior, "Reset alerts", "yellow red days thresholds reminder uyarı sıfırlama sarı kırmızı", .alerts),
            Self(.profiles, "Add account or sign in", "login log in profile hesap ekle giriş oturum"),
            Self(.profiles, "Account menu · default and rotation", "make pause resume switch active varsayılan hesap duraklat"),
            Self(.profiles, "Account menu · verify and limits", "threshold quota clear marks 5h 7d doğrula limit kota"),
            Self(.profiles, "Account menu · log out or remove", "logout delete folder purge çıkış sil kaldır"),
            Self(.switching, "Account choice and order", "failover rotation strategy soonest reset first priority hesap sırası geçiş"),
            Self(.switching, "Switch accounts at a usage limit", "failover global threshold 5h 7d quota automatic eşik kota otomatik geçiş"),
        ]
        if terminal {
            topics += [
                Self(.terminal, "Terminal command", "cli add aims link shell install komut kurulum"),
                Self(.terminal, "aims executable", "bundled binary cli path çalıştırılabilir dosya", .executable),
                Self(.terminal, "aims data folder", "aims_home config directory path veri klasörü dizin", .dataFolder),
                Self(.terminal, "Additional CLI folders", "path search homebrew npm provider missing not found yol klasör bulamıyor", .additionalPaths),
            ]
        }
        if health {
            topics += [
                Self(.tools, "Provider CLI updates", "upgrade version tools sürüm güncelleme"),
                Self(.checks, "Shell integration", "setup zsh bash fish hooks kurulum entegrasyon", .shell),
                Self(.checks, "Provider sign-in renewal", "login keepalive background hourly arka plan oturum yenileme", .renewal),
                Self(.checks, "Check sign-ins and repair issues", "doctor diagnostics fix shared links verify error hata tanılama onar"),
            ]
        }
        return topics
    }

    private static func words(_ text: String) -> [String] {
        text.folding(options: [.caseInsensitive, .diacriticInsensitive], locale: Locale(identifier: "en_US_POSIX"))
            .replacingOccurrences(of: "ı", with: "i")
            .split { !$0.isLetter && !$0.isNumber }.map(String.init)
    }

    static func matches(_ query: String, in catalog: [Self]) -> [Self] {
        let terms = words(query)
        guard !terms.isEmpty else { return [] }
        let providers = ProviderInstallation.supported.filter { provider in
            terms.contains { $0.count >= 3 && (provider.id.hasPrefix($0) || provider.name.lowercased().hasPrefix($0)) }
        }
        let provider = providers.count == 1 ? providers.first : nil
        return catalog.compactMap { item -> (Self, Int)? in
            let title = words(item.title)
            let navigation = words(item.page.path)
            let aliases = words(item.keywords)
            var score = 0
            var matchesProvider = false
            for term in terms {
                if title.contains(term) { score += 5 }
                else if title.contains(where: { $0.hasPrefix(term) }) { score += 4 }
                else if navigation.contains(where: { $0.hasPrefix(term) }) { score += 3 }
                else if aliases.contains(where: { $0.hasPrefix(term) }) { score += 2 }
                else if let provider, term.count >= 3,
                    (provider.id.hasPrefix(term) || provider.name.lowercased().hasPrefix(term)),
                    [.providers, .profiles, .tools, .switching].contains(item.page) || item.target == .refresh
                {
                    matchesProvider = true
                    score += item.page == .providers ? 2 : 1
                } else { return nil }
            }
            var result = item
            if matchesProvider, let provider, item.page != .general {
                result.target = .provider(provider.id)
            }
            return (result, score)
        }.sorted { $0.1 > $1.1 }.map(\.0)
    }
}

struct SettingsResults: View {
    let matches: [SettingsTopic]
    let selected: Int
    let open: (SettingsTopic) -> Void

    var body: some View {
        if matches.isEmpty {
            ContentUnavailableView("No matching settings", systemImage: "magnifyingglass",
                description: Text("Try “login”, “Dock” or “quota”."))
        } else {
            ScrollViewReader { scroll in
                ScrollView {
                    LazyVStack(spacing: 2) {
                        ForEach(Array(matches.enumerated()), id: \.element.id) { index, item in
                            Button { open(item) } label: {
                                HStack(spacing: 12) {
                                    Image(systemName: item.page.section.symbol)
                                        .foregroundStyle(item.page.section.tint).frame(width: 24)
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(item.title)
                                        Text(item.location).font(.caption).foregroundStyle(.secondary)
                                    }
                                    Spacer()
                                    Image(systemName: selected == index ? "return" : "chevron.right")
                                        .font(.caption).foregroundStyle(.secondary)
                                }
                                .padding(10).contentShape(Rectangle())
                                .background(Color.accentColor.opacity(selected == index ? 0.12 : 0), in: .rect(cornerRadius: 8))
                            }
                            .buttonStyle(.plain).id(index)
                        }
                    }.padding(.horizontal, 16)
                }.onChange(of: selected) { scroll.scrollTo(selected) }
                .onChange(of: matches) { scroll.scrollTo(0, anchor: .top) }
            }
        }
    }
}

enum SettingsTarget: Hashable {
    case login, menuBar, scrollbars, refresh, updates
    case dock, display, edge, size, position, hide, pin, percentages, alerts
    case executable, dataFolder, additionalPaths, shell, renewal
    case provider(String)
}

extension EnvironmentValues {
    @Entry var settingsHighlight: SettingsTarget? = nil
}

private struct SettingsHighlight: ViewModifier {
    @Environment(\.settingsHighlight) var highlight
    let target: SettingsTarget

    func body(content: Content) -> some View {
        content.overlay {
            if highlight == target {
                RoundedRectangle(cornerRadius: 6).stroke(Color.accentColor, lineWidth: 2)
                    .padding(-3).allowsHitTesting(false)
            }
        }.id(target)
    }
}

extension View {
    func settingsTarget(_ target: SettingsTarget) -> some View {
        modifier(SettingsHighlight(target: target))
    }
}
