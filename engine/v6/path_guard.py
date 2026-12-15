"""Full ancestor-chain symlink rejection for Autoresearcher v6 filesystem boundaries (P1-6)."""

from __future__ import annotations

import os
import pathlib


def reject_symlink_chain(path: pathlib.Path | str, label: str) -> None:
    """Walk EVERY component from filesystem root down to the leaf and reject any symlink.

    Catches intermediate symlink directories even when the target leaf does not yet exist
    (for example `.venv/lib64/out_sol` where `lib64 -> lib` is a symlink).
    """
    raw = pathlib.Path(path)
    if not str(raw):
        raise ValueError(f"{label} path is empty")
    if raw.is_absolute():
        cur = pathlib.Path(raw.anchor)
        parts = raw.parts[1:]
    else:
        cwd = pathlib.Path(os.getcwd())
        cur = pathlib.Path(cwd.anchor)
        for seg in cwd.parts[1:]:
            if seg in ("", "."):
                continue
            cur = cur / seg
            if cur.is_symlink():
                raise ValueError(f"symlink forbidden in {label} ancestor path: {cur}")
        parts = raw.parts
    for seg in parts:
        if seg in ("", "."):
            continue
        cur = cur / seg
        if cur.is_symlink():
            raise ValueError(f"symlink forbidden in {label} path chain: {cur}")
