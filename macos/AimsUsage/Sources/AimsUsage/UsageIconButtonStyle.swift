import SwiftUI

struct UsageIconButtonStyle: ButtonStyle {
    var selected = false
    var hovered = false
    var tint: Color?
    var width: CGFloat = 24
    var height: CGFloat = 24
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        let engaged = enabled && (hovered || configuration.isPressed)
        let foreground: AnyShapeStyle =
            if let tint { AnyShapeStyle(tint) } else if selected { AnyShapeStyle(.tint) } else {
                AnyShapeStyle(engaged ? Color.primary : .secondary)
            }
        let opacity = !enabled ? 0 : configuration.isPressed ? 0.14 : hovered ? 0.08 : 0
        configuration.label
            .foregroundStyle(foreground)
            .frame(width: width, height: height)
            .background(Color.primary.opacity(opacity), in: RoundedRectangle(cornerRadius: 6))
            .background(.tint.opacity(selected && enabled ? 0.16 : 0), in: RoundedRectangle(cornerRadius: 6))
            .contentShape(RoundedRectangle(cornerRadius: 6))
            .opacity(enabled ? 1 : 0.4)
            .animation(reduceMotion || configuration.isPressed ? nil : .easeOut(duration: 0.12), value: hovered)
    }
}
