"""The releases that the suite installs: this tree, one after it that does not start, and the published one it upgrades."""
import contextlib
import hashlib
import os
import shutil
import subprocess
import urllib.request

from .proxmox import Broken

PUBLISHED = "0.5.0"
THIS, NOT_STARTING = "1.0.0", "1.1.0"
GITHUB = "https://github.com/engeloded/sessionbay/releases/download"
ARCHIVE = "sessionbay-{}-linux-amd64.tar.gz"
KEYS = "internal/update/release-keys"
# It upgrades the database, and then it ends. packaging/update_test.go has the same one.
DOES_NOT_START = {
    "internal/store/goback.go": ("// restoring is", 'func init() { migrations = append(migrations, "CREATE TABLE of_the_next (x INTEGER)") }\n\n// restoring is'),
    "cmd/sessionbay/serve.go": ('\tlog.Printf("listening on', '\tif err := d.Close(); err != nil || version != "" {\n\t\treturn errors.New("a broken release")\n\t}\n\tlog.Printf("listening on'),
    "internal/install/install.go": ("healthTimeout = 60 * time.Second", "healthTimeout = 5 * time.Second"),
}


def run(where, *words, log, stdin=None, env=None):
    with open(log, "ab") as file:
        done = subprocess.run(words, cwd=where, stdin=stdin or subprocess.DEVNULL, stdout=file, stderr=file, env={**os.environ, **(env or {})}, check=False)
    if done.returncode:
        raise Broken(f"{' '.join(words[:4])} ended with {done.returncode}: see {log}")


def git(where, *words, log):
    run(where, "git", "-c", "user.name=suite", "-c", "user.email=suite@example.invalid", "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", *words, log=log)


def build(source, folder, log):
    """Builds and signs both releases in a copy of the tree, with a key that dies with the run."""
    copy, out, key = f"{folder}/source", f"{folder}/releases", f"{folder}/key"
    try:
        _build(source, folder, copy, out, key, log)
    finally:
        shutil.rmtree(copy, ignore_errors=True)
        with contextlib.suppress(FileNotFoundError):
            os.remove(key)
    return out


def _build(source, folder, copy, out, key, log):
    run(folder, "git", "clone", "--quiet", "--no-hardlinks", source, copy, log=log)
    run(folder, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "suite", "-f", key, log=log)
    run(copy, "make", "web", log=log)
    shutil.copyfile(f"{key}.pub", f"{copy}/{KEYS}")
    git(copy, "commit", "-qam", "a key for the test", log=log)
    # Only its own machine is needed, and the scan is for a real release.
    script = f"{copy}/packaging/release.sh"
    with open(script, encoding="utf-8") as file:
        text = file.read()
    with open(script, "w", encoding="utf-8") as file:
        file.write(text.replace('targets="linux-amd64 darwin-arm64 darwin-amd64"', 'targets="linux-amd64"'))
    git(copy, "commit", "-qam", "only Linux", log=log)
    for version in (THIS, NOT_STARTING):
        if version == NOT_STARTING:
            for name, (old, new) in DOES_NOT_START.items():
                with open(f"{copy}/{name}", encoding="utf-8") as file:
                    text = file.read()
                if old not in text:
                    raise Broken(f"{name} has no {old!r}: mend DOES_NOT_START in lab/release.py")
                with open(f"{copy}/{name}", "w", encoding="utf-8") as file:
                    file.write(text.replace(old, new, 1))
            git(copy, "commit", "-qam", "a release that does not start", log=log)
        run(copy, "packaging/release.sh", version, log=log, env={"SESSIONBAY_GOVULNCHECK": "true"})
        with open(f"{copy}/dist/SHA256SUMS", "rb") as sums:
            run(copy, "ssh-keygen", "-q", "-Y", "sign", "-f", key, "-n", "sessionbay-release", f"{copy}/dist/SHA256SUMS", log=log, stdin=sums)
        os.makedirs(out, exist_ok=True)
        os.rename(f"{copy}/dist", f"{out}/{version}")
    with open(f"{out}/latest", "w", encoding="utf-8") as file:
        file.write(THIS + "\n")


def clear(folder):
    """The archives of a run are of no use after it."""
    for name in ("releases", "published"):
        shutil.rmtree(f"{folder}/{name}", ignore_errors=True)


def published(source, folder, log):
    """Downloads the published release, and checks its signature with the keys of this tree, and its sum."""
    at = f"{folder}/published"
    os.makedirs(at)
    archive = ARCHIVE.format(PUBLISHED)
    for name in ("SHA256SUMS", "SHA256SUMS.sig", archive):
        with urllib.request.urlopen(f"{GITHUB}/v{PUBLISHED}/{name}", timeout=120) as answer, open(f"{at}/{name}", "wb") as file:
            shutil.copyfileobj(answer, file)
    with open(f"{source}/{KEYS}", encoding="utf-8") as keys, open(f"{at}/signers", "w", encoding="utf-8") as file:
        file.writelines(f'release namespaces="sessionbay-release" {line}' for line in keys if line.startswith("ssh-"))
    with open(f"{at}/SHA256SUMS", "rb") as sums:
        run(at, "ssh-keygen", "-Y", "verify", "-f", "signers", "-I", "release", "-n", "sessionbay-release", "-s", "SHA256SUMS.sig", log=log, stdin=sums)
    with open(f"{at}/{archive}", "rb") as file:
        got = hashlib.sha256(file.read()).hexdigest()
    with open(f"{at}/SHA256SUMS", encoding="utf-8") as file:
        if not any(line.split() == [got, archive] or line.split() == [got, "*" + archive] for line in file):
            raise Broken(f"the sum of {archive} is not the one that was signed")
    return f"{at}/{archive}"
