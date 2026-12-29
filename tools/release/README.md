# Releases and updates

Publishing a release with a `v*` tag builds the downloads and the container image. Tags with a dash (`v0.2.0-test1`) are test builds. This only happens in a public repository: in a private copy used for development, the release is skipped.

## Turning on updates

Until this is done, the app doesn't look for updates. The repository has to be public, because the app reads its releases without signing in.

1. Let your password manager make a random password of 40 or more letters and digits, and save it there.
2. Add it under Settings > Secrets and variables > Actions as the secret `UPDATE_SIGNING_SECRET`.

Copies installed from the next release (not older ones) find later releases by themselves. Each copy keeps looking in the repository it was built in, so don't rename or move it lightly.

**Keep the signing secret safe.** Whoever has it, and can publish releases here, can put any program on every computer that has Cornmeal. If it's lost or changed, installed copies refuse new versions and people have to download by hand once. A release stops with an error if the secret doesn't match the last release's.

## Who is offered what

- A finished release (`v1.2.0`) is offered to everyone on an older version.
- A test build (`v1.3.0-test1`) is only offered to people already running a test build. They're offered the finished release too, once it's out.

## How an update is checked

The app reads the list of releases from GitHub, then the newest release's `update.json`, which holds the size and SHA-256 of every download. `update.json.sig` is an Ed25519 signature of it. The public key is built into the app, and nothing that fails the check is ever run. `tools/updatetest` tries the whole thing on Windows, macOS and Linux in CI, including a broken version that has to be undone.
