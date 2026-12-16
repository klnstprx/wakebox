Import("env")

import hashlib
import json
import pathlib
import shutil


def optional_project_option(env, name: str, default: str = "") -> str:
    try:
        value = env.GetProjectOption(name)
    except Exception:
        return default
    return str(value).strip() if value is not None else default


def package_web(source, target, env):
    version = env.GetProjectOption("custom_wakebox_version")
    chip_family = optional_project_option(env, "custom_chip_family", "ESP32")
    serial_type = optional_project_option(env, "custom_serial_type", "")
    artifact_tag = optional_project_option(env, "custom_artifact_tag", "")
    prefix = f"wakebox-{version}-{artifact_tag}" if artifact_tag else f"wakebox-{version}"

    dist = pathlib.Path(env.subst("$PROJECT_DIR")) / "dist"
    dist.mkdir(parents=True, exist_ok=True)

    parts = []
    for offset, source_path in env.get("FLASH_EXTRA_IMAGES", []):
        src = pathlib.Path(env.subst(str(source_path)))
        if not src.exists():
            continue
        label = src.stem.replace("boot_app0", "boot-app0")
        name = f"{prefix}-{label}.bin"
        shutil.copyfile(src, dist / name)
        parts.append({"path": name, "offset": int(str(offset), 0)})

    app = pathlib.Path(env.subst("$BUILD_DIR/${PROGNAME}.bin"))
    app_name = f"{prefix}-firmware.bin"
    shutil.copyfile(app, dist / app_name)
    app_offset = int(str(env.get("ESP32_APP_OFFSET", "0x10000")), 0)
    parts.append({"path": app_name, "offset": app_offset})
    parts.sort(key=lambda item: item["offset"])

    build_entry = {"chipFamily": chip_family, "improv": False, "parts": parts}
    if serial_type:
        build_entry["serialType"] = serial_type

    manifest_path = dist / "manifest.json"
    builds = []
    if manifest_path.exists():
        try:
            existing = json.loads(manifest_path.read_text())
            if existing.get("version") == version and isinstance(existing.get("builds"), list):
                builds = [
                    b
                    for b in existing["builds"]
                    if not (b.get("chipFamily") == chip_family and b.get("serialType", "") == serial_type)
                ]
        except Exception:
            builds = []
    builds.append(build_entry)

    manifest = {
        "name": "WakeBox",
        "version": version,
        "new_install_prompt_erase": True,
        "new_install_improv_wait_time": 0,
        "builds": builds,
    }
    manifest_path.write_text(json.dumps(manifest, indent=2) + "\n")

    release_files = [manifest_path] + sorted(dist.glob(f"wakebox-{version}-*.bin"))
    receipts = [f"{hashlib.sha256(path.read_bytes()).hexdigest()}  {path.name}" for path in sorted(release_files)]
    (dist / "SHA256SUMS").write_text("\n".join(receipts) + "\n")


env.AddPostAction("$BUILD_DIR/${PROGNAME}.bin", package_web)
