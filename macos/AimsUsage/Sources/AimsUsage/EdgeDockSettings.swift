import SwiftUI

struct EdgeDockSettings: View {
    @Bindable var model: UsageModel
    let behavior: Bool
    private var horizontal: Bool { model.edgeDockStyle.horizontal }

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
                    Text("Visibility")
                } footer: {
                    Text(
                        model.edgeDockPinned && model.edgeDockAutoHide
                            ? "Unpin the Dock to let it hide automatically."
                            : model.edgeDockAutoHide
                                ? "Hover over its edge marker to reveal the Dock." : "The Dock stays visible."
                    ).font(.callout)
                }
                Section {
                    LabeledContent("Show percentages as") {
                        Picker("Show percentages as", selection: $model.edgeDockValueMode) {
                            ForEach(DockValueMode.allCases) { Text($0.title).tag($0) }
                        }.pickerStyle(.segmented).labelsHidden().settingsControlSizing(width: 220)
                    }.settingsTarget(.percentages)
                    Toggle(isOn: $model.showDockTokens) {
                        SettingsRowLabel("Show tokens and credits in Dock details", "chart.bar.xaxis")
                    }.settingsTarget(.dockTokens)
                        .help("Show 14 days of recorded usage in hover and pinned details. Kiro uses credits when available. Mini shows the total only.")
                } header: {
                    Text("Usage")
                } footer: {
                    Text("Used and Remaining apply to the menu bar, Overview, Dock and account details. History shows usage. Activity totals cover all accounts and require local analytics.")
                        .font(.callout).fixedSize(horizontal: false, vertical: true)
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
                        if horizontal {
                            Label(model.edgeDockFloating ? "Floating" : "Bottom", systemImage: "rectangle.bottomthird.inset.filled").foregroundStyle(.secondary)
                        } else {
                            Picker("Screen edge", selection: $model.edgeDockSide) {
                                ForEach(EdgeDockSide.allCases) { Text($0.title).tag($0) }
                            }.pickerStyle(.segmented).labelsHidden().settingsControlSizing(width: 220)
                        }
                    }.settingsTarget(.edge)
                    LabeledContent("Dock size") {
                        Picker("Dock size", selection: $model.edgeDockSize) {
                            ForEach(EdgeDockSize.allCases) { Text($0.title).tag($0) }
                        }.pickerStyle(.segmented).labelsHidden().settingsControlSizing(width: 220)
                    }.settingsTarget(.size)
                    LabeledContent {
                        HStack(spacing: 10) {
                            Slider(value: $model.edgeDockPosition, in: 0...1) {
                                Text(horizontal ? "Horizontal position" : "Vertical position")
                            } minimumValueLabel: {
                                Image(systemName: horizontal ? "arrow.left.to.line" : "arrow.up.to.line")
                            } maximumValueLabel: {
                                Image(systemName: horizontal ? "arrow.right.to.line" : "arrow.down.to.line")
                            }
                            .labelsHidden()
                            .accessibilityValue("\(Int(model.edgeDockPosition * 100)) percent from \(horizontal ? "left" : "top")")
                            Button("Center") { model.edgeDockPosition = 0.5 }
                                .disabled(model.edgeDockPosition == 0.5).accessibilityLabel("Center Edge Dock")
                        }.frame(width: 220)
                    } label: {
                        HStack(spacing: 8) {
                            Text(horizontal ? "Horizontal position" : "Vertical position")
                            Text(model.edgeDockPosition.formatted(.percent.precision(.fractionLength(0))))
                                .monospacedDigit().foregroundStyle(.secondary)
                        }
                    }.settingsTarget(.position)
                    if horizontal && model.edgeDockFloating {
                        LabeledContent("Height from bottom") {
                            HStack(spacing: 10) {
                                Slider(value: $model.edgeDockLift, in: 0...1) {
                                    Text("Height from bottom")
                                } minimumValueLabel: {
                                    Image(systemName: "arrow.down.to.line")
                                } maximumValueLabel: {
                                    Image(systemName: "arrow.up.to.line")
                                }.labelsHidden()
                                Button("Bottom") { model.edgeDockLift = 0 }.disabled(model.edgeDockLift == 0)
                            }.frame(width: 220)
                        }
                        Text("Drag the grip at the start of the strip to move it anywhere on this display.")
                            .font(.callout).foregroundStyle(.secondary)
                    }
                } header: {
                    Text("Position and size")
                }
            }
        }.formStyle(.grouped).toggleStyle(.switch)
    }
}
