"""Compare each signed PE with its independent, unsigned build of this signing stage."""
import argparse
from pathlib import Path
from verify_payload import match_payload

def names(stage, version):
    if stage == "desktop":
        return [f"Chazeum-NAS_{s}.exe" for s in ("SERVER","USER")]
    if stage == "roles":
        return [f"Chazeum-NAS_{s}_{version}.exe" for s in ("SERVER","USER")]
    return [f"Chazeum-NAS_Setup_{version}.exe"]

if __name__ == "__main__":
    cli=argparse.ArgumentParser(description=__doc__)
    cli.add_argument("stage",choices=("desktop","roles","setup"))
    cli.add_argument("independent",type=Path)
    cli.add_argument("signed",type=Path)
    args=cli.parse_args()
    version=(Path(__file__).parent/"VERSION").read_text().strip()
    for name in names(args.stage, version):
        match_payload((args.independent/name).read_bytes(),(args.signed/name).read_bytes())
        print(name)
