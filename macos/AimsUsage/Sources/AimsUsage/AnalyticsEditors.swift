import SwiftUI

struct BudgetEditor: View {
    @Environment(\.dismiss) var dismiss
    @State var prefs: TokenReport.Preferences
    let save: ([String]) -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text("Budgets and alerts").font(.headline)
            Form {
                TextField("Daily tokens", value: $prefs.DailyTokens, format: .number)
                TextField("Monthly API equivalent (USD)", value: $prefs.MonthlyUSD, format: .number)
                TextField("Long turn (minutes)", value: $prefs.LongMinutes, format: .number)
            }.textFieldStyle(.roundedBorder)
            Text(
                "Use 0 to turn off a threshold. Aims also flags sudden spikes and cache drops when it has enough history."
            )
            .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Save") {
                    save([
                        "settings", "--daily", "\(prefs.DailyTokens)", "--monthly", "\(prefs.MonthlyUSD)", "--long",
                        "\(prefs.LongMinutes)",
                    ])
                    dismiss()
                }.keyboardShortcut(.defaultAction)
                    .disabled(
                        prefs.DailyTokens < 0 || prefs.MonthlyUSD < 0 || !(0...525600).contains(prefs.LongMinutes))
            }
        }.padding(22).frame(width: 410)
    }
}

struct PlanEditor: View {
    @Environment(\.dismiss) var dismiss
    @State var plan: TokenReport.Plan
    let save: ([String]) -> Void
    @State private var editing = false
    private var valid: Bool {
        plan.Account.wholeMatch(of: /[a-zA-Z0-9_-]+\/[a-zA-Z0-9._-]+/) != nil && plan.Monthly >= 0 && plan.Extra >= 0
            && (plan.Renewal.isEmpty
                || (try? Date.ISO8601FormatStyle().year().month().day().parse(plan.Renewal)) != nil)
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text("Subscription").font(.headline)
            Form {
                TextField("Provider / profile", text: $plan.Account, prompt: Text("claude/work")).disabled(editing)
                TextField("Monthly fee (USD)", value: $plan.Monthly, format: .number)
                TextField("Extra credits (USD)", value: $plan.Extra, format: .number)
                TextField("Renewal", text: $plan.Renewal, prompt: Text("YYYY-MM-DD (optional)"))
            }.textFieldStyle(.roundedBorder)
            Text("Use the profile name shown in Capacity. Saving updates the plan for this account.")
                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Save") {
                    save([
                        "plan", "--account", plan.Account, "--fee", "\(plan.Monthly)", "--extra", "\(plan.Extra)",
                        "--renewal", plan.Renewal,
                    ])
                    dismiss()
                }.keyboardShortcut(.defaultAction).disabled(!valid)
            }
        }.padding(22).frame(width: 410).onAppear { editing = !plan.Account.isEmpty }
    }
}
