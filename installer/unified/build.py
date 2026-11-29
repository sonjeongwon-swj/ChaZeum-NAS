"""Repackage the two verified 6.0.0.1 private installers as one Windows x64 EXE."""
import argparse
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

SOURCE = Path(__file__).resolve().parent
VERSION = "6.0.0.1"
PINS = {
    "SERVER": "b2dc049052257b5e8a018dda20d23282c078ea3c7d2a21b9052573283d49244a",
    "USER": "3414591f4771974ef3176cab2274e962bf11725fb58c5ca56a0671f4ac84c014",
}


def build(originals, destination):
    cc = os.environ.get("CC", "x86_64-w64-mingw32-gcc-posix")
    windres = os.environ.get("WINDRES", "x86_64-w64-mingw32-windres")
    destination = destination.resolve()
    destination.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="chazeum-setup-") as stage:
        work = Path(stage)
        hashes = []
        for role, digest in PINS.items():
            payload = (originals / f"Chazeum-NAS_{role}_{VERSION}.exe").read_bytes()
            if hashlib.sha256(payload).hexdigest() != digest:
                raise ValueError(f"{role} installer does not match the reviewed release.")
            (work / f"{role.lower()}.exe").write_bytes(payload)
            values = ", ".join(f"0x{n:02x}" for n in bytes.fromhex(digest))
            hashes.append(f"static const BYTE {role}_HASH[32] = {{{values}}};")
        (work / "payload_hashes.h").write_text("\n".join(hashes) + "\n", encoding="ascii")
        for name in ("setup.rc", "resources.h", "setup.manifest", "setup.ico", "setup.c"):
            shutil.copyfile(SOURCE / name, work / name)
        subprocess.run([windres, "--preprocessor", cc, "--preprocessor-arg=-E",
                        "--preprocessor-arg=-xc", "--preprocessor-arg=-DRC_INVOKED",
                        "--codepage=65001", "-i", "setup.rc", "-O", "coff", "-o", "setup.res"], cwd=work, check=True)
        subprocess.run([cc, "-std=c11", "-Os", "-Wall", "-Wextra", "-Werror", "-DUNICODE", "-D_UNICODE",
                        "-municode", "-mwindows", "-static-libgcc", "-s", "-fstack-protector-strong",
                        "-Wl,--dynamicbase,--high-entropy-va,--nxcompat,--no-insert-timestamp",
                        "-o", "setup.exe", "setup.c", "setup.res", "-lcomctl32", "-lbcrypt", "-lshell32",
                        "-lole32", "-luuid", "-ladvapi32", "-lssp_nonshared", "-Wl,-Bstatic", "-lssp", "-Wl,-Bdynamic"],
                       cwd=work, check=True)
        with tempfile.NamedTemporaryFile(dir=destination.parent, delete=False) as staged:
            staged_name = Path(staged.name)
            try:
                with (work / "setup.exe").open("rb") as built:
                    shutil.copyfileobj(built, staged)
                staged.close()
                os.replace(staged_name, destination)
            finally:
                staged_name.unlink(missing_ok=True)
    print(destination.name, destination.stat().st_size, hashlib.sha256(destination.read_bytes()).hexdigest())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("originals", type=Path, help="Directory containing the two original role installers")
    parser.add_argument("destination", type=Path, help="Path of the unified Windows EXE")
    args = parser.parse_args()
    build(args.originals, args.destination)
