#!/bin/bash
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
helper="$repo/scripts/attach-app-release.sh"
scratch=$(mktemp -d "${TMPDIR:-/tmp}/aims-attach-test.XXXXXX")
trap 'rm -rf "$scratch"' EXIT

mkdir "$scratch/bin" "$scratch/dist"
cat > "$scratch/bin/gh" <<'EOF'
#!/bin/bash
printf '%s\n' "$*" >> "$FAKE_LOG"
case "$1 $2" in
  "release view") [[ -n "${FAKE_VIEW_FAIL:-}" ]] && exit 1; printf '%s\n' "$FAKE_DRAFT" ;;
  "release upload")
    [[ "$(basename "$4")" == "${FAKE_UPLOAD_FAIL:-}" ]] && exit 1
    cp "$4" "$FAKE_UPLOADS/" ;;
  *) exit 64 ;;
esac
EOF
chmod +x "$scratch/bin/gh"
export PATH="$scratch/bin:$PATH" FAKE_LOG="$scratch/log" FAKE_UPLOADS="$scratch/uploads"

archive="$scratch/dist/Aims-Usage-1.2.3.app.tar.gz"
printf 'app\n' > "$archive"
printf 'aaaa  aims_1.2.3_darwin_arm64.tar.gz\nbbbb  Aims-Usage-1.2.3.app.tar.gz\n' > "$scratch/checksums.txt"

fail() {
  echo "$1" >&2
  exit 1
}

run() {
  rm -rf "$FAKE_UPLOADS" "$FAKE_LOG" "$scratch/output"
  mkdir "$FAKE_UPLOADS"
  GITHUB_OUTPUT="$scratch/output" "$helper" v1.2.3 "$archive" "$scratch/checksums.txt"
}

# A draft gets the archive first, then checksums.txt built from the original
# with any earlier archive line replaced.
FAKE_DRAFT=true run > /dev/null
digest=$(cd "$scratch/dist" && shasum -a 256 Aims-Usage-1.2.3.app.tar.gz)
[[ "$(cat "$FAKE_UPLOADS/checksums.txt")" == "aaaa  aims_1.2.3_darwin_arm64.tar.gz"$'\n'"$digest" ]] || fail "unexpected checksums: $(cat "$FAKE_UPLOADS/checksums.txt")"
[[ "$(grep -c '^release upload' "$FAKE_LOG")" == 2 ]] || fail "expected two uploads: $(cat "$FAKE_LOG")"
grep '^release upload' "$FAKE_LOG" | head -1 | grep -q 'Aims-Usage-1.2.3.app.tar.gz --clobber$' || fail "archive must go up first: $(cat "$FAKE_LOG")"
grep -qx 'uploaded=true' "$scratch/output" || fail "upload not reported"

# A published release is left alone, and the run still succeeds.
notice=$(FAKE_DRAFT=false run)
[[ "$notice" == *"no longer a draft"* ]] || fail "missing notice: $notice"
! grep -q '^release upload' "$FAKE_LOG" || fail "uploaded to a published release: $(cat "$FAKE_LOG")"
grep -qx 'uploaded=false' "$scratch/output" || fail "skip not reported"

# If the release cannot be read, nothing is uploaded and the run fails.
if FAKE_DRAFT=true FAKE_VIEW_FAIL=1 run > /dev/null 2>&1; then fail "succeeded without reading the release"; fi
! grep -q '^release upload' "$FAKE_LOG" || fail "uploaded without reading the release"

# A failed archive upload never replaces checksums.txt.
if FAKE_DRAFT=true FAKE_UPLOAD_FAIL=Aims-Usage-1.2.3.app.tar.gz run > /dev/null 2>&1; then fail "ignored a failed upload"; fi
[[ ! -e "$FAKE_UPLOADS/checksums.txt" ]] || fail "checksums.txt replaced after a failed archive upload"
! grep -q 'uploaded=' "$scratch/output" 2> /dev/null || fail "failed upload reported"

echo "attach-app-release: ok"
