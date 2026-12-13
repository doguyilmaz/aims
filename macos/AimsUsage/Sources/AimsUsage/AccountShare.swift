enum AccountShare: String, CaseIterable, Identifiable {
    case all, settings, none

    var id: Self { self }

    var title: String {
        switch self {
        case .all: "Settings and conversations"
        case .settings: "Settings only"
        case .none: "Keep separate"
        }
    }

    var detail: String {
        switch self {
        case .all: "Resume shared conversations when you switch accounts."
        case .settings: "Use shared settings with separate conversations."
        case .none: "Keep settings and conversations separate for this profile."
        }
    }
}
