struct ProviderInstallation: Identifiable {
    let id: String
    let name: String
    let command: String
    let website: String

    static let supported: [Self] = [
        .init(
            id: "claude", name: "Claude", command: "curl -fsSL https://claude.ai/install.sh | bash",
            website: "https://code.claude.com/docs/en/quickstart"),
        .init(
            id: "codex", name: "Codex", command: "curl -fsSL https://chatgpt.com/codex/install.sh | sh",
            website: "https://learn.chatgpt.com/docs/cli"),
        .init(
            id: "kiro", name: "Kiro", command: "curl -fsSL https://cli.kiro.dev/install | bash",
            website: "https://kiro.dev/docs/getting-started/installation/"),
        .init(
            id: "grok", name: "Grok", command: "curl -fsSL https://x.ai/cli/unified/install.sh | bash",
            website: "https://docs.grok.com/build/overview"),
        .init(
            id: "agy", name: "Antigravity", command: "curl -fsSL https://antigravity.google/cli/install.sh | bash",
            website: "https://antigravity.google/download/"),
        .init(
            id: "opencode", name: "OpenCode", command: "curl -fsSL https://opencode.ai/v2/install | bash",
            website: "https://opencode.ai/terminal"),
    ]
}
