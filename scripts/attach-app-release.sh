#!/bin/bash
# Attaches the Aims Usage archive to the tag's draft release for tapster.
#
#   attach-app-release.sh <tag> <app archive> <checksums.txt from the release job>
#
# checksums.txt is rebuilt from the release job's original, never from the
# draft, so a re-run cannot pick up a file someone else changed. A release that
# is no longer a draft belongs to tapster: it is left untouched. The archive
# goes up before checksums.txt, so a failed upload leaves the draft's checksums
# naming only what it holds, and a re-run restores both.
set -euo pipefail

if [[ $# -ne 3 ]]; then
  echo "usage: $0 <tag> <app archive> <checksums.txt>" >&2
  exit 2
fi
tag=$1 archive=$2 original=$3
name=$(basename "$archive")
output=${GITHUB_OUTPUT:-/dev/null}

draft=$(gh release view "$tag" --json isDraft --jq .isDraft)
if [[ "$draft" != true ]]; then
  echo "::notice::$tag is no longer a draft; its assets were left unchanged."
  echo "uploaded=false" >> "$output"
  exit 0
fi

sha256() {
  if command -v sha256sum > /dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi
}
work=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/aims-attach.XXXXXX")
trap 'rm -rf "$work"' EXIT
awk -v n="$name" '$2 != n && $2 != "*" n' "$original" > "$work/checksums.txt"
(cd "$(dirname "$archive")" && sha256 "$name") >> "$work/checksums.txt"

gh release upload "$tag" "$archive" --clobber
gh release upload "$tag" "$work/checksums.txt" --clobber
echo "uploaded=true" >> "$output"
