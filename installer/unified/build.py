"""Build one Windows installer after checking both roles against an independent build."""
import argparse
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import sys

SOURCE = Path(__file__).resolve().parent
VERSION = (SOURCE.parents[1] / "release" / "VERSION").read_text().strip()


def build(originals, destination, reference, signed_roles=False):
    if originals.resolve() == reference.resolve():
        raise ValueError("An independent reference build is required")
    cc = os.environ.get("CC", "x86_64-w64-mingw32-gcc-posix")
    windres = os.environ.get("WINDRES", "x86_64-w64-mingw32-windres")
    destination = destination.resolve()
    destination.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="chazeum-setup-") as stage:
        work = Path(stage)
        hashes = []
        for role in ("SERVER", "USER"):
            reviewed = reference / f"Chazeum-NAS_{role}_{VERSION}.exe"
            original = reviewed.read_bytes()
            payload = (originals / f"Chazeum-NAS_{role}_{VERSION}.exe").read_bytes()
            if signed_roles:
                sys.path.insert(0, str(SOURCE.parents[1]/"release"))
                from verify_payload import match_payload
                match_payload(original,payload)
            elif payload != original:
                raise ValueError(f"{role} installer does not match the reviewed release.")
            digest = hashlib.sha256(payload).hexdigest()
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
    parser.add_argument("--reference", required=True, type=Path, help="Independent verified role files from the same revision")
    parser.add_argument("--signed-roles", action="store_true", help="Check approved signed inputs against independently built unsigned role PEs")
    args = parser.parse_args()
    build(args.originals, args.destination, args.reference, args.signed_roles)
