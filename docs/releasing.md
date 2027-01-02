# Releasing, and the keys that sign a release

For the maintainer. GitHub builds a release, and you sign it on your own computer. SessionBay installs an update only when
one of two keys signed it, and you sign only what your own computer builds from the same commit. So somebody who takes over
the GitHub account or its workflows cannot update anybody.

- **The main key** signs. **The spare key** is there for the day when the main one is lost or stolen.
- The private keys are never on GitHub, on a server, or on a machine where agents run.
- The public keys are in [`internal/update/release-keys`](../internal/update/release-keys). The program and `install.sh` are
  built with them.

Releases made before that file had a key are unsigned: installs and updates check only their checksum. While it has no key, the
workflow makes only prereleases, so that no further release goes out unsigned.

## Make the keys, once

On your own Mac or Linux computer, not on a server. Give each key its own long passphrase:

```sh
ssh-keygen -t ed25519 -C sessionbay-release-main -f ~/.ssh/sessionbay-release-main
ssh-keygen -t ed25519 -C sessionbay-release-spare -f ~/.ssh/sessionbay-release-spare
```

Add the two public keys (`.pub`, never the other files) in a clone of the repository, and merge that as usual:

```sh
cat ~/.ssh/sessionbay-release-main.pub ~/.ssh/sessionbay-release-spare.pub >> internal/update/release-keys
```

Then store them:

- Copy the file `sessionbay-release-spare` to two USB sticks kept in different places, check that it can be read there
  (`ssh-keygen -y -f FILE` asks for the passphrase and prints the public key), and delete it from the computer.
- Keep a copy of `sessionbay-release-main` on a USB stick too. It can stay on the computer, or only on the stick.
- Keep both passphrases in a password manager, not beside the sticks.
- Do not add these keys to `ssh-agent`, to your GitHub account or to any server. They are for releases only.

## Make a release

1. Push the tag, as [CONTRIBUTING.md](../CONTRIBUTING.md) says. The workflow tests, builds and leaves a **draft**. Nobody is
   offered it yet.
2. On your own computer, in the clone where you made the tag. It needs [`gh`](https://cli.github.com), logged in, and what
   a build needs: Go, Node 22, git and make.

   ```sh
   packaging/sign-release.sh v1.2.0
   ```

   With the key somewhere else, give its file too: `packaging/sign-release.sh v1.2.0 /Volumes/STICK/sessionbay-release-main`.
   If `ssh-keygen` says that the permissions of a key on a stick are too open, copy it to your disk and `chmod 600` it.

The script downloads the draft and checks that it has just the files of that version and that they fit `SHA256SUMS`. It
checks that the tag on GitHub is the one of your clone, builds that commit again (some minutes, with the network), and stops
unless its `SHA256SUMS` is equal to that of the draft. Then it asks for the passphrase, signs, uploads `SHA256SUMS.sig` and publishes. If it stops, nothing was published, and you can run it again.
Do not publish the draft on the website: without a signature nobody can install it.

**The branch `release`** is the latest release. After it has published one, the script moves the branch to its commit with your
login of `gh`, only forward and never with force. A prerelease and a fix of an older version leave it. If GitHub refuses, the
release is published all the same, and the script prints the `git push` that moves the branch. A `gh` that may not change
workflow files needs `gh auth refresh -s workflow` once. A release published by hand needs that push too.

**What the rebuild proves, and what not.** The draft is what the tagged commit gives, so nobody changed the files on GitHub.
It does not prove that the commit is good, nor the npm packages and Go modules that it names: both builds take the same ones,
with the checksums in the lock files. The build runs code of npm packages on your computer. The passphrase
protects the key file meanwhile, and the script looks for the key only after the build. A stick can stay out until the script
asks for it.

**If the files differ**, nothing is signed. Check that `node --version` says 22. If it does, take it seriously: do not publish
the draft before you know why. The same commit gives the same bytes on Linux in any folder, and CI builds it on Linux
and on a Mac every night, for each release and for a change of what builds it, and fails if they differ.

**Without a rebuild.** With `--no-rebuild`, or without the tools or the clone, the script needs only `gh` and `ssh-keygen`. It
warns, and you have to type `unchecked`. Your signature then says no more than that these files were on GitHub.

### Then the website

[`site/`](../site) is <https://engeloded.github.io/sessionbay/>. A merge to `develop` that changes it publishes it.

- The website names no version: its install command takes the newest release.
- **With the first release of SessionBay**, remove what `data-before-release` marks in `site/index.html` and `site/guide.html`, and the
  note that `before-release` marks in `README.md`, where "Once SessionBay is released" goes too.
- **Each pull request updates what the site says about its change.** Before a release, look once whether something is missing and
  whether the pictures still show the app as it is. Take pictures only from the demo sandbox, `web/demo/make-media.sh`, never from a
  real SessionBay.

## Replace a key

A release may bring a new key file if a key that is trusted today signs it. The script shows the change and asks you.
**Replace one key at a time, and go on signing with the one that stays**, since people skip releases: who comes from an old
one knows only the old keys.

| What happened | What to do |
|---|---|
| The spare key is lost | Make a new spare. Put its line in place of the old one. Sign with the main key, as always. |
| The main key is lost | The spare becomes the main key. Make a new spare. Put its line in place of the lost key's. Sign with the old spare, from now on. |
| A key was stolen | The same as if it were lost, and at once. A SessionBay trusts the stolen key until it has that update, so say so in the release notes and in a security advisory. |
| Both are lost | No installed SessionBay can be updated any more. Make two new keys, change the file, and ask everybody to run the one-line installer again. `sign-release.sh` refuses such a release, so sign it by hand, as below. |

By hand, only when both are lost. Check the files as the script would, then sign and publish:

```sh
gh release download v1.2.0 --dir draft && cd draft && shasum -a 256 -c SHA256SUMS
ssh-keygen -Y sign -f ~/.ssh/sessionbay-release-main -n sessionbay-release SHA256SUMS
gh release upload v1.2.0 SHA256SUMS.sig && gh release edit v1.2.0 --draft=false --latest
```

A SessionBay that knows neither key of today's releases (it missed two replacements) refuses the update. Running the
one-line installer again helps there too.

## What is checked

- `SHA256SUMS.sig` is an OpenSSH signature of `SHA256SUMS`, made for the purpose `sessionbay-release`. `SHA256SUMS` has the
  checksum of each archive, and the archives have the version in their names. So the files and the version are both covered.
- `sessionbay update` and the app verify the signature first, then the version, then the checksum. If one is wrong or missing,
  nothing is installed. They never go to an older version.
- `install.sh` does the same with `ssh-keygen`, and does not replace a newer SessionBay by an older one.
- **The first install trusts GitHub.** `install.sh` comes from the same place as the release, so who could replace the one
  could replace the other. To check by hand, take the keys from somewhere else, such as a clone you already have:

  ```sh
  awk '$1 == "ssh-ed25519" { print "release", $1, $2 }' internal/update/release-keys > signers
  ssh-keygen -Y verify -f signers -I release -n sessionbay-release -s SHA256SUMS.sig < SHA256SUMS
  ```


## Chromium and DevTools pins

Browser uses the publisher's portable Linux archives and unchanged notarized macOS applications. To update Chromium, pin
the four asset digests in `internal/browser/runtime/releases.go`. Keep the previous catalog record so an installation that
defers the update can still use its existing Chromium and DevTools pair. Use the new Chromium revision's `DEPS` to pin the
matching Chromium DevTools frontend, then build its bundled `devtools_frontend_resources` GN target. Package it with
`packaging/browser-devtools.sh`, verify the archive with `packaging/verify_browser_devtools.py`, and update the embedded
archive and checksum in `internal/browser`. The archive includes the upstream license inventory.

Run the native Browser matrix on Linux x64 and arm64 and macOS Intel and Apple Silicon: CI does that for a pull request that
changes Browser. Confirm the normal renderer
sandbox, platform signing checks, TLS verification, proxy restrictions, and the hosted inspector with the pinned pair.
