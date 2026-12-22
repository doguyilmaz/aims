import SwiftUI

/// A local index of actions. No account data or CLI calls are needed to search.
struct SettingsTopic: Identifiable, Equatable {
    let page: SettingsPage
    let title: String
    private let keywords: String
    var target: SettingsTarget?
    var prefersTokens = false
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
            topics.append(Self(.general, "Open Aims Usage at login", "startup launch boot restart açılış başlangıç oturum otomatik başlat açılsın bilgisayar açılınca", .login))
        }
        topics += [
            Self(.welcome, "Get started", "onboarding welcome setup guide first steps new user kurulum ilk adımlar rehber hoş geldin"),
            Self(.general, "Show usage in the menu bar", "percent icon percentage menubar highest current visible menü çubuğu kullanım yüzde", .menuBar),
            Self(.general, "Refresh providers automatically", "quota checks quotas rate frequency intervals minimum time between cache manual sync minutes dakika kota otomatik yenileme sıklığı süre kontrol yenileniyor often", .refresh),
        ]
        if updates {
            topics.append(Self(.general, "Check for app updates", "automatically sparkle upgrade sürüm uygulama güncelleme", .updates))
        }
        topics += [
            Self(.activity, "Tokens and activity", "analytics usage kullanım günlük daily credits kredi models projects sessions apps orchestrators uygulamalar cache API equivalent heatmap calendar takvim year yıllık github maliyet harcama geçmiş gizlilik kaldır privacy"),
            Self(.capacity, "Account capacity", "analytics quota balance remaining sort limit order reset weekly monthly daily sırala haftalık aylık günlük bakiye kalan forecast pace live agents timeline switches hesap geçiş kota hız"),
            Self(.budgets, "Budgets and subscriptions", "analytics fees plan credits renewal alerts budget notification abonelik bütçe kredi uyarı"),
            Self(.providers, "Request a provider", "support github issue destek"),
            Self(.providers, "Provider order and visibility", "auto order least most remaining reset soonest quota weekly monthly daily manual sıralama kalan haftalık aylık günlük show hide sort move reorder install gizle göster sırala kurulum taşı değiştir"),
            Self(.providers, "Dock account and limit", "usage window auto limit all accounts split pools percentage quota 5h 7d weekly gösterge hesap kota windows limits"),
            Self(.placement, "Show Edge Dock", "enable disable sidebar turn off kenar göster kapat", .dock),
            Self(.general, "Show Aims in the macOS Dock", "dock icon app switcher command tab ⌘tab simge simgesi göster gizle uygulama", .macDock),
            Self(.placement, "Follow primary display", "monitor main screen fixed disconnected ekran takip", .display),
            Self(.placement, "Screen edge", "left right sağ sol kenar", .edge),
            Self(.placement, "Dock size", "mini standard boyut küçük", .size),
            Self(.placement, "Dock position", "vertical horizontal center height drag grip move sürükle konum yukarı aşağı hizala", .position),
            Self(.appearance, "Dock layout", "style orbit silk pulse tempo bloom mosaic spotlight duo ribbon horizon slim rings bars countdown grid dual timed focus horizontal strip adaptive thin row bottom ince halka yatay ikili görünüm düzen", .dockStyle),
            Self(.appearance, "Second limit", "bar inner ring weekly monthly short long gauge ikinci sınır", .secondLimit),
            Self(.appearance, "Placement for this layout", "edge floating attached gap spacing inset compact balanced spacious boşluk kenar yapışık ayrık aralık", .floating),
            Self(.appearance, "Keep Bloom expanded", "adaptive expand hover genişlet", .expanded),
            Self(.appearance, "Opaque surface", "glass material transparency contrast cam opak şeffaflık", .opaque),
            Self(.appearance, "Reduce motion", "animation hareket azalt", .motion),
            Self(.behavior, "Automatically hide Edge Dock", "hidden marker hover gizle işaretçi", .hide),
            Self(.behavior, "Pin Edge Dock", "always visible sabitle görünür", .pin),
            Self(.behavior, "Show used or remaining percentages", "values usage quota kalan yüzde kullanım", .percentages),
            Self(.behavior, "Show tokens and credits in Dock details", "hover pinned popover analytics heatmap hide token göster gizle sabit kullanım", .dockTokens),
            Self(.behavior, "Reset alerts", "yellow red days thresholds reminder uyarı sıfırlama sarı kırmızı gün", .alerts),
            Self(.profiles, "Filter profiles by name or email", "search needs attention find issues provider mail ara bul hesap sorun", .profileFilter),
            Self(.profiles, "Add account or sign in", "login log in profile hesap ekle giriş oturum"),
            Self(.profiles, "Account menu · default and rotation", "make pause resume switch active varsayılan hesap duraklat"),
            Self(.profiles, "Account menu · verify and limits", "threshold quota clear marks 5h 7d doğrula limit kota"),
            Self(.profiles, "Account menu · log out or remove", "logout delete folder purge çıkış sil kaldır"),
            Self(.switching, "Account choice and order", "failover rotation strategy soonest reset first priority next session chosen fallback hesap sırası geçiş oturum başlar"),
            Self(.switching, "Switch accounts at a usage limit", "failover global threshold 5h 7d quota automatic eşik kota otomatik geçiş", .thresholds),
            Self(.switching, "Go on in another tool when every account is limited", "failover handoff onward provider conversation continue wait reset codex claude başka araç sağlayıcı devret devam konuşma", .onwardTools),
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
                Self(.checks, "Check sign-ins and repair issues", "setup doctor diagnostics fix shared links verify error hata tanılama onar"),
            ]
        }
        return topics
    }

    private static func words(_ text: String) -> [String] {
        text.folding(options: [.caseInsensitive, .diacriticInsensitive], locale: Locale(identifier: "en_US_POSIX"))
            .replacingOccurrences(of: "ı", with: "i")
            .split { !$0.isLetter && !$0.isNumber }.map(String.init)
    }

    // Prefer literal matches. Retry conversational searches without filler,
    // keeping unknown words so an unrelated action can never win by default.
    private static let filler: Set<String> = [
        "how", "can", "do", "i", "the", "my", "to", "is", "where", "which", "does", "for", "please",
        "nasil", "nerede", "nereden", "hangi", "icin", "istiyorum", "bir", "ne", "kadar", "sik",
    ]

    static func matches(_ query: String, in catalog: [Self]) -> [Self] {
        let terms = words(query)
        guard !terms.isEmpty else { return [] }
        let direct = ranked(terms, in: catalog)
        guard direct.isEmpty else { return direct }
        let aliases = ["gizlenir": "gizle", "gizlerim": "gizle", "gizlemek": "gizle", "hesapla": "hesap",
                       "hesabi": "hesap", "sirasini": "sirala", "degistiririm": "degistir",
                       "kotasi": "kota", "kotasini": "kota", "guncellerim": "guncelleme"]
        let keywords = terms.filter { !filler.contains($0) }.map { aliases[$0] ?? $0 }
        guard !keywords.isEmpty, terms != keywords else { return [] }
        return ranked(keywords, in: catalog)
    }

    private static func ranked(_ terms: [String], in catalog: [Self]) -> [Self] {
        let providers = ProviderInstallation.supported.filter { provider in
            terms.contains { $0.count >= 3 && (provider.id.hasPrefix($0) || provider.name.lowercased().hasPrefix($0)) }
        }
        let provider = providers.count == 1 ? providers.first : nil
        let creditQuery = terms.contains { $0.count >= 3 && ("credits".hasPrefix($0) || "kredi".hasPrefix($0)) }
        let tokenQuery = terms.contains { $0.count >= 3 && "tokens".hasPrefix($0) }
        return catalog.compactMap { item -> (Self, Int)? in
            let title = words(item.title)
            let navigation = words(item.page.path)
            let aliases = words(item.keywords)
            var score = 0
            // Prefer the sidebar destination when a query names a group or page.
            // Otherwise "Providers" opens General and "Dock" opens Providers.
            let section = words(item.page.section.title)
            if terms == section || (terms.count == 1 && section.last == terms.first) {
                score += item.page == item.page.section.pages.first ? 6 : 3
            } else if terms == words(item.page.rawValue) || terms == navigation {
                score += 6
            }
            let analytics = item.page == .activity || item.page == .capacity
            if item.page == .activity, creditQuery, let provider, provider.id != "kiro" { return nil }
            var matchesProvider = false
            for term in terms {
                if title.contains(term) { score += 5 }
                else if title.contains(where: { $0.hasPrefix(term) }) { score += 4 }
                else if navigation.contains(where: { $0.hasPrefix(term) }) { score += 3 }
                else if aliases.contains(where: { $0.hasPrefix(term) }) { score += 2 }
                else if let provider, term.count >= 3,
                    (provider.id.hasPrefix(term) || provider.name.lowercased().hasPrefix(term)),
                    [.providers, .profiles, .tools, .switching].contains(item.page) || item.target == .refresh
                        || (analytics && terms.count > 1)
                {
                    matchesProvider = true
                    score += item.page == .providers ? 2 : 1
                } else { return nil }
            }
            var result = item
            if matchesProvider, let provider, item.page != .general {
                result.target = .provider(provider.id)
                result.prefersTokens = item.page == .activity && tokenQuery
            }
            return (result, score)
        }.sorted { $0.1 > $1.1 }.map(\.0)
    }
}

enum SettingsTarget: Hashable {
    case login, menuBar, macDock, refresh, updates, profileFilter, thresholds, onwardTools
    case dockStyle, secondLimit, floating, expanded, opaque, motion
    case dock, display, edge, size, position, hide, pin, percentages, dockTokens, alerts
    case executable, dataFolder, additionalPaths, shell, renewal
    case provider(String)
    case profile(String, String)
}

extension EnvironmentValues {
    @Entry var settingsHighlight: SettingsTarget? = nil
}

private struct SettingsHighlight: ViewModifier {
    @Environment(\.settingsHighlight) var highlight
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    let target: SettingsTarget

    func body(content: Content) -> some View {
        content.overlay {
            RoundedRectangle(cornerRadius: 8)
                .fill(Color.accentColor.opacity(0.07))
                .stroke(Color.accentColor, lineWidth: 1.5)
                .padding(-3)
                .opacity(highlight == target ? 1 : 0)
                .animation(reduceMotion ? nil : .easeOut(duration: 0.18), value: highlight == target)
                .allowsHitTesting(false).accessibilityHidden(true)
        }.id(target)
    }
}

extension View {
    func settingsTarget(_ target: SettingsTarget) -> some View {
        modifier(SettingsHighlight(target: target))
    }
}
