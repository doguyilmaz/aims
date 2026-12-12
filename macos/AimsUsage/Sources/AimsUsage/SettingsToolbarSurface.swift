import SwiftUI

/// The toolbar items hide their system backplate so search and refresh
/// can each keep their shape, including while editing or refreshing.
struct SettingsToolbarSurface<S: InsettableShape>: ViewModifier {
    let shape: S
    var interactive = false
    var focused = false
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.isEnabled) private var enabled

    func body(content: Content) -> some View {
        surface(content)
            .overlay {
                if focused {
                    shape.strokeBorder(Color.accentColor, lineWidth: 2).allowsHitTesting(false)
                } else if contrast == .increased || reduceTransparency {
                    shape.strokeBorder(.primary.opacity(contrast == .increased ? 0.5 : 0.2))
                        .allowsHitTesting(false)
                }
            }
            .contentShape(shape)
    }

    @ViewBuilder private func surface(_ content: Content) -> some View {
        if reduceTransparency {
            content.background(Color(nsColor: .controlBackgroundColor), in: shape)
        } else if #available(macOS 26, *) {
            content.glassEffect(.regular.interactive(interactive && enabled), in: shape)
        } else {
            content.background(.quaternary.opacity(0.65), in: shape)
                .overlay {
                    if contrast != .increased && !focused {
                        shape.strokeBorder(.primary.opacity(0.12)).allowsHitTesting(false)
                    }
                }
        }
    }
}
