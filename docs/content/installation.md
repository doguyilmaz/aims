---
title: Installation
weight: 2
aliases: ["/docs/installation/"]
---

Choose the interface you need:

| Interface | Availability |
| --- | --- |
| **aims CLI** | Released for macOS, Linux and Windows; installation methods below |
| **Aims Usage for macOS** | [Signed app](#aims-usage-for-macos) with menu bar, optional Edge Dock and pinned overview |
| **Skill, MCP server and plugins** | [Connect Claude Code or Codex](../ai-integration) after installing the CLI |

Install the provider CLIs you use separately. Automatic account switching requires Claude Code or Codex.

## Install

These commands install the **CLI**. The Homebrew `aims` cask includes the CLI's keepalive wrapper on macOS; it does not install Aims Usage.

{{< tabs >}}
  {{< tab name="Homebrew" >}}
macOS and Linux:

```bash
brew install --cask doguyilmaz/tap/aims
```

Shell completion for bash, zsh and fish comes with it. `aims upgrade` (or `brew upgrade --cask doguyilmaz/tap/aims`) keeps it current.
  {{< /tab >}}
  {{< tab name="Script" >}}
macOS and Linux, no Homebrew and no sudo:

```bash
curl -fsSL https://raw.githubusercontent.com/doguyilmaz/aims/main/scripts/install.sh | sh
```

It downloads the release for your system, checks it against the release's SHA-256 checksums (and stops on a mismatch), and puts `aims` in `~/.local/bin`. If that folder is not on your `PATH`, it prints the line to add.

| Variable | Default | Meaning |
| --- | --- | --- |
| `AIMS_VERSION` | the latest release | A tag such as `v0.2.0` |
| `AIMS_BIN_DIR` | `~/.local/bin` | Where to install |
| `AIMS_BASE_URL` | the GitHub releases page | Download from a mirror |
  {{< /tab >}}
  {{< tab name="npm" >}}
```bash
npm install -g @doguyilmaz/aims
```

The package includes all platform binaries and a Node.js launcher. It works with `--ignore-scripts`. Check the published version with `npm view @doguyilmaz/aims version`. If npm is behind [GitHub Releases](https://github.com/doguyilmaz/aims/releases), use Homebrew or the install script for the newest release.
  {{< /tab >}}
  {{< tab name="Windows" >}}
PowerShell:

```powershell
irm https://raw.githubusercontent.com/doguyilmaz/aims/main/scripts/install.ps1 | iex
```

It installs to `%LOCALAPPDATA%\Programs\aims` and adds that folder to your user `PATH`. Or use [Scoop](https://scoop.sh):

```powershell
scoop bucket add doguyilmaz https://github.com/doguyilmaz/homebrew-tap
scoop install aims
```
  {{< /tab >}}
  {{< tab name="Go" >}}
```bash
go install github.com/doguyilmaz/aims/cmd/aims@latest
```

This puts `aims` in `$(go env GOPATH)/bin`. Make sure that folder is on your `PATH`.
  {{< /tab >}}
{{< /tabs >}}

Release archives for every platform, with `checksums.txt`, are on the [releases page](https://github.com/doguyilmaz/aims/releases).

## Aims Usage for macOS

The menu bar, Edge Dock and overview ship together in **Aims Usage.app**. The app includes an aims executable and reads your existing aims configuration and native provider logins. The [app guide](../macos-usage#cli-and-updates) explains how the app updates a separate CLI on your PATH.

On macOS 14.0.0 or newer, run this from any project.

```sh
aims app
```

The command opens an installed copy. On a fresh Mac it offers to install and open the app. Use `aims app install` for installation alone, or `aims app status --json` to check the installed path.

The installer downloads the signed DMG published with your CLI's release and checks its checksum, app signature and macOS Gatekeeper assessment. It needs neither Swift nor Homebrew. `brew install --cask doguyilmaz/tap/aims-usage` installs the same app.

Developers can explicitly compile with `aims app install --build` using Swift 6.2.0 or newer. Use `aims app install --from '/path/to/Aims Usage.app'` for an existing bundle. Each method installs to `~/Applications`.

aims v0.7.0 and older cannot download the app; upgrade aims first.

## Check it works

```bash
aims --version
aims doctor
```

`doctor` checks paths, shared folders, integrations and installed CLI versions. It refreshes provider release information in a background cache. Use `aims doctor --fix` for repairs and `aims doctor --logins` to inspect local logins. Then go on with the [Quick start](../quick-start).

## Supported platforms

| OS | Architectures | Shared folders are linked with |
| --- | --- | --- |
| macOS | `arm64`, `amd64` | symlinks |
| Linux | `arm64`, `amd64` | symlinks |
| Windows | `amd64` | symlinks, or junctions and hard links without Developer Mode |

## Shell completion

Homebrew installs completion for you. Otherwise `aims setup --shell` adds one guarded line to your shell's startup file that loads completion together with the [shell integration](../everyday#plain-claude-and-codex). To load only completion:

{{< tabs >}}
  {{< tab name="zsh" >}}
```bash
source <(aims completion zsh)
```
  {{< /tab >}}
  {{< tab name="bash" >}}
```bash
source <(aims completion bash)
```
  {{< /tab >}}
  {{< tab name="fish" >}}
```fish
aims completion fish | source
```
  {{< /tab >}}
  {{< tab name="PowerShell" >}}
```powershell
aims completion powershell | Out-String | Invoke-Expression
```
  {{< /tab >}}
{{< /tabs >}}

Completion knows your tools and profile names, so `aims use <Tab>` lists your accounts.

## Upgrade

```bash
aims upgrade
```

aims works out how it was installed (Homebrew, Scoop, npm or `go install`) and runs that tool's upgrade. A copy where the install script puts it (`AIMS_BIN_DIR`, by default `~/.local/bin`) is upgraded by running the script again, which checks the download against the release's checksums. A copy anywhere else gets the command that installs the newest release. It then replaces an Aims Usage in `~/Applications` or `/Applications` that is older than the latest release, with the same signature checks as `aims app install`; the old copy goes to the Trash. `aims upgrade --check` only prints what it would run.

aims checks for a new release at most once an hour, in the background, and mentions it after a command finishes. It asks GitHub where its "latest release" page points and sends nothing about you. Set `AIMS_NO_UPDATE_CHECK=1` to turn this off.

On macOS, a command run in a terminal that finds an Aims Usage older than aims starts updating it to aims' own release in the background and says so in one line; the command does not wait. It works the same for every install method, quits and reopens a running app, and keeps the old copy in the Trash. Each app and aims version pair gets one attempt, logged to `app-update.log` in the aims cache folder; if the app is still behind, aims asks you to run `aims upgrade`. It never runs in CI, from scripts, for `--help` or for the status line, MCP server, bridge and `aims doctor`. It never replaces an app with an older one: when Sparkle or another aims installs this release or a newer one while it downloads, it keeps that copy and stops. Set `AIMS_NO_APP_UPDATE=1` to turn it off.

## Uninstall

To remove the CLI, use its package manager (`brew uninstall --cask doguyilmaz/tap/aims`, `npm uninstall -g @doguyilmaz/aims`) or remove the installed binary. To remove Aims Usage, quit it and move its app bundle to Trash. These steps preserve aims profiles, provider logins, sessions, history and reminders.

`aims wipe` is an explicit, separate data-removal operation: it logs out and deletes the profiles aims created. Use it only when you also want that account data removed; ordinary uninstallation does not require it. The hub's `~/.claude` and `~/.codex` remain, including shared data. Private profile data can be removed by wipe, so preserve anything you need before choosing it.
