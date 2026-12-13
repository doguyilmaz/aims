import Foundation

enum SettingsWindowMetrics {
    static let content = CGSize(width: 864, height: 638)
    static let sidebar: CGFloat = 184
    static let toolbarControlHeight: CGFloat = 32

    // Allow room for the toolbar and the window edges inside the visible desktop.
    static func size(on desktop: CGSize?) -> CGSize {
        guard let desktop, desktop.width > 0, desktop.height > 0 else { return content }
        return CGSize(width: min(content.width, max(1, desktop.width - 20)),
                      height: min(content.height, max(1, desktop.height - 72)))
    }
}
