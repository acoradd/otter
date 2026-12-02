# 6. Auto-update

- Status: accepted
- Date: 2026-12-02

## Context

Otter is published as GitHub releases (ADR 2): a Linux `.tar.gz` and `.deb`,
a Windows portable `.zip` and installer, a macOS `.app` in a `.zip`, and
`SHA256SUMS.txt`. Users should get new versions without going back to the
release page.

Wails 3.1 ships an updater (`pkg/updater`, reachable as `app.Updater`): it
asks a provider for a newer release, downloads it, checks it, unpacks an
archive, and after `Restart` a helper process swaps the app (the `.app`
bundle on macOS) and relaunches it. Its GitHub provider reads
`/releases/latest`, compares the tag as a semantic version, and can read a
checksums file next to the files.

## Decision

- Use Wails' updater and its GitHub provider. Release tags become `vX.Y.Z`
  (they were `desktop-vX.Y.Z`, which the provider does not read): the
  repository only releases the desktop app, so its latest release is the
  app's.
- The file for a platform is picked by name (`releaseAsset` in
  `apps/desktop/update.go`): the Linux `.tar.gz` (not the `.deb`), the
  Windows portable `.zip` (not the installer), the macOS `.zip`. Each holds a
  single entry, which replaces the running executable or `.app`.
- Integrity: the SHA-256 of that file in `SHA256SUMS.txt`, both fetched over
  HTTPS from GitHub. A release whose file has no SHA-256 is refused (Wails
  would otherwise install it unchecked). There is no signature: whoever can
  publish a release on the repository can publish an update.
- The app draws its own UI (`updater.WindowNone`): a top bar button when a
  release is found, a dialog with the notes, "Install and restart" with the
  download progress. `UpdateService` drives the updater and reports its
  state as error codes and `update.changed`.
- Checks: 10 s after start, then every 12 hours, unless turned off in the
  settings menu ("Check for updates automatically", setting `updateCheck`);
  "Check now" any time. Nothing is downloaded before the user asks.
- An app the user cannot replace (installed from the `.deb` in `/usr/bin`)
  is offered the release page instead: its package manager updates it.
- A `dev` build never checks.

## Consequences

- The release files' names, their single top-level entry and
  `SHA256SUMS.txt` are a contract with installed apps (docs/releasing.md).
- 1.0.0 (tagged `desktop-v1.0.0`) has no updater: users of 1.0.0 install
  the next release by hand once.
- Adding signatures later (Ed25519 over `SHA256SUMS.txt`, key in a
  repository secret) only needs `updater.Config.PublicKey` and a signing
  step in the release workflow; once set, unsigned releases are refused.
- Should the repository publish another product, its releases would become
  "latest": the provider would then need to list releases and filter tags.
