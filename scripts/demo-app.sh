#!/bin/bash
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
build_only=false
with_accounts=false
for flag in "$@"; do
  case "$flag" in
    --build-only) build_only=true ;;
    --with-accounts) with_accounts=true ;;
    -h|--help) echo "Usage: scripts/demo-app.sh [--build-only] [--with-accounts]"; exit 0 ;;
    *) echo "Unknown option: $flag" >&2; exit 2 ;;
  esac
done

demo=$(mktemp -d "${TMPDIR:-/tmp}/aims-usage-demo.XXXXXX")
demo=$(cd "$demo" && pwd -P)
claude_versions="$demo/home/.local/share/claude/versions"
codex_package="$demo/npm/lib/node_modules/@openai/codex"
mkdir -p "$demo/data/provider-versions" "$demo/bin" "$demo/tmp" "$claude_versions" "$codex_package/bin" "$demo/npm/bin"
touch "$demo/.aims-usage-demo"

cat > "$claude_versions/1.0.0" <<'EOF'
#!/bin/sh
case "$*" in
  --version)
    if [ -f "$HOME/.demo-claude-updated" ]; then echo '1.1.0 (Claude Code)'; else echo '1.0.0 (Claude Code)'; fi
    exit 0 ;;
  update) : > "$HOME/.demo-claude-updated"; echo 'Claude Code updated to 1.1.0'; exit 0 ;;
  'auth login'*) echo 'Demo profile created. No provider sign-in was performed.' ;;
esac
exit 1
EOF
cat > "$codex_package/bin/codex" <<'EOF'
#!/bin/sh
case "$*" in
  --version)
    if [ -f "$HOME/.demo-codex-updated" ]; then echo 'codex-cli 1.1.0'; else echo 'codex-cli 1.0.0'; fi
    exit 0 ;;
  'login status') ;;
  login*) echo 'Demo profile created. No provider sign-in was performed.' ;;
esac
exit 1
EOF
ln -s "$claude_versions/1.0.0" "$demo/bin/claude"
ln -s "$codex_package/bin/codex" "$demo/bin/codex"
cat > "$demo/npm/bin/npm" <<'EOF'
#!/bin/sh
[ "$#" -eq 5 ] && [ "$1 $2 $3" = "install --global --prefix" ] &&
  [ "$4/bin/npm" = "$0" ] && [ "$5" = "@openai/codex@latest" ] || exit 2
: > "$HOME/.demo-codex-updated"
echo 'Codex updated to 1.1.0'
EOF
printf '{"source":"npm:@openai/codex","checked":"%s","latest":"1.1.0"}\n' \
  "$(date -u +%Y-%m-%dT%H:%M:%SZ)" > "$demo/data/provider-versions/codex.json"

cat > "$demo/bin/agy" <<'EOF'
#!/bin/sh
case "$*" in
  --version) echo '1.5.22'; exit 0 ;;
  'usage --json') echo 'Sign in to Antigravity.' >&2 ;;
  '') echo 'Demo sign-in. No provider sign-in was performed.'; exit 0 ;;
esac
exit 1
EOF
cat > "$demo/bin/kiro-cli" <<'EOF'
#!/bin/sh
case "$*" in
  --version) echo 'kiro-cli 0.0.0'; exit 0 ;;
  login) echo 'Demo sign-in. No provider sign-in was performed.'; exit 0 ;;
esac
exit 1
EOF
cat > "$demo/bin/grok" <<'EOF'
#!/bin/sh
case "$*" in
  --version) echo 'grok 0.0.0'; exit 0 ;;
  'usage --json') echo 'Grok is not signed in.' >&2 ;;
  login) echo 'Demo profile created. No provider sign-in was performed.' ;;
esac
exit 1
EOF
cat > "$demo/bin/opencode" <<'EOF'
#!/bin/sh
case "$*" in
  --version) echo '0.0.0'; exit 0 ;;
  'api GET /api/experimental/usage/limits'|'--standalone api GET /api/experimental/usage/limits')
    echo '{"data":null}'; exit 0 ;;
  'auth login '*|'--standalone auth login '*)
    echo 'Demo profile created. No provider sign-in was performed.' ;;
esac
exit 1
EOF
cat > "$demo/bin/launchctl" <<'EOF'
#!/bin/sh
exit 0
EOF
chmod 755 "$demo/bin/"* "$demo/npm/bin/npm"

go_root=$(cd "$repo" && go env GOROOT)
PATH="$go_root/bin:$PATH" AIMS_USAGE_DEMO_DIR="$demo" AIMS_USAGE_RELEASE=0 AIMS_USAGE_PREVIEW=0 \
  AIMS_USAGE_PUBLIC_ED_KEY= AIMS_USAGE_CLI_BINARY= "$repo/scripts/build-macos-app.sh"
app="$demo/Aims Usage Demo.app"
cli="$app/Contents/Resources/aims"

if [[ "$with_accounts" == true ]]; then
  fixture="$repo/macos/AimsUsage/Fixtures/status.json"
  claude_profile=$(/usr/bin/plutil -extract 0.profiles.0.name raw -o - "$fixture")
  codex_profile=$(/usr/bin/plutil -extract 1.profiles.1.name raw -o - "$fixture")
  "$cli" add claude "$claude_profile" --share none
  mkdir "$demo/home/.codex"
  touch "$demo/home/.codex/config.toml"
  "$cli" add codex "$codex_profile"
  rm "$demo/data/profiles/codex/$codex_profile/config.toml"
fi

printf 'CLI demo: AIMS_HOME=%q %q\n' "$demo/data" "$cli"
printf 'Open demo: open %q\n' "$app"
if [[ "$build_only" == false ]]; then
  /usr/bin/swift - <<'SWIFT'
import AppKit

let demos = NSWorkspace.shared.runningApplications.filter { application in
    guard let bundle = application.bundleURL, bundle.lastPathComponent == "Aims Usage Demo.app" else { return false }
    let directory = bundle.deletingLastPathComponent().lastPathComponent
    return directory.range(of: #"^aims-usage-demo\.[A-Za-z0-9]+$"#, options: .regularExpression) != nil
}
for demo in demos { demo.terminate() }
let deadline = Date().addingTimeInterval(5)
while demos.contains(where: { !$0.isTerminated }) {
    guard Date() < deadline else {
        FileHandle.standardError.write(Data("An earlier Aims Usage Demo did not quit.\n".utf8))
        exit(1)
    }
    RunLoop.current.run(until: Date().addingTimeInterval(0.05))
}
SWIFT
  open "$app"
fi
