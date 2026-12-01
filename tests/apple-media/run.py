"""Run one Apple TV Simulator playback against the reviewed NAS media code."""
import hashlib
import json
import os
from pathlib import Path
import platform
import plistlib
import re
import shutil
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parents[2]
TEST = Path(__file__).resolve().parent
EVIDENCE = ROOT / "test-evidence"
BASELINE = "710042d97612b31860bdaeca9847c1fbd380f020"
BUNDLE = "org.chazeum.qa.MediaPlayback"

def run(*args, cwd=None):
    subprocess.run([str(v) for v in args], cwd=cwd, check=True)

def output(*args):
    return subprocess.check_output([str(v) for v in args], text=True).strip()

def choose_tv():
    devices = json.loads(output("xcrun", "simctl", "list", "devices", "available", "-j"))["devices"]
    available = []
    for name, entries in devices.items():
        if ".tvOS-" in name:
            version = tuple(map(int, re.findall(r"\d+", name.split(".tvOS-")[-1])))
            for entry in entries:
                if entry["isAvailable"] and entry["name"].startswith("Apple TV"):
                    available.append((version, "4K" in entry["name"], entry["name"], entry["udid"], entry["state"]))
    if not available:
        raise RuntimeError("No Apple TV Simulator runtime on runner")
    return max(available)

def build_app(staging):
    app = staging / "MediaPlayback.app"
    app.mkdir()
    info = {
        "CFBundleExecutable": "MediaPlayback", "CFBundleIdentifier": BUNDLE,
        "CFBundleName": "MediaPlayback", "CFBundleVersion": "1",
        "CFBundlePackageType": "APPL", "CFBundleShortVersionString": "1.0",
        "CFBundleSupportedPlatforms": ["AppleTVSimulator"], "UIDeviceFamily": [3],
        "MinimumOSVersion": "17.0", "LSRequiresIPhoneOS": True,
        "NSAppTransportSecurity": {"NSAllowsLocalNetworking": True},
    }
    with (app / "Info.plist").open("wb") as stream:
        plistlib.dump(info, stream)
    sdk = output("xcrun", "--sdk", "appletvsimulator", "--show-sdk-path")
    run("xcrun", "--sdk", "appletvsimulator", "swiftc", "-swift-version", "5",
        "-parse-as-library", "-target", platform.machine()+"-apple-tvos17.0-simulator",
        "-sdk", sdk, TEST / "Player.swift", "-o", app / "MediaPlayback")
    run("codesign", "--force", "--sign", "-", "--timestamp=none", app)
    return app

def fixture(folder):
    path = folder / "차즘 & media.mp4"
    if not shutil.which("ffmpeg"):
        run("brew", "install", "ffmpeg")
    run("ffmpeg", "-v", "error", "-hide_banner",
        "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24",
        "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100",
        "-t", "6", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-g", "24",
        "-c:a", "aac", "-movflags", "+faststart", path)
    return hashlib.sha256(path.read_bytes()).hexdigest()

def one_playback(staging):
    _, _, model, udid, state = choose_tv()
    print("Testing Apple media playback on " + model, flush=True)
    if state != "Booted":
        run("xcrun", "simctl", "boot", udid)
    try:
        app = build_app(staging)
        folder = staging / "media"
        folder.mkdir()
        expected = fixture(folder)
        exe = staging / "nas-media"
        run("go", "build", "-mod=readonly", "-o", exe, TEST / "server.go", cwd=ROOT / "vpn")
        with subprocess.Popen([str(exe), str(folder)]) as server:
            try:
                for attempt in range(80):
                    if server.poll() is not None:
                        raise RuntimeError("NAS media process stopped")
                    try:
                        with urllib.request.urlopen("http://127.0.0.1:17610/description.xml", timeout=1) as response:
                            if response.status == 200:
                                break
                    except urllib.error.URLError:
                        time.sleep(0.25)
                else:
                    raise RuntimeError("NAS media handler did not become ready")
                run("xcrun", "simctl", "bootstatus", udid, "-b")
                run("xcrun", "simctl", "install", udid, app)
                run("xcrun", "simctl", "launch", udid, BUNDLE)
                container = Path(output("xcrun", "simctl", "get_app_container", udid, BUNDLE, "data"))
                evidence = container / "Library" / "Caches" / "media-result.json"
                for attempt in range(150):
                    if evidence.is_file():
                        break
                    time.sleep(1)
                else:
                    raise RuntimeError("tvOS app did not produce playback evidence")
                result = json.loads(evidence.read_text())
                result.update(model=model, source=BASELINE, expectedSHA256=expected, multicastTested=False)
                (EVIDENCE / "playback.json").write_text(json.dumps(result, ensure_ascii=False, indent=2))
                print(json.dumps(result, ensure_ascii=False), flush=True)
                if not result.get("passed") or result.get("videoSHA256") != expected:
                    raise RuntimeError("tvOS playback or transfer verification failed")
            finally:
                server.terminate()
    finally:
        subprocess.run(["xcrun", "simctl", "shutdown", udid], check=False)

if __name__ == "__main__":
    EVIDENCE.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory() as work:
        one_playback(Path(work))
