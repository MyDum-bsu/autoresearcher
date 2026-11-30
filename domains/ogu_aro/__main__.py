"""Validate and print trusted OGU-ARO problem specifications."""

from __future__ import annotations

import argparse
import json

from domains.ogu_aro import OguAroDomainAdapter


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("spec_id", nargs="?", help="validate and print one problem spec")
    args = parser.parse_args(argv)
    adapter = OguAroDomainAdapter()
    try:
        if args.spec_id is not None:
            spec = adapter.load_problem_spec(args.spec_id)
            print(json.dumps(spec, ensure_ascii=False, sort_keys=True))
            return 0
        spec_ids = adapter.list_problem_specs()
        if not spec_ids:
            raise ValueError("no_problem_specs")
        specs = [adapter.load_problem_spec(spec_id) for spec_id in spec_ids]
        checked_anchors = sum(len(spec["seed_literature"]["anchors"]) for spec in specs)
        print(
            json.dumps(
                {"spec_ids": spec_ids, "checked_anchors": checked_anchors},
                ensure_ascii=False,
                sort_keys=True,
            )
        )
        return 0
    except ValueError as error:
        parser.exit(1, f"error: {error}\n")


if __name__ == "__main__":
    raise SystemExit(main())
