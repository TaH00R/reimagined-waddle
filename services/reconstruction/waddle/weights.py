"""Fetch model weights at pinned revisions and check their hashes."""
import hashlib
import sys
from pathlib import Path

import httpx

from .config import WEIGHTS, model_dir


def sha256(path: Path) -> str:
    with open(path, "rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def verify(root: Path) -> None:
    for name, (_, want) in WEIGHTS.items():
        p = root / name
        if not p.is_file():
            raise SystemExit(f"missing weights {p}: run `make weights`")
        if sha256(p) != want:
            raise SystemExit(f"hash mismatch for {p}: delete it and run `make weights`")


def fetch(root: Path) -> None:
    for name, (url, want) in WEIGHTS.items():
        p = root / name
        if p.is_file() and sha256(p) == want:
            print("ok", name)
            continue
        p.parent.mkdir(parents=True, exist_ok=True)
        part = p.with_name(p.name + ".part")
        print("downloading", name, flush=True)
        have = part.stat().st_size if part.exists() else 0
        with httpx.stream("GET", url, follow_redirects=True, timeout=60,
                          headers={"Range": f"bytes={have}-"} if have else {}) as r:
            r.raise_for_status()
            with open(part, "ab" if r.status_code == 206 else "wb") as f:
                for b in r.iter_bytes(1 << 20):
                    f.write(b)
        if sha256(part) != want:
            part.unlink()
            sys.exit(f"hash mismatch for {name}; nothing was installed")
        part.replace(p)


if __name__ == "__main__":
    fetch(model_dir())
