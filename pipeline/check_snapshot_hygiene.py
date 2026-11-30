"""Apply the public hygiene judge to Darkfactory's read-only Git archive."""

import sys
from pathlib import Path

from verification.gates.verify_public_hygiene import scan_tree


def main():
    root = Path(__file__).resolve().parents[1]
    if (root / ".git").exists():
        sys.exit("expected an exported candidate; use make verify-public-hygiene for the index")
    count, violations = scan_tree(root, use_git=False)
    if not count or violations:
        sys.exit("\n".join(violations) or "empty_candidate")
    print(f"PUBLIC SNAPSHOT HYGIENE OK: {count} files, 0 violations")


if __name__ == "__main__":
    main()
