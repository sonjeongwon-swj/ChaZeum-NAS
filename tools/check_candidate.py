"""Compare two clean builds and assemble the unsigned test candidate with its hashes."""
import argparse
import hashlib
from pathlib import Path
import shutil
import subprocess
import sys

def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

def assemble(first, second, output):
    version = (first / "release/VERSION").read_text().strip()
    output.mkdir(parents=True, exist_ok=True)
    left, right = first / "out/private-6", second / "out/private-6"
    names = [f"Chazeum-NAS_{r}_{version}.exe" for r in ("SERVER", "USER")]
    paths = [(n, left / n, right / n) for n in names]
    for role in ("SERVER", "USER"):
        n = f"Chazeum-NAS_{role}.exe"
        paths.append((n, first / "out" / n, second / "out" / n))
    hashes = []
    for name, original, rebuilt in paths:
        if sha(original) != sha(rebuilt):
            raise ValueError(f"independent build mismatch: {name}")
        shutil.copyfile(original, output / name)
        hashes.append(f"{sha(original)}  {name}")
    name = f"Chazeum-NAS_Setup_{version}.exe"
    setup = output / name
    repeat = second / "out" / name
    for root, own, ref, target in [(first, left, right, setup), (second, right, left, repeat)]:
        subprocess.run([sys.executable, "-B", root/"installer/unified/build.py", own, target, "--reference", ref], check=True)
    if sha(setup) != sha(repeat):
        raise ValueError("independent unified build mismatch")
    hashes.append(f"{sha(setup)}  {name}")
    (output/"SHA256SUMS-unsigned.txt").write_text("\n".join(hashes)+"\n", encoding="ascii")
    print("\n".join(hashes))

if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for param in ("first", "second", "output"):
        parser.add_argument(param, type=Path)
    a = parser.parse_args()
    assemble(a.first.resolve(), a.second.resolve(), a.output.resolve())
