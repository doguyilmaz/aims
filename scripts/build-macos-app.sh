#!/bin/bash
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
# AIMS_USAGE_RELEASE=1 builds the archive tapster signs: it needs the Sparkle
# public key, a plain MAJOR.MINOR.PATCH version and both architectures.
release=${AIMS_USAGE_RELEASE:-0}
public_key=${AIMS_USAGE_PUBLIC_ED_KEY:-}
feed_url=https://github.com/doguyilmaz/aims/releases/latest/download/appcast.xml
if [[ -n "$public_key" && ! "$public_key" =~ ^[A-Za-z0-9+/]{43}=$ ]]; then
  echo "AIMS_USAGE_PUBLIC_ED_KEY must be a base64 Ed25519 public key (43 characters and =)" >&2
  exit 2
fi
if [[ "$release" == 1 ]]; then
  if [[ -z "$public_key" ]]; then
    echo "A release build needs AIMS_USAGE_PUBLIC_ED_KEY" >&2
    exit 2
  fi
  if [[ "${AIMS_USAGE_UNIVERSAL:-0}" != 1 || "${AIMS_USAGE_PREVIEW:-0}" == 1 ]]; then
    echo "A release build is universal (AIMS_USAGE_UNIVERSAL=1) and not a preview" >&2
    exit 2
  fi
fi
cli_version=${AIMS_CLI_VERSION:-}
source_revision=${AIMS_USAGE_SOURCE_REVISION:-$("$repo/scripts/source-revision.sh" "$repo")}
if [[ ! "$source_revision" =~ ^[A-Za-z0-9._-]+$ ]]; then
  echo "AIMS_USAGE_SOURCE_REVISION must contain only letters, digits, dots, hyphens or underscores" >&2
  exit 2
fi
if [[ -n "${AIMS_USAGE_CLI_BINARY:-}" ]]; then
  bundled_version=$("$AIMS_USAGE_CLI_BINARY" --version)
  case "$bundled_version" in
    "aims dev") bundled_version=0.0.0-dev ;;
    "aims "*) bundled_version=${bundled_version#aims }; bundled_version=${bundled_version#v} ;;
    *) echo "Cannot determine the bundled aims version" >&2; exit 2 ;;
  esac
  if [[ -n "$cli_version" && "$cli_version" != "$bundled_version" ]]; then
    echo "AIMS_CLI_VERSION differs from the bundled aims executable" >&2
    exit 2
  fi
  cli_version="$bundled_version"
fi
if [[ -z "$cli_version" ]]; then
  tag=$(git -C "$repo" describe --tags --match 'v[0-9]*' --exclude '*-*' --exclude '*+*' --abbrev=0 2>/dev/null || true)
  cli_version="${tag#v}"
  if [[ -z "$cli_version" ]]; then cli_version=0.0.0-dev; fi
  if [[ -z "$tag" || "$source_revision" == *-dirty || "$(git -C "$repo" describe --tags --exact-match --match "$tag" HEAD 2>/dev/null || true)" != "$tag" ]]; then
    cli_version+="+local.${source_revision//_/-}"
  fi
fi
core='(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'
version=${cli_version%%[-+]*}
if [[ -n "${AIMS_USAGE_VERSION:-}" && "$AIMS_USAGE_VERSION" != "$version" ]]; then
  echo "AIMS_USAGE_VERSION must match the bundled CLI product version ($version)" >&2
  exit 2
fi
if [[ ! "$cli_version" =~ ^${core}(-[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*)?(\+[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*)?$ ]]; then
  echo "AIMS_CLI_VERSION must be SemVer" >&2
  exit 2
fi
bare_cli=${cli_version%%+*}
if [[ "$bare_cli" == *-* ]]; then
  prerelease=${bare_cli#*-}
  IFS='.' read -r -a identifiers <<< "$prerelease"
  for identifier in "${identifiers[@]}"; do
    if [[ "$identifier" =~ ^0[0-9]+$ ]]; then
      echo "Numeric SemVer prerelease identifiers cannot have leading zeroes" >&2
      exit 2
    fi
  done
fi
if [[ "$release" == 1 && ! "$cli_version" =~ ^${core}$ ]]; then
  echo "A release build needs a MAJOR.MINOR.PATCH CLI version, not $cli_version" >&2
  exit 2
fi
build=$(mktemp -d "${TMPDIR:-/tmp}/aims-usage-build.XXXXXX")
trap 'rm -rf "$build"' EXIT
export GOCACHE=${GOCACHE:-"$build/go-cache"}
app="$repo/dist/Aims Usage.app"
bundle_id=com.doguyilmaz.aims.usage
display_name='Aims Usage'
preview=false
demo=false
demo_dir=${AIMS_USAGE_DEMO_DIR:-}
build_number=$version
if [[ "${AIMS_USAGE_PREVIEW:-0}" == 1 ]]; then
  app="$repo/dist/Aims Usage Preview.app"
  bundle_id=com.doguyilmaz.aims.usage.preview
  display_name='Aims Usage Preview'
  preview=true
fi
if [[ -n "$demo_dir" ]]; then
  demo_name=${demo_dir##*/}
  if [[ "$release" == 1 || "$preview" == true || "$demo_dir" != /* || ! "$demo_name" =~ ^aims-usage-demo\.[A-Za-z0-9]+$ || ! -d "$demo_dir" ]]; then
    echo "Use scripts/demo-app.sh to build a demo" >&2
    exit 2
  fi
  app="$demo_dir/Aims Usage Demo.app"
  bundle_id="com.doguyilmaz.aims.usage.demo.${demo_name##*.}"
  display_name='Aims Usage Demo'
  build_number=1
  demo=true
fi
swift_args=(--package-path "$repo/macos/AimsUsage" --scratch-path "$build/swift" -c release)
if [[ "${AIMS_USAGE_UNIVERSAL:-0}" == 1 ]]; then
  swift_args+=(--arch arm64 --arch x86_64)
fi
if [[ "$preview" == true ]]; then
  swift_args+=(-Xswiftc -DAIMS_USAGE_PREVIEW)
fi
swift build "${swift_args[@]}"
bin=$(swift build "${swift_args[@]}" --show-bin-path)
mkdir -p "$build/Aims Usage.app/Contents/MacOS" "$build/Aims Usage.app/Contents/Resources"
mkdir -p "$build/Aims Usage.app/Contents/Frameworks"
ditto "$bin/Sparkle.framework" "$build/Aims Usage.app/Contents/Frameworks/Sparkle.framework"
cp "$repo/packaging/AppIcon.icns" "$build/Aims Usage.app/Contents/Resources/AppIcon.icns"
cp "$repo/LICENSE" "$build/Aims Usage.app/Contents/Resources/LICENSE"
cp -R "$repo/packaging/provider-marks" "$build/Aims Usage.app/Contents/Resources/provider-marks"
cp -R "$repo/packaging/sparkle" "$build/Aims Usage.app/Contents/Resources/sparkle"
cp "$bin/AimsUsage" "$build/Aims Usage.app/Contents/MacOS/AimsUsage"
if [[ -n "${AIMS_USAGE_CLI_BINARY:-}" ]]; then
  if [[ ! -f "$AIMS_USAGE_CLI_BINARY" || ! -x "$AIMS_USAGE_CLI_BINARY" ]]; then
    echo "AIMS_USAGE_CLI_BINARY must name a prebuilt executable" >&2
    exit 2
  fi
  cp "$AIMS_USAGE_CLI_BINARY" "$build/Aims Usage.app/Contents/Resources/aims"
  if [[ "${AIMS_USAGE_UNIVERSAL:-0}" == 1 ]]; then
    lipo "$build/Aims Usage.app/Contents/Resources/aims" -verify_arch arm64 x86_64
  fi
else
  (
    cd "$repo"
    if [[ "$preview" == true ]]; then
      # Resolve the module's toolchain before the local-only build, as the setup demo does.
      go_root=$(go env GOROOT)
      export PATH="$go_root/bin:$PATH"
    fi
    if [[ "${AIMS_USAGE_UNIVERSAL:-0}" == 1 ]]; then
      for arch in arm64 amd64; do
        GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.version=$cli_version" -o "$build/aims-$arch" ./cmd/aims
      done
      lipo -create "$build/aims-arm64" "$build/aims-amd64" -output "$build/Aims Usage.app/Contents/Resources/aims"
    else
      GOTOOLCHAIN=local CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$cli_version" -o "$build/Aims Usage.app/Contents/Resources/aims" ./cmd/aims
    fi
  )
fi
# The update feed and its key are tapster's: a development or preview build
# without the key never checks for updates.
sparkle_keys=
if [[ -n "$public_key" && "$preview" == false && "$demo" == false ]]; then
  sparkle_keys="
  <key>SUFeedURL</key><string>$feed_url</string>
  <key>SUPublicEDKey</key><string>$public_key</string>
  <key>SURequireSignedFeed</key><true/>
  <key>SUVerifyUpdateBeforeExtraction</key><true/>
  <key>SUEnableAutomaticChecks</key><true/>
  <key>SUAutomaticallyUpdate</key><true/>
  <key>SUScheduledCheckInterval</key><integer>3600</integer>
  <key>SUEnableSystemProfiling</key><false/>"
fi
cat > "$build/Aims Usage.app/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>$bundle_id</string>
  <key>CFBundleName</key><string>$display_name</string>
  <key>CFBundleDisplayName</key><string>$display_name</string>
  <key>CFBundleExecutable</key><string>AimsUsage</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$version</string>
  <key>CFBundleVersion</key><string>$build_number</string>
  <key>AimsSourceRevision</key><string>$source_revision</string>
  <key>NSHumanReadableCopyright</key><string>Copyright © 2026 Dogu Yilmaz. MIT license.</string>
  <key>LSMinimumSystemVersion</key><string>14.0.0</string>
  <key>LSUIElement</key><true/>
  <key>NSHighResolutionCapable</key><true/>
  <key>AimsUsagePreview</key><$preview/>
  <key>AimsUsageDemo</key><$demo/>$sparkle_keys
</dict></plist>
EOF
plutil -lint -s "$build/Aims Usage.app/Contents/Info.plist"
if [[ "$preview" == true ]]; then
  cp "$repo/macos/AimsUsage/Fixtures/usage.json" "$build/Aims Usage.app/Contents/Resources/usage-preview.json"
  cp "$repo/macos/AimsUsage/Fixtures/status.json" "$build/Aims Usage.app/Contents/Resources/status-preview.json"
  cp "$repo/macos/AimsUsage/Fixtures/sessions.json" "$build/Aims Usage.app/Contents/Resources/sessions-preview.json"
  cp "$repo/macos/AimsUsage/Fixtures/doctor.json" "$build/Aims Usage.app/Contents/Resources/doctor-preview.json"
fi
# Ad hoc signatures only, inside out, keeping the framework's versioned
# symlinks; the tapster hub signs releases with its Developer ID.
framework="$build/Aims Usage.app/Contents/Frameworks/Sparkle.framework"
for component in XPCServices/Downloader.xpc XPCServices/Installer.xpc Autoupdate Updater.app; do
  codesign --force --sign - "$framework/Versions/B/$component"
done
codesign --force --sign - "$framework"
resources="$build/Aims Usage.app/Contents/Resources"
if [[ "$demo" == true ]]; then
  mv "$resources/aims" "$resources/aims-native"
  cp "$repo/scripts/demo-aims.sh" "$resources/aims"
  chmod 755 "$resources/aims"
  codesign --force --sign - "$resources/aims-native"
else
  codesign --force --sign - "$resources/aims"
fi
codesign --force --sign - "$build/Aims Usage.app"
codesign --verify --deep --strict "$build/Aims Usage.app"
mkdir -p "$(dirname "$app")"
# Refuse to replace an unrelated directory or a symbolic link.
if [[ -e "$app" || -L "$app" ]]; then
  if [[ -L "$app" || ! -f "$app/Contents/Info.plist" || $(/usr/libexec/PlistBuddy -c 'Print CFBundleIdentifier' "$app/Contents/Info.plist") != "$bundle_id" ]]; then
    echo "Refusing to replace an unrecognized output: $app" >&2
    exit 1
  fi
  rm -rf "$app"
fi
mv "$build/Aims Usage.app" "$app"
echo "$app"
