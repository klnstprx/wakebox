Import("env")

import hashlib
import json
import pathlib
import shutil


def package_web(source, target, env):
    version = env.GetProjectOption("custom_wakebox_version")
    dist = pathlib.Path(env.subst("$PROJECT_DIR")) / "dist"
    dist.mkdir(parents=True, exist_ok=True)

    parts = []
    for offset, source_path in env.get("FLASH_EXTRA_IMAGES", []):
        src = pathlib.Path(env.subst(str(source_path)))
        if not src.exists():
            continue
        label = src.stem.replace("boot_app0", "boot-app0")
        name = f"wakebox-{version}-{label}.bin"
        shutil.copyfile(src, dist / name)
        parts.append({"path": name, "offset": int(str(offset), 0)})

    app = pathlib.Path(env.subst("$BUILD_DIR/${PROGNAME}.bin"))
    app_name = f"wakebox-{version}-firmware.bin"
    shutil.copyfile(app, dist / app_name)
    app_offset = int(str(env.get("ESP32_APP_OFFSET", "0x10000")), 0)
    parts.append({"path": app_name, "offset": app_offset})
    parts.sort(key=lambda item: item["offset"])

    manifest = {
        "name": "WakeBox",
        "version": version,
        "new_install_prompt_erase": True,
        "new_install_improv_wait_time": 0,
        "builds": [{"chipFamily": "ESP32", "improv": False, "parts": parts}],
    }
    (dist / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")

    receipts = []
    release_files = [dist / "manifest.json"] + [dist / part["path"] for part in parts]
    for path in sorted(release_files):
        receipts.append(f"{hashlib.sha256(path.read_bytes()).hexdigest()}  {path.name}")
    (dist / "SHA256SUMS").write_text("\n".join(receipts) + "\n")


env.AddPostAction("$BUILD_DIR/${PROGNAME}.bin", package_web)
