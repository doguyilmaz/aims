import SwiftUI

struct QuotaOrderPicker: View {
    @Bindable var model: UsageModel

    var body: some View {
        HStack(spacing: 8) {
            Label("Order", systemImage: "arrow.up.arrow.down")
                .labelStyle(.titleAndIcon).lineLimit(1).fixedSize()
            Spacer(minLength: 4)
            Picker("Provider order", selection: $model.quotaOrder) {
                ForEach(QuotaOrder.allCases, id: \.self) { order in Text(order.title).tag(order) }
            }.labelsHidden().fixedSize()
            if model.quotaOrder != .manual {
                Picker("Quota period", selection: $model.quotaPeriod) {
                    ForEach(QuotaPeriod.allCases, id: \.self) { period in Text(period.title).tag(period) }
                }.labelsHidden().fixedSize()
                    .help("Weekly or monthly uses the weekly limit first, then monthly if no weekly limit exists.")
            }
        }
        .help("Shared by Providers, the overview, Edge Dock and Capacity. Manual restores your saved order. Account switching is unchanged.")
    }
}
