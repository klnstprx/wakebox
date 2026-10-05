"""Package a Linux relay binary together with its dependency notices."""

import argparse
import gzip
import hashlib
import pathlib
import shutil
import tarfile
import tempfile


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", required=True)
    parser.add_argument("--binary", type=pathlib.Path, required=True)
    parser.add_argument("--licenses", type=pathlib.Path, required=True)
    parser.add_argument("--license-report", type=pathlib.Path, required=True)
    parser.add_argument("--go-license", type=pathlib.Path, required=True)
    parser.add_argument("--output-dir", type=pathlib.Path, required=True)
    args = parser.parse_args()
    if not args.version or any(c not in "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ.-" for c in args.version):
        parser.error("version must be a release identifier")
    for path in (args.binary, args.license_report, args.go_license):
        if not path.is_file():
            parser.error("missing release input: " + str(path))
    if not args.licenses.is_dir() or not any(args.licenses.rglob("LICENSE*")):
        parser.error("dependency license directory is missing or empty")
    root = pathlib.Path(__file__).resolve().parents[2]
    args.output_dir.mkdir(parents=True, exist_ok=True)
    name = "wakebox-" + args.version + "-linux-amd64"
    output = args.output_dir / (name + ".tar.gz")
    with tempfile.TemporaryDirectory(prefix="wakebox-relay-package-") as temporary:
        stage = pathlib.Path(temporary) / name
        stage.mkdir()
        shutil.copyfile(args.binary, stage / "relay")
        (stage / "relay").chmod(0o755)
        for source, destination in (
            (root / "LICENSE", stage / "LICENSE"),
            (root / "THIRD_PARTY_NOTICES.md", stage / "THIRD_PARTY_NOTICES.md"),
            (root / "firmware/THIRD_PARTY_NOTICES.md", stage / "licenses/firmware/THIRD_PARTY_NOTICES.md"),
            (root / "relay/internal/ui/static/ESP_WEB_TOOLS_LICENSE.txt", stage / "licenses/ESP_WEB_TOOLS.txt"),
            (root / "relay/internal/ui/static/ESP_WEB_TOOLS_DEPENDENCY_LICENSES.txt", stage / "licenses/ESP_WEB_TOOLS_DEPENDENCIES.txt"),
            (root / "relay/internal/ui/static/esptool-v4.7.0-source.tar.gz", stage / "licenses/ESP32-flasher-stub-source.tar.gz"),
            (args.go_license, stage / "licenses/Go.txt"),
            (args.license_report, stage / "licenses/dependencies.csv"),
        ):
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(source, destination)
        shutil.copytree(args.licenses, stage / "licenses/dependencies")
        (stage / "README.txt").write_text(
            "WakeBox " + args.version + " relay for Linux amd64\n\n"
            "Run ./relay serve with WAKEBOX_DB set to an absolute SQLite path\n"
            "and WAKEBOX_BASE_URL set to your public HTTPS origin.\n"
            "Registration is disabled by default; when enabled it requires an invite.\n"
            "Deployment and recovery: https://github.com/klnstprx/wakebox/blob/main/docs/USAGE.md\n"
            "This package includes WakeBox's MIT license and dependency notices.\n"
        )
        checks = []
        for path in sorted(stage.rglob("*")):
            if path.is_file():
                checks.append(hashlib.sha256(path.read_bytes()).hexdigest() + "  " + path.relative_to(stage).as_posix())
        (stage / "SHA256SUMS").write_text("\n".join(checks) + "\n")
        def portable_metadata(info):
            info.uid = info.gid = 0
            info.uname = info.gname = ""
            info.mtime = 0
            return info
        with output.open("wb") as raw:
            with gzip.GzipFile(filename="", mode="wb", fileobj=raw, mtime=0) as compressed:
                with tarfile.open(fileobj=compressed, mode="w") as archive:
                    archive.add(stage, arcname=name, filter=portable_metadata)
    (args.output_dir / "SHA256SUMS").write_text(hashlib.sha256(output.read_bytes()).hexdigest() + "  " + output.name + "\n")
    print(output)


if __name__ == "__main__":
    main()
