# Aims Usage releases

Every `vMAJOR.MINOR.PATCH` tag ships the CLI and Aims Usage.app together on one GitHub release, through the [tapster](https://github.com/doguyilmaz/tapster) hub.

1. The `release` job in [release.yml](../.github/workflows/release.yml) runs the race tests, opens a draft with GoReleaser, attests the CLI archives and hands `checksums.txt` and the darwin archives to the next job as a workflow artifact.
2. The `app` job on macOS, with a read-only token, verifies those archives against that `checksums.txt`, joins their `aims` binaries into a universal one, builds the app around it with `AIMS_USAGE_RELEASE=1 scripts/build-macos-app.sh` (ad hoc signed, both version keys equal to the tag) and packs `Aims-Usage-<version>.app.tar.gz`. Nothing it uses comes from the draft.
3. The `app-attach` job attests the archive and, with [attach-app-release.sh](../scripts/attach-app-release.sh), adds it to the artifact's `checksums.txt` and uploads the archive, then `checksums.txt`, to the draft. Then it rings the hub. A re-run after tapster published the release changes nothing and rings no one.
4. The hub checks the app, signs and notarizes it with its Developer ID, builds the DMG, signs the DMG and `appcast.xml` with the app's Sparkle key, publishes `Aims-Usage-<version>.dmg`, `appcast.xml` and `checksums.txt` on the same release, and writes the `aims-usage` cask.

Prerelease tags get no app, and tapster publishes no prerelease of this repository.

## Hub entry

In the hub's `tapster.yml`, next to `aims`:

```yaml
  - name: aims-usage
    repo: doguyilmaz/aims
    kind: app
    app: Aims Usage.app
    bundle_id: com.doguyilmaz.aims.usage
    assets: { darwin-universal: "Aims-Usage-{version}.app.tar.gz" }
    dmg: { name: "Aims-Usage-{version}.dmg" }
    sparkle: { key: aimsusage, public_key: "<SUPublicEDKey>" }
```

## Sparkle key

Create it in a clone of the hub with `bunx @doguyilmaz/tapster init --sparkle aimsusage --new`, keep the offline copy it asks for, and commit the workflow line it changes. The private key stays in the hub. The app reads updates from `https://github.com/doguyilmaz/aims/releases/latest/download/appcast.xml`.

## Repository variable

Set `AIMS_USAGE_PUBLIC_ED_KEY` (Settings → Secrets and variables → Actions → Variables) to the same public key as `sparkle.public_key`. The `app` job fails without it, and tapster refuses an app whose key differs.

## Installing

`aims app install` downloads `Aims-Usage-<version>.dmg` from the release of the running CLI's version (the latest release for a development CLI), checks it against that release's `checksums.txt`, checks the image's own team signature and stapled notarization ticket before mounting it, and installs the app only if it carries a Developer ID signature of team `5MYT4VYJFC` with the identifier `com.doguyilmaz.aims.usage`, checked on the mounted image and again on the copy about to be installed, and Gatekeeper accepts it. `--build` builds the bundled source instead; `--from` copies a local app.
