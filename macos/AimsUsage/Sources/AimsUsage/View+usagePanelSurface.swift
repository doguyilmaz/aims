import SwiftUI

extension EnvironmentValues {
    @Entry var dockOpaque = false
}

extension View {
    func dockPresentation(_ model: UsageModel) -> some View {
        environment(\.dockOpaque, model.edgeDockOpaque)
            .transaction { transaction in
                if model.edgeDockReduceMotion {
                    transaction.disablesAnimations = true
                    transaction.animation = nil
                }
            }
    }

    func usagePanelSurface<S: Shape>(in shape: S) -> some View {
        modifier(UsagePanelSurface(shape: shape))
    }
}
