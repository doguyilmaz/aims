package aims

import "embed"

// MacAppSource contains the inputs for building the optional menu app from
// an installed macOS CLI. The CLI itself is copied into the resulting app.
//
//go:embed LICENSE macos/AimsUsage/Package.swift macos/AimsUsage/Package.resolved macos/AimsUsage/Sources macos/AimsUsage/Tests packaging/AppIcon.icns packaging/provider-marks packaging/sparkle scripts/build-macos-app.sh scripts/sign-macos-app.sh scripts/configure-macos-updates.py
var MacAppSource embed.FS
