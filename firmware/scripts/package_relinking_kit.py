"""Create an evidence-preserving firmware relinking kit from a PlatformIO build.

The kit deliberately distinguishes files copied from the local build from
components whose corresponding source is not present in PlatformIO's installed
framework package. It must be reviewed with the release before publication.
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import json
import pathlib
import re
import shlex
import shutil
import tarfile
import tempfile
import urllib.request


PROJECT_DIR = pathlib.Path(__file__).resolve().parents[1]
DEFAULT_FRAMEWORK = pathlib.Path.home() / ".platformio/packages/framework-arduinoespressif32"
DEFAULT_PACKAGES = pathlib.Path.home() / ".platformio/packages"
DEFAULT_PLATFORM = pathlib.Path.home() / ".platformio/platforms/espressif32"
APP_FILES = ("platformio.ini", "src", "include", "scripts/package_firmware.py")
FRAMEWORK_SOURCE_PATHS = (
    "cores",
    "libraries",
    "variants",
    "tools/partitions",
    "tools/gen_esp32part.py",
    "tools/platformio-build.py",
    "tools/platformio-build-esp32.py",
    "CMakeLists.txt",
    "Kconfig.projbuild",
    "boards.txt",
    "programmers.txt",
    "package.json",
)
PACKAGE_NAMES = ("framework-arduinoespressif32", "toolchain-xtensa-esp32", "tool-esptoolpy", "tool-scons")
SDK_LICENSE_URLS = {
    "ESP-IDF-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/esp-idf/38eeba213a/LICENSE",
    "argtable3-BSD-3-Clause.txt": "https://raw.githubusercontent.com/espressif/esp-idf/38eeba213a/components/console/argtable3/LICENSE",
    "linenoise-BSD-2-Clause.txt": "https://raw.githubusercontent.com/espressif/esp-idf/38eeba213a/components/console/linenoise/LICENSE",
    "FreeMODBUS-BSD-3-Clause.txt": "https://raw.githubusercontent.com/espressif/esp-idf/38eeba213a/components/freemodbus/LICENSE",
    "FreeRTOS-MIT.txt": "https://raw.githubusercontent.com/espressif/esp-idf/38eeba213a/components/freertos/LICENSE.md",
    "newlib-COPYING.txt": "https://raw.githubusercontent.com/espressif/esp-idf/38eeba213a/components/newlib/COPYING.NEWLIB",
    "nghttp2-MIT.txt": "https://raw.githubusercontent.com/espressif/esp-idf/38eeba213a/components/nghttp/COPYING",
    "wpa_supplicant-BSD-3-Clause.txt": "https://raw.githubusercontent.com/espressif/esp-idf/38eeba213a/components/wpa_supplicant/COPYING",
    "Asio-Boost-1.0.txt": "https://raw.githubusercontent.com/espressif/asio/f31694c9f1746ba189a4bcae2e34db15135ddb22/asio/LICENSE_1_0.txt",
    "ESP32-Bluetooth-binaries-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/esp32-bt-lib/e43c9b121f7fac89b73c56077ede5901f64643cd/LICENSE",
    "TinyCBOR-MIT.txt": "https://raw.githubusercontent.com/intel/tinycbor/7c349dbb6b8d76db39383b226d3ebdf59b8ab37d/LICENSE",
    "CMock-MIT.txt": "https://raw.githubusercontent.com/ThrowTheSwitch/CMock/eeecc49ce8af123cf8ad40efdb9673e37b56230f/LICENSE.txt",
    "libcoap-BSD-2-Clause.txt": "https://raw.githubusercontent.com/obgm/libcoap/3aa11612c143c9734d72022720f33e12506f7a2c/LICENSE",
    "ESP-PHY-binaries-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/esp-phy-lib/dcfdccf6cc2fc02d0886624b7998c890d1a19b28/LICENSE",
    "ESP32-WiFi-binaries-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/esp32-wifi-lib/f2aae4d44ec7908013066e69d29b9948846c335c/LICENSE",
    "Expat-MIT.txt": "https://raw.githubusercontent.com/libexpat/libexpat/454c6105bc2d0ea2521b8f8f7a5161c2abd8c386/expat/COPYING",
    "cJSON-MIT.txt": "https://raw.githubusercontent.com/DaveGamble/cJSON/87d8f0961a01bf09bef98ff89bae9fdec42181ee/LICENSE",
    "libsodium-ISC.txt": "https://raw.githubusercontent.com/jedisct1/libsodium/4f5e89fa84ce1d178a6765b8b46f2b6f91216677/LICENSE",
    "lwIP-BSD-3-Clause.txt": "https://raw.githubusercontent.com/espressif/esp-lwip/a45be9e438f6cf9c54ec150581819c3b95d5af6b/COPYING",
    "Mbed-TLS-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/mbedtls/2b8e772fc1cb0732cda3bae7d1e9d6f4cfaf63d9/LICENSE",
    "ESP-MQTT-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/esp-mqtt/bb9c8af9d552b608dd3aabf9617bde757a538ebe/LICENSE",
    "protobuf-c-BSD-2-Clause.txt": "https://raw.githubusercontent.com/protobuf-c/protobuf-c/abc67a11c6db271bedbb9f58be85d6f4e2ea8389/LICENSE",
    "SPIFFS-MIT.txt": "https://raw.githubusercontent.com/pellepl/spiffs/0dbb3f71c5f6fae3747a9d935372773762baf852/LICENSE",
    "esp_littlefs-MIT.txt": "https://raw.githubusercontent.com/joltwallet/esp_littlefs/41873c2/LICENSE",
    "littlefs-core-BSD-3-Clause.txt": "https://raw.githubusercontent.com/littlefs-project/littlefs/f53a0cc961a8acac85f868b431d2f3e58e447ba3/LICENSE.md",
    "ESP-DL-MIT.txt": "https://raw.githubusercontent.com/espressif/esp-dl/0632d24/LICENSE",
    "ESP-RainMaker-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/esp-rainmaker/d8e9345/LICENSE",
    "ESP-Insights-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/esp-insights/203a87f671710295579404f7d4c62a8a5e25ae7c/LICENSE",
    "RainMaker-Common-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/esp-rainmaker-common/0036343819c5bf0b02504c7ac54600243f9165cf/LICENSE",
    "ESP32-Camera-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/esp32-camera/f0bb429/LICENSE",
    "ESP-DSP-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/esp-dsp/9b4a8b4/LICENSE",
    "TinyUSB-MIT.txt": "https://raw.githubusercontent.com/hathach/tinyusb/a0e5626bc/LICENSE",
    "FatFs-license-source-notice.h": "https://raw.githubusercontent.com/espressif/esp-idf/38eeba213a/components/fatfs/src/ff.h",
    "jsmn-MIT-source-notice.h": "https://raw.githubusercontent.com/espressif/esp-idf/38eeba213a/components/jsmn/include/jsmn.h",
    "Unity-MIT.txt": "https://raw.githubusercontent.com/ThrowTheSwitch/Unity/7d2bf62b7e6afaf38153041a9d53c21aeeca9a25/docs/license.txt",
    "qrcode-Project-Nayuki-MIT-source-notice.c": "https://raw.githubusercontent.com/espressif/esp-rainmaker/d8e9345/components/qrcode/src/qrcodegen.c",
    "json-generator-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/json_generator/17507cce331e8e2056593dc01f5adf0a8b6f63ef/LICENSE",
    "json-parser-Apache-2.0.txt": "https://raw.githubusercontent.com/espressif/json_parser/8a60b7aa5e9b790686a73c4f992bf0b988a45b7f/LICENSE",
}

SDK_LICENSE_SCOPE = """# SDK archive license scope

The exact archive names selected by the linker map are in
`../../linker-inputs/esp-idf/ARCHIVES.txt`. The complete linker command also
names archives that contribute no members to this ELF; those archives are
still shipped so the command can be replayed without editing it.

- ESP-IDF's own components use `ESP-IDF-Apache-2.0.txt` except where the
  component-specific texts below apply.
- Wi-Fi, Bluetooth controller, and PHY binary archives use their separately
  pinned Espressif repository Apache-2.0 texts.
- lwIP, Mbed TLS, newlib, FreeRTOS, wpa_supplicant, nghttp2, protobuf-c,
  TinyCBOR, Asio, Expat, libsodium, SPIFFS, CMock, Unity, FatFs, jsmn,
  argtable3, linenoise, libcoap, and FreeMODBUS use the correspondingly named
  files in this directory.
- ESP-DL, ESP RainMaker, ESP Insights, RainMaker Common, ESP32 Camera (also
  covering fb_gfx), ESP-DSP, esp_littlefs and its littlefs core use their
  separately pinned files in this directory. RainMaker's Apache-2.0 text also
  covers its in-tree qrcode, GPIO button, WS2812, schedule, diagnostics, and
  related component archives unless a source header states otherwise.

`SOURCES.tsv` records the immutable upstream URL used for every text. Source
headers copied under `linker-inputs/esp-idf/include/` retain file-level notices.
This mapping records release evidence and does not provide legal certification.
"""


def require(path: pathlib.Path, description: str) -> pathlib.Path:
    if not path.exists():
        raise SystemExit(f"missing {description}: {path}")
    return path


def copy_path(source: pathlib.Path, destination: pathlib.Path) -> None:
    if source.is_dir():
        shutil.copytree(source, destination, symlinks=True, dirs_exist_ok=True)
    else:
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(source, destination)


def sha256(path: pathlib.Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def tree_manifest(root: pathlib.Path) -> list[dict[str, str]]:
    rows: list[dict[str, str]] = []
    for path in sorted(root.rglob("*")):
        if path.is_file():
            rows.append({"path": path.relative_to(root).as_posix(), "sha256": sha256(path)})
    return rows


def deterministic_tar_gz(source: pathlib.Path, output: pathlib.Path) -> None:
    def normalize(info: tarfile.TarInfo) -> tarfile.TarInfo:
        info.uid = 0
        info.gid = 0
        info.uname = "root"
        info.gname = "root"
        info.mtime = 0
        return info

    with output.open("wb") as raw:
        with gzip.GzipFile(filename="", mode="wb", fileobj=raw, mtime=0) as compressed:
            with tarfile.open(fileobj=compressed, mode="w", format=tarfile.GNU_FORMAT) as archive:
                archive.add(source, arcname=source.name, filter=normalize)


def choose_lgpl(path: pathlib.Path | None, packages: pathlib.Path, toolchain: str) -> pathlib.Path:
    if path is None:
        path = packages / toolchain / "share/licenses/gcc/COPYING.LIB"
    return require(path, "LGPL-2.1 license text")


def choose_apache(path: pathlib.Path | None, platform: pathlib.Path) -> pathlib.Path:
    return require(path or platform / "LICENSE", "Apache-2.0 license text")


def resolve_platform(path: pathlib.Path) -> pathlib.Path:
    if path.exists():
        return path
    versioned = path.parent / "espressif32@6.10.0"
    return require(versioned, "PlatformIO ESP32 platform")


def download_sdk_licenses(destination: pathlib.Path) -> None:
    destination.mkdir(parents=True, exist_ok=True)
    for name, url in SDK_LICENSE_URLS.items():
        try:
            with urllib.request.urlopen(url, timeout=30) as response:
                data = response.read()
        except Exception as error:
            raise SystemExit(f"could not download pinned SDK license {url}: {error}") from error
        if len(data) < 100:
            raise SystemExit(f"unexpectedly short SDK license from {url}")
        (destination / name).write_bytes(data)


def extract_link_command(verbose_log: pathlib.Path, gxx: str, env_name: str) -> str:
    prefix = f"{gxx} -o .pio/build/{env_name}/firmware.elf"
    matches = [line for line in verbose_log.read_text(errors="replace").splitlines() if line.startswith(prefix)]
    if len(matches) != 1:
        raise SystemExit(f"expected one final linker command in {verbose_log} for {prefix}, found {len(matches)}")
    return matches[0]


def portable_link_command(command: str, framework: pathlib.Path, env_name: str, sdk_target: str) -> str:
    replacements = (
        (str(PROJECT_DIR / f".pio/build/{env_name}/firmware.map"), "relinked/firmware.map"),
        (f".pio/build/{env_name}/firmware.elf", "relinked/firmware.elf"),
        (f".pio/build/{env_name}/", "linker-inputs/platformio-build/"),
        (str(framework / "tools/sdk" / sdk_target), "linker-inputs/esp-idf"),
    )
    result = command
    for old, new in replacements:
        result = result.replace(old, new)
    return result


def sanitize_text(text: str, args: argparse.Namespace) -> str:
    replacements = (
        (str(PROJECT_DIR), "/wakebox/firmware"),
        (str(args.framework), "/platformio/packages/framework-arduinoespressif32"),
        (str(args.packages), "/platformio/packages"),
        (str(args.platform), "/platformio/platforms/espressif32@6.10.0"),
    )
    for old, new in replacements:
        text = text.replace(old, new)
    return text


def package_metadata(packages: pathlib.Path, toolchain: str) -> dict[str, object]:
    metadata: dict[str, object] = {}
    names = tuple(toolchain if name == "toolchain-xtensa-esp32" else name for name in PACKAGE_NAMES)
    for name in names:
        package_json = require(packages / name / "package.json", f"{name} package metadata")
        metadata[name] = json.loads(package_json.read_text())
    return metadata


def installed_package_manifest(packages: pathlib.Path, framework: pathlib.Path, platform: pathlib.Path, toolchain: str) -> list[dict[str, str]]:
    names = tuple(toolchain if name == "toolchain-xtensa-esp32" else name for name in PACKAGE_NAMES)
    roots = {"framework-arduinoespressif32": framework, "platform-espressif32": platform}
    roots.update({name: packages / name for name in names if name != "framework-arduinoespressif32"})
    rows: list[dict[str, str]] = []
    for name, root in sorted(roots.items()):
        require(root, f"installed package {name}")
        for row in tree_manifest(root):
            rows.append({"path": f"{name}/{row['path']}", "sha256": row["sha256"]})
    return rows


def copy_sdk_linker_inputs(build_map: pathlib.Path, framework: pathlib.Path, sdk_target: str, destination: pathlib.Path) -> list[str]:
    sdk_root = framework / "tools/sdk" / sdk_target
    expression = re.compile(re.escape(str(sdk_root)) + r"/[^\s()]+?\.a")
    archives = sorted({pathlib.Path(match.group(0)) for match in expression.finditer(build_map.read_text(errors="replace"))})
    if not archives:
        raise SystemExit(f"no SDK archives found in linker map: {build_map}")
    copied: list[str] = []
    for archive in archives:
        require(archive, "SDK archive selected by linker map")
        relative = archive.relative_to(sdk_root)
        copy_path(archive, destination / relative)
        copied.append(relative.as_posix())
    for relative in ("sdkconfig", "ld", "include"):
        copy_path(require(sdk_root / relative, f"SDK linker input {relative}"), destination / relative)
    copy_path(
        require(framework / "tools/sdk/versions.txt", "SDK source provenance"),
        destination / "versions.txt",
    )
    return copied


def read_wakebox_version(project_dir: pathlib.Path) -> str:
    ini = require(project_dir / "platformio.ini", "PlatformIO configuration").read_text()
    match = re.search(r"^\s*custom_wakebox_version\s*=\s*([^\s#]+)", ini, re.MULTILINE)
    if not match:
        raise SystemExit("missing custom_wakebox_version in firmware/platformio.ini")
    return match.group(1)


def write_release_notes(
    root: pathlib.Path, args: argparse.Namespace, metadata: dict[str, object], version: str
) -> None:
    (root / "README.md").write_text(
        "# WakeBox firmware relinking kit\n\n"
        "This kit was generated from a local PlatformIO build. It contains the WakeBox "
        "application source and objects, the Arduino-ESP32 source files available in "
        "the installed framework package, package checksums, build evidence, and license notices.\n\n"
        "It contains the exact application objects, built Arduino/dependency archives, "
        "ESP-IDF SDK archives, linker scripts, and final link command from WakeBox "
        f"{version} ({args.env}). "
        "Run `./relink.sh`; a successful run creates `relinked/firmware.elf`.\n\n"
        f"The script uses `{args.gxx}` from `PATH`; when PlatformIO is installed "
        "in its default location it also checks "
        f"`$HOME/.platformio/packages/{args.toolchain}/bin`. The pinned package version "
        "is recorded in `metadata/packages.json`.\n\n"
        "This is release engineering material, not legal certification. See "
        "`SDK_PROVENANCE.md` for the scope and limits of the SDK notice inventory.\n"
    )
    (root / "REBUILD_COMMAND.txt").write_text(
        f"platformio run --project-dir firmware --environment {args.env}\n"
    )
    (root / "SDK_PROVENANCE.md").write_text(
        "# SDK provenance and notice scope\n\n"
        "The inspected linker map selects precompiled ESP-IDF archives. This kit copies those "
        "archives, the SDK headers, linker scripts, and `sdkconfig` to support relinking. "
        "ESP-IDF is Apache-2.0, so its source is not required merely because the Arduino core "
        "is LGPL; the LGPL relinking materials are the Arduino source and WakeBox objects in "
        "this kit.\n\n"
        "The exact SDK provenance from Arduino 2.0.17 `tools/sdk/versions.txt` is:\n\n"
        "| Component | Revision | Source |\n| --- | --- | --- |\n"
        "| ESP-IDF | v4.4.7 `38eeba213a` | https://github.com/espressif/esp-idf/tree/38eeba213a |\n"
        "| Arduino integration | idf-38eeba213a `d75795f5` | https://github.com/espressif/arduino-esp32/tree/d75795f5 |\n"
        "| ESP-DL | `0632d24` | https://github.com/espressif/esp-dl/tree/0632d24 |\n"
        "| ESP RainMaker | `d8e9345` | https://github.com/espressif/esp-rainmaker/tree/d8e9345 |\n"
        "| esp32-camera | `f0bb429` | https://github.com/espressif/esp32-camera/tree/f0bb429 |\n"
        "| esp_littlefs | `41873c2` | https://github.com/joltwallet/esp_littlefs/tree/41873c2 |\n"
        "| esp-dsp | `9b4a8b4` | https://github.com/espressif/esp-dsp/tree/9b4a8b4 |\n"
        "| TinyUSB | `a0e5626bc` | https://github.com/hathach/tinyusb/tree/a0e5626bc |\n\n"
        "`linker-inputs/esp-idf/ARCHIVES.txt` is the per-archive inventory selected by the "
        "linker map. `licenses/sdk/` contains the authoritative license texts from the exact "
        "ESP-IDF revision and its pinned submodules, including the separately versioned Wi-Fi, "
        "Bluetooth, and PHY binary repositories. `licenses/sdk/SOURCES.tsv` records every "
        "download URL. This is an evidence bundle rather than legal certification; individual "
        "object-level attribution remains governed by the corresponding source headers and "
        "repository history. Metadata follows:\n\n"
        f"```json\n{json.dumps(metadata, indent=2, sort_keys=True)}\n```\n"
    )
    (root / "BUILD_INPUTS.md").write_text(
        "# Build inputs\n\n"
        "Local absolute paths are intentionally omitted from this public artifact.\n\n"
        "The copied `build/firmware.map` identifies every archive selected by the linker. "
        "The copied `application-objects/` directory contains the compiled WakeBox source "
        "objects from this build.\n"
    )


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--env", default="esp32dev")
    parser.add_argument("--sdk-target", default="esp32")
    parser.add_argument("--toolchain", default="toolchain-xtensa-esp32")
    parser.add_argument("--gxx", default="xtensa-esp32-elf-g++")
    parser.add_argument("--build-dir", type=pathlib.Path)
    parser.add_argument("--framework", type=pathlib.Path, default=DEFAULT_FRAMEWORK)
    parser.add_argument("--packages", type=pathlib.Path, default=DEFAULT_PACKAGES)
    parser.add_argument("--platform", type=pathlib.Path, default=DEFAULT_PLATFORM)
    parser.add_argument("--lgpl-license", type=pathlib.Path)
    parser.add_argument("--apache-license", type=pathlib.Path)
    parser.add_argument("--verbose-log", type=pathlib.Path, required=True)
    parser.add_argument("--output", type=pathlib.Path, default=PROJECT_DIR / "dist/wakebox-relinking-kit.tar.gz")
    parser.add_argument("--skip-dist-sums", action="store_true")
    args = parser.parse_args()

    if args.build_dir is None:
        args.build_dir = PROJECT_DIR / ".pio/build" / args.env
    build_dir = require(args.build_dir, "PlatformIO build directory")
    framework = require(args.framework, "Arduino framework package")
    platform = resolve_platform(args.platform)
    args.platform = platform
    app_objects = require(build_dir / "src", "WakeBox application objects")
    require(build_dir / "firmware.map", "linker map")
    lgpl_license = choose_lgpl(args.lgpl_license, args.packages, args.toolchain)
    apache_license = choose_apache(args.apache_license, platform)
    verbose_log = require(args.verbose_log, "verbose PlatformIO build log")
    link_command = extract_link_command(verbose_log, args.gxx, args.env)
    metadata = package_metadata(args.packages, args.toolchain)
    metadata["platform-espressif32"] = json.loads(require(platform / "platform.json", "PlatformIO platform metadata").read_text())
    args.output.parent.mkdir(parents=True, exist_ok=True)

    with tempfile.TemporaryDirectory(prefix="wakebox-relinking-", dir=args.output.parent) as temporary:
        stage = pathlib.Path(temporary) / "wakebox-relinking-kit"
        stage.mkdir()

        for relative in APP_FILES:
            copy_path(require(PROJECT_DIR / relative, f"application input {relative}"), stage / "application" / relative)
        copy_path(require(PROJECT_DIR / "THIRD_PARTY_NOTICES.md", "firmware notices"), stage / "notices/THIRD_PARTY_NOTICES.md")
        copy_path(require(PROJECT_DIR.parent / "LICENSE", "WakeBox MIT license"), stage / "licenses/WakeBox-MIT.txt")
        copy_path(lgpl_license, stage / "licenses/LGPL-2.1.txt")
        copy_path(apache_license, stage / "licenses/Apache-2.0.txt")
        libdeps_dir = PROJECT_DIR / ".pio/libdeps" / args.env
        copy_path(require(libdeps_dir / "ArduinoJson/LICENSE.txt", "ArduinoJson license"), stage / "licenses/ArduinoJson-MIT.txt")
        copy_path(require(libdeps_dir / "WakeOnLan/LICENSE", "WakeOnLan license"), stage / "licenses/WakeOnLan-MIT.txt")
        toolchain_licenses = args.packages / args.toolchain / "share/licenses/gcc"
        copy_path(require(toolchain_licenses / "COPYING3", "GCC GPL-3.0 license"), stage / "licenses/toolchain/GCC-GPL-3.0.txt")
        copy_path(require(toolchain_licenses / "COPYING.RUNTIME", "GCC Runtime Library Exception"), stage / "licenses/toolchain/GCC-Runtime-Library-Exception.txt")
        download_sdk_licenses(stage / "licenses/sdk")
        (stage / "licenses/sdk/SOURCES.tsv").write_text(
            "file\turl\n" + "".join(f"{name}\t{url}\n" for name, url in sorted(SDK_LICENSE_URLS.items()))
        )
        (stage / "licenses/sdk/README.md").write_text(SDK_LICENSE_SCOPE)

        for relative in FRAMEWORK_SOURCE_PATHS:
            copy_path(require(framework / relative, f"framework source {relative}"), stage / "source/arduino-esp32" / relative)
        for dependency in ("ArduinoJson", "WakeOnLan"):
            copy_path(
                require(libdeps_dir / dependency, f"dependency source {dependency}"),
                stage / "source/dependencies" / dependency,
            )

        for path in sorted(app_objects.glob("*.o")):
            copy_path(path, stage / "application-objects" / path.name)
        for path in sorted(build_dir.rglob("*.a")):
            copy_path(path, stage / "linker-inputs/platformio-build" / path.relative_to(build_dir))
        for path in sorted(build_dir.rglob("*.ld")):
            copy_path(path, stage / "linker-inputs/platformio-build" / path.relative_to(build_dir))
        for path in sorted(app_objects.glob("*.o")):
            copy_path(path, stage / "linker-inputs/platformio-build/src" / path.name)
        for filename in ("firmware.elf", "partitions.bin"):
            copy_path(require(build_dir / filename, f"build evidence {filename}"), stage / "build" / filename)
        (stage / "build/firmware.map").write_text(
            sanitize_text(require(build_dir / "firmware.map", "build evidence firmware.map").read_text(errors="replace"), args)
        )
        linker_archives = copy_sdk_linker_inputs(build_dir / "firmware.map", framework, args.sdk_target, stage / "linker-inputs/esp-idf")
        sdk_root = framework / "tools/sdk" / args.sdk_target
        for directory in ("lib", "dio_qspi", "dio_opi", "qio_qspi", "qio_opi", "opi_opi"):
            subdir = sdk_root / directory
            if not subdir.exists():
                continue
            for pattern in ("*.a", "*.ld"):
                for path in sorted(subdir.rglob(pattern)):
                    relative = path.relative_to(sdk_root)
                    copy_path(path, stage / "linker-inputs/esp-idf" / relative)
        (stage / "linker-inputs/esp-idf/ARCHIVES.txt").write_text("\n".join(linker_archives) + "\n")
        command = portable_link_command(link_command, framework, args.env, args.sdk_target)
        (stage / "LINK_COMMAND.txt").write_text(command + "\n")
        relink = stage / "relink.sh"
        relink.write_text(
            "#!/bin/sh\nset -eu\n"
            f"if ! command -v {args.gxx} >/dev/null 2>&1; then\n"
            f"  PATH=\"$HOME/.platformio/packages/{args.toolchain}/bin:$PATH\"\n"
            "fi\n"
            f"command -v {args.gxx} >/dev/null 2>&1 || {{ "
            f"echo 'missing pinned {args.gxx} toolchain on PATH' >&2; exit 1; }}\n"
            "mkdir -p relinked\n" + command + "\n"
        )
        relink.chmod(0o755)
        package_names = tuple(args.toolchain if name == "toolchain-xtensa-esp32" else name for name in PACKAGE_NAMES)
        for package_name in package_names:
            copy_path(args.packages / package_name / "package.json", stage / "metadata/packages" / f"{package_name}.json")
        copy_path(platform / "platform.json", stage / "metadata/packages/platform-espressif32.json")
        (stage / "metadata/packages.json").write_text(json.dumps(metadata, indent=2, sort_keys=True) + "\n")
        (stage / "metadata/installed-package-SHA256SUMS").write_text(
            "\n".join(
                f"{row['sha256']}  {row['path']}"
                for row in installed_package_manifest(args.packages, framework, platform, args.toolchain)
            )
            + "\n"
        )
        version = read_wakebox_version(PROJECT_DIR)
        write_release_notes(stage, args, metadata, version)
        (stage / "SHA256SUMS").write_text(
            "\n".join(f"{row['sha256']}  {row['path']}" for row in tree_manifest(stage) if row["path"] != "SHA256SUMS") + "\n"
        )

        deterministic_tar_gz(stage, args.output)
    if not args.skip_dist_sums:
        dist_files = sorted(
            path for path in args.output.parent.iterdir()
            if path.is_file() and (
                path == args.output
                or path.name == "manifest.json"
                or path.name.startswith(f"wakebox-{version}-") and path.suffix == ".bin"
            )
        )
        (args.output.parent / "SHA256SUMS").write_text(
            "".join(f"{sha256(path)}  {path.name}\n" for path in dist_files)
        )
    print(args.output)


if __name__ == "__main__":
    main()
