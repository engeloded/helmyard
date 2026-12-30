"""Package the reviewed M150 hosted resources and their upstream notices."""

import gzip
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import sys
import tarfile
import tempfile
import xml.etree.ElementTree as ET


BOOTSTRAP = "f3f28514e02fcf7bb9a7062e287758ee821741eb"
DEPS_SHA256 = "974dd93d6a5c27424be36b5b653f95af6708b25f5a2f1316acfce2fae8a67f08"


def read_regular(directory, name):
    relative = PurePosixPath(name)
    path = directory / relative
    if relative.is_absolute() or relative.as_posix() != name or ".." in relative.parts:
        raise ValueError(f"Invalid bundle input path: {name}")
    if not path.is_file() or path.resolve() != path:
        raise ValueError(f"Missing or nonregular bundle input: {name}")
    return path.read_bytes()


def runtime_files(generated):
    expected = json.loads(read_regular(generated, "expected_grd_files.json"))
    built = json.loads(read_regular(generated, "input_grd_files.json"))
    grd = ET.fromstring(read_regular(generated, "front_end/devtools_resources.grd"))
    hosted = [
        f"front_end/{entry.attrib['resource_path']}"
        for entry in grd.findall("./release/includes/include")
        if "resource_path" in entry.attrib
    ]
    if (
        len(set(expected)) != len(expected)
        or sorted(expected) != sorted(built)
        or sorted(expected) != sorted(hosted)
        or any(not name.startswith("front_end/") for name in expected)
    ):
        raise ValueError("Declared, generated and GRD hosted inventories differ")
    read_regular(generated, "assert_grd.stamp")
    read_regular(generated, "assert_third_party_readmes.stamp")
    return {name: read_regular(generated, name) for name in expected}


def license_files(source):
    third_party = source / "front_end/third_party"
    required = set(json.loads(read_regular(third_party, "additional_readme_paths.json")))
    readmes = sorted(third_party.rglob("README.chromium"))
    present = {readme.parent.relative_to(third_party).as_posix() for readme in readmes}
    if not required <= present:
        raise ValueError("Missing upstream mandated notices")
    files = {"licenses/LICENSE": read_regular(source, "LICENSE")}
    for readme in readmes:
        name = readme.relative_to(third_party).as_posix()
        metadata = read_regular(third_party, name)
        declarations = re.findall(r"^License File: (.+)$", metadata.decode(), re.MULTILINE)
        if len(declarations) != 1:
            raise ValueError(f"Missing or ambiguous license for {name}")
        license_name = (PurePosixPath(name).parent / declarations[0]).as_posix()
        files[f"licenses/third_party/{name}"] = metadata
        files[f"licenses/third_party/{license_name}"] = read_regular(third_party, license_name)
    return files


def write_bundle(output, payload, provenance, expected_manifest):
    files = {name: hashlib.sha256(data).hexdigest() for name, data in payload.items()}
    manifest = (json.dumps({**provenance, "files": files}, sort_keys=True, indent=2) + "\n").encode()
    manifest_hash = hashlib.sha256(manifest).hexdigest()
    if manifest_hash != expected_manifest:
        raise ValueError(f"DevTools manifest SHA-256 differs from the reviewed build: {manifest_hash}")

    contents = {**payload, "manifest.json": manifest}
    with tempfile.NamedTemporaryFile(dir=output.parent, prefix=".devtools-", delete=False) as raw:
        temporary = Path(raw.name)
        try:
            with gzip.GzipFile(filename="", fileobj=raw, mode="wb", mtime=0) as compressed:
                with tarfile.open(fileobj=compressed, mode="w|", format=tarfile.USTAR_FORMAT) as bundle:
                    for name, data in sorted(contents.items()):
                        member = tarfile.TarInfo(name)
                        member.mode = 0o644
                        member.size = len(data)
                        bundle.addfile(member, io.BytesIO(data))
            raw.close()
            os.replace(temporary, output)
        finally:
            temporary.unlink(missing_ok=True)


def main(source, output):
    pins = json.loads((Path(__file__).resolve().parent.parent / "core/pins.json").read_text())
    deps_digest = hashlib.sha256(read_regular(source, "DEPS")).hexdigest()
    if deps_digest != DEPS_SHA256:
        raise ValueError("DevTools DEPS SHA-256 differs from the reviewed source")
    provenance = {
        "chromium_revision": pins["chromium"]["revision"],
        "chromium_version": pins["chromium"]["version"],
        "devtools_revision": pins["devtools_frontend"]["revision"],
        "depot_tools_revision": BOOTSTRAP,
        "devtools_deps_sha256": deps_digest,
    }
    payload = runtime_files(source / "out/Hosted/gen") | license_files(source)
    write_bundle(output, payload, provenance, pins["devtools_frontend"]["manifest_sha256"])


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(f"Usage: {sys.argv[0]} DEVTOOLS_CHECKOUT OUTPUT.tar.gz")
    try:
        main(Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve())
    except (OSError, ValueError) as error:
        sys.exit(str(error))
