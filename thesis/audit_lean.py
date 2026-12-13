"""Offline thesis proof replay. Only third-party .oleans are reused.

Run python3 -B thesis/audit_lean.py. Use --write to update the machine
register and proof manifest after a reviewed change. The default is
read-only. The quick manuscript check compares files against the manifest
but does not replace a fresh kernel replay.
"""
import argparse
import csv
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
LEAN = ROOT / "verification/lean"
BASE = "86662ef1bedfb38bfe9cb038aee466941104602f"
INVENTORY = "AroProofs/Inventory.lean"
AUDIT = HERE / "ThesisAudit.lean"
REGISTRY = HERE / "lean_registry.tsv"
MANIFEST = HERE / "lean_manifest.sha256"
LOCAL = {
    "Separation": ("exact_separation",),
    "Memory": ("exact_memory",),
    "Ring": ("exact_ring",),
    "Generation": ("finite_convergence",),
    "Supply": ("lag_intercept", "exact_affine_cost"),
    "Budget": ("exact_lifted_cost",),
}
LEMMAS = ("fixed_state_iff_aro", "fixed_state_iff_lp", "paired_slope", "paired_rows")
sys.path.insert(0, str(ROOT / "verification/gates"))
import verify_claim as gate
from verify_lean import strip_lean_comments_and_strings


def require(ok, message):
    if not ok:
        raise ValueError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def source(path):
    code = strip_lean_comments_and_strings(path.read_text(encoding="utf-8"))
    require(not re.search(r"\b(?:sorry|admit|sorryAx|axiom)\b", code),
            f"Unproved declaration or axiom in {path.name}")
    return code


def targets(path):
    code = source(path)
    names = re.findall(r"^#print\s+axioms\s+([\w.]+)\s*$", code, re.M)
    require(names and len(set(names)) == len(names) == code.count("#print"),
            f"Missing, duplicate or malformed target in {path.name}")
    return names


def inventory():
    data = (LEAN / INVENTORY).read_bytes()
    require(sha(data) == "4b622466502939ef09c82b01d41ada7a099a4b3808a522d1d59f1885554195da",
            "Proof inventory differs from the reviewed revision")
    base, extra = targets(LEAN / INVENTORY), targets(AUDIT)
    require(len(base) == 174 and set(base).isdisjoint(extra), "Invalid proof inventory")
    modules = re.findall(r"^import ThesisProofs\.(\w+)\s*$", source(AUDIT), re.M)
    require(modules == list(LOCAL) and
            {p.stem for p in (HERE / "ThesisProofs").glob("*.lean")} == set(LOCAL),
            "Local proof modules disagree with the audit")
    require(extra == ["ThesisAudit." + name for name in LEMMAS] +
            ["ThesisProofs." + k + "." + name for k, names in LOCAL.items() for name in names],
            "Local target list disagrees with the audit")
    for module, names in LOCAL.items():
        code = source(HERE / "ThesisProofs" / (module + ".lean"))
        require(re.findall(r"^theorem\s+(\w+)", code, re.M) == list(names),
                "Unexpected theorem in " + module)
    return base, extra


def replay_order():
    """Follow the inventory's actual transitive imports, including recent modules."""
    order = {}

    def visit(rel):
        if rel in order:
            return
        code = source(LEAN / rel)
        for module in re.findall(r"^\s*import\s+([\w.]+)", code, re.M):
            if not module.startswith("Mathlib."):
                visit(module.replace(".", "/") + ".lean")
        order[rel] = None

    for rel in (INVENTORY, "BridgeFormalV2/Proofs/Inventory.lean", *gate.POSITIVE_CONTROLS):
        visit(rel)
    return list(order)


def registry_text(names, axioms, types):
    data = io.StringIO()
    writer = csv.writer(data, delimiter="\t", lineterminator="\n")
    writer.writerow(("declaration", "axioms", "type"))
    for name in names:
        writer.writerow((name, ",".join(sorted(axioms[name])), types[name]))
    return data.getvalue()


def inputs():
    """Bind the actual proof sources, controls and toolchain to the live register."""
    paths = [AUDIT, *(HERE / "ThesisProofs" / (m + ".lean") for m in LOCAL),
             LEAN / "lean-toolchain", LEAN / "lake-manifest.json",
             ROOT / gate.FROZEN_CORE_MANIFEST_REL,
             *(LEAN / rel for rel in replay_order() + list(gate.NEGATIVE_CONTROLS))]
    return {str(p.relative_to(ROOT)): sha(p.read_bytes()) for p in paths}


def manifest(files, registry):
    rows = {**files, str(REGISTRY.relative_to(ROOT)): sha(registry)}
    return "".join(f"{rows[name]}  {name}\n" for name in sorted(rows)).encode()


def read_registry():
    base, extra = inventory()
    with REGISTRY.open(encoding="utf-8", newline="") as file:
        rows = list(csv.DictReader(file, delimiter="\t", strict=True))
    require([row.get("declaration") for row in rows] == base + extra and
            all(row.get("type") and ":" in row["type"] and row.get("axioms") is not None
                for row in rows), "Machine register does not match the declared inventory")
    axioms = {r["declaration"]: set(filter(None, r["axioms"].split(","))) for r in rows}
    types = {r["declaration"]: r["type"] for r in rows}
    require(all(a <= gate.ALLOWED_AXIOMS for a in axioms.values()) and
            REGISTRY.read_bytes() == registry_text(base + extra, axioms, types).encode(),
            "Invalid axioms or noncanonical register")
    require(MANIFEST.read_bytes() == manifest(inputs(), REGISTRY.read_bytes()),
            "The proof inputs or register changed since the kernel replay")
    return base, extra


def pinned_environment(work):
    errors = gate.check_frozen_core(base_ref=BASE)
    require(not errors, "\n".join(errors))
    version = subprocess.check_output(["lean", "--version"], cwd=LEAN, text=True).strip()
    pin = (LEAN / "lean-toolchain").read_text().strip().split(":v")[-1]
    require(f"version {pin}," in version, "Lean version mismatch")
    print(version, flush=True)
    packages = gate._resolve_lean_packages_dir(LEAN)
    libs = [work]
    for package in json.loads((LEAN / "lake-manifest.json").read_text())["packages"]:
        path = packages / package["name"]
        rev = subprocess.check_output(["git", "-C", path, "rev-parse", "HEAD"], text=True).strip()
        require(package["rev"] == rev, "Dependency revision mismatch: " + package["name"])
        if package["name"] == "mathlib":
            print("Mathlib", rev, flush=True)
        libs.append(path / ".lake/build/lib/lean")
    return {**os.environ, "LEAN_PATH": os.pathsep.join(map(str, libs))}


def replay(work):
    base, extra = inventory()
    environment = pinned_environment(work)
    order = replay_order()

    def check(path, output=None, failure=None):
        root = LEAN if path.is_relative_to(LEAN) else work if path.is_relative_to(work) else HERE
        command = ["lean", "-j2", "--root=" + str(root)]
        if output:
            output.parent.mkdir(exist_ok=True, parents=True)
            command.extend(("-o", str(output)))
        result = subprocess.run([*command, str(path)], cwd=LEAN, env=environment, text=True,
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        report = result.stdout
        if failure is not None:
            require(result.returncode != 0 and not any(m in report for m in gate.IMPORT_ERR_MARKERS)
                    and re.search(failure, report, re.S), f"Wrong negative control: {path.name}\n{report}")
        else:
            require(result.returncode == 0 and "sorry" not in report, f"{path.name}\n{report}")
            if root != LEAN:
                require("warning:" not in report, f"Local warning in {path.name}\n{report}")
        return report

    def audit(report, expected):
        errors = gate.audit_axiom_output(report, tuple(expected))
        table = gate.parse_print_axioms(report)
        require(not errors and set(table) == set(expected),
                f"Wrong live axiom inventory: {errors} {set(table) ^ set(expected)}")
        return table

    axioms = {}
    for index, rel in enumerate(order, start=1):
        print(f"{index}/{len(order)} {rel}", flush=True)
        report = check(LEAN / rel, work / Path(rel).with_suffix(".olean"))
        if rel == INVENTORY:
            axioms.update(audit(report, base))
        else:
            if gate.parse_print_axioms(report):
                require(not gate.audit_axiom_output(report, ()), "Unexpected axioms in " + rel)
    for rel, pattern in zip(gate.NEGATIVE_CONTROLS, (
            r"C5\.lean:6:\d+: error:.*c1Source.*SourceBound.*-3",
            r"C6Negative\.lean:10:\d+: error:.*rfl.*minus"), strict=True):
        check(LEAN / rel, failure=pattern)
        print("Expected rejection", rel, flush=True)

    for module in LOCAL:
        rel = Path("ThesisProofs") / (module + ".lean")
        print("Local proof", rel, flush=True)
        check(HERE / rel, work / rel.with_suffix(".olean"))
    axioms.update(audit(check(AUDIT, work / "ThesisAudit.olean"), extra))
    # A distinct process checks the types actually elaborated by this kernel.
    query = work / "CheckTypes.lean"
    query.write_text("import ThesisAudit\n" +
                     "".join("#check " + name + "\n" for name in base + extra), encoding="utf-8")
    output = check(query)
    types = {}
    # Signatures may wrap at any binder. Lean indents continuation lines.
    for line in re.split(r"\n(?=\S)", output.strip()):
        # Retain the universe list of polymorphic declarations in the signature.
        match = re.fullmatch(r"([A-Za-z]\w*(?:\.\w+)+)((?:\.\{[^{}]*\})?\s.*)", line, re.S)
        require(match and match[1] in axioms and match[1] not in types and ":" in match[2],
                "Unexpected #check output: " + line)
        types[match[1]] = " ".join(match[2].split())
    require(set(types) == set(axioms), "Incomplete live type inventory")
    print(f"Kernel replay passed: {len(base)} inventory + {len(extra)} thesis declarations, "
          "0 sorry, C1-C4/C6 accepted, C5/C6Negative rejected")
    return registry_text(base + extra, axioms, types)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", action="store_true", help="refresh the TSV and hashes after replay")
    args = parser.parse_args()
    before = inputs()
    with TemporaryDirectory(dir=HERE, prefix=".kernel-") as tmp:
        result = replay(Path(tmp)).encode()
    require(before == inputs(), "Proof inputs changed during replay")
    expected = manifest(before, result)
    if args.write:
        REGISTRY.write_bytes(result)
        MANIFEST.write_bytes(expected)
    require(REGISTRY.read_bytes() == result, "Stale live type or axiom register")
    require(MANIFEST.read_bytes() == expected, "Stale proof manifest")
    print("Register SHA-256", sha(result))
    print("Proof manifest SHA-256", sha(expected))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, subprocess.CalledProcessError) as exc:
        sys.exit(str(exc))
