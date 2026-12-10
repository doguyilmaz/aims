import SwiftUI

struct HealthStatusIcon: View {
    let status: DoctorReport.Status

    var body: some View {
        let (symbol, tint, title): (String, Color, String) = switch status {
        case .ok: ("checkmark.circle", .green.opacity(0.75), "OK")
        case .info: ("info.circle", .secondary, "Information")
        case .warn: ("exclamationmark.triangle.fill", .orange, "Warning")
        case .fail: ("xmark.circle.fill", .red, "Failed")
        }
        Image(systemName: symbol).foregroundStyle(tint).accessibilityLabel(title)
    }
}
