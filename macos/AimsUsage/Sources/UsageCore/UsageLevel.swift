/// The warning colour a window earns.
public enum UsageLevel: Sendable {
    case normal
    case near
    case critical

    /// The snapshot carries no failover threshold, so the app uses the aims default.
    public static let threshold: Double = 95
}
