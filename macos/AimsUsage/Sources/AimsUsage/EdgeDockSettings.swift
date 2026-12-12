import SwiftUI

struct EdgeDockSettings: View {
    @Bindable var model: UsageModel
    let behavior: Bool

    var body: some View {
        Form {
            if behavior {
                Section {
                    Toggle(isOn: $model.edgeDockAutoHide) {
                        SettingsRowLabel("Automatically hide", "eye.slash")
                    }.settingsTarget(.hide)
                    if model.edgeDockAutoHide {
                        HStack(alignment: .center) {
                            SettingsRowLabel("Hidden marker", "rectangle.righthalf.inset.filled")
                            Spacer()
                            EdgeDockMarkerPicker(model: model)
                        }
                    }
                    Toggle(isOn: $model.edgeDockPinned) {
                        SettingsRowLabel("Pin Edge Dock", "pin")
                    }.settingsTarget(.pin)
                } header: {
                    Text("Behavior")
                } footer: {
                    Text(
                        model.edgeDockPinned
                            ? "Pinned: the Dock stays visible."
                            : model.edgeDockAutoHide
                                ? "Hover over its edge marker to reveal the Dock." : "The Dock stays visible."
                    )
                }
                Section {
                    LabeledContent("Show percentages as") {
                        Picker("Show percentages as", selection: $model.edgeDockValueMode) {
                            ForEach(DockValueMode.allCases) { Text($0.title).tag($0) }
                        }.pickerStyle(.segmented).labelsHidden().settingsPickerSizing(width: 220)
                    }.settingsTarget(.percentages)
                } header: {
                    Text("Values")
                } footer: {
                    Text(
                        "Choose the account and limit window in Providers."
                    )
                }
                Section("Reset alerts") {
                    DockResetControls(model: model)
                }
            } else {
                Section {
                    Toggle(isOn: $model.edgeDockEnabled) {
                        SettingsRowLabel("Show Edge Dock", "sidebar.right")
                    }.settingsTarget(.dock)
                    DockDisplayPicker(model: model).settingsTarget(.display)
                    if !model.dockDisplays.isEmpty && !model.edgeDockDisplay.isConnected(in: model.dockDisplays) {
                        Text("Selected display is disconnected. Using the primary display until it reconnects.")
                            .foregroundStyle(.secondary)
                    }
                }
                Section {
                    LabeledContent("Screen edge") {
                        Picker("Screen edge", selection: $model.edgeDockSide) {
                            ForEach(EdgeDockSide.allCases) { Text($0.title).tag($0) }
                        }.pickerStyle(.segmented).labelsHidden().settingsPickerSizing(width: 220)
                    }.settingsTarget(.edge)
                    LabeledContent("Dock size") {
                        Picker("Dock size", selection: $model.edgeDockSize) {
                            ForEach(EdgeDockSize.allCases) { Text($0.title).tag($0) }
                        }.pickerStyle(.segmented).labelsHidden().settingsPickerSizing(width: 220)
                    }.settingsTarget(.size)
                    LabeledContent("Vertical position") {
                        HStack(spacing: 10) {
                            Slider(value: $model.edgeDockPosition, in: 0...1) {
                                Text("Vertical position")
                            } minimumValueLabel: {
                                Image(systemName: "arrow.up.to.line")
                            } maximumValueLabel: {
                                Image(systemName: "arrow.down.to.line")
                            }
                            .labelsHidden()
                            .accessibilityValue("\(Int(model.edgeDockPosition * 100)) percent from top")
                            Button("Center") { model.edgeDockPosition = 0.5 }
                                .buttonStyle(.borderless).accessibilityLabel("Center Edge Dock")
                        }.frame(width: 260)
                    }.settingsTarget(.position)
                } header: {
                    Text("Placement")
                }
            }
        }.formStyle(.grouped).toggleStyle(.switch)
    }
}
