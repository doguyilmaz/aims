enum AccountShare: String, CaseIterable, Identifiable {
    case all, settings, none

    var id: Self { self }

    var title: String {
        switch self {
        case .all: "Everything"
        case .settings: "Settings only"
        case .none: "Nothing"
        }
    }

    var detail: String {
        switch self {
        case .all: "Share settings and conversations with other accounts."
        case .settings: "Share settings and keep conversations separate."
        case .none: "Keep settings and conversations separate."
        }
    }
}
