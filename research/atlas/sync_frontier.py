"""Mirror kernel-checked frontier Inventory entries, never model-generated prose."""
import hashlib
import json
import os
import re
import tempfile
from pathlib import Path

from engine.study_guide_exporter import render_bundle
from engine.workflow_graph import run_bounded_command
from learn import REQUIRED_GUIDE_FILES
from research.atlas.build_atlas import load_atlas, render_atlas_md

MODULES = ('P5ZonotopeExactness', 'P6CoupledAdaptivityGap', 'P7GeneratorHierarchy')
BEGIN = '<!-- begin verified frontier -->'
END = '<!-- end verified frontier -->'


def kernel_index(root):
    lean = root / 'verification/lean'
    inventory = lean / 'AroProofs/Inventory.lean'
    pattern = r'^#print axioms (AroProofs\.(?:' + '|'.join(MODULES) + r')\.\w+)$'
    names = sorted(re.findall(pattern, inventory.read_text(), re.M | re.ASCII))
    if len(names) != len(set(names)) or {n.split('.')[1] for n in names} != set(MODULES):
        raise ValueError('Missing or duplicate frontier inventory')
    targets = ', '.join('``' + n for n in names)
    query = '''import AroProofs.Inventory
open Lean in
run_cmd do
  let env ← getEnv
  for n in [TARGETS] do
    let some (.thmInfo _) := env.find? n | throwError "not a theorem"
    let deps ← collectAxioms n
    unless deps.all (#[`propext, `Classical.choice, `Quot.sound].contains ·) do
      throwError m!"nonstandard axioms: {n}"
    logInfo m!"verified {n}"
'''.replace('TARGETS', targets)
    # Build from this checkout before querying the environment, not from a log.
    cmd = ['env', 'LAKE_NO_CACHE=true', 'GIT_ALLOW_PROTOCOL=file', 'lake']
    for args, stdin in [(['build', 'AroProofs.Inventory'], ''), (['env', 'lean', '--stdin'], query)]:
        result = run_bounded_command(cmd + args, cwd=lean, timeout_sec=120, stdin=stdin)
        if result.returncode:
            raise ValueError('Frontier kernel audit failed; check the pinned local Lake cache')
    if result.stdout.splitlines() != ['verified ' + n for n in names]:
        raise ValueError('Incomplete kernel receipt')
    return names


def replace(root, rel, text):
    path = root / rel
    if path.resolve() != path:
        raise ValueError('Refusing linked sync output')
    data = text.encode()
    if path.exists() and path.read_bytes() == data:
        return
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as stream:
        tmp = Path(stream.name)
        try:
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
            os.chmod(tmp, 0o644)
            os.replace(tmp, path)
        finally:
            tmp.unlink(missing_ok=True)


def sync_frontier(root: Path):
    """Idempotent local projections; a failed kernel check cannot change any index."""
    names = kernel_index(root)
    atlas = load_atlas(root)
    atlas['frontier_inventory'] = names
    roadmap = (root / 'docs/ROADMAP.md').read_text()
    if roadmap.count(BEGIN) != 1 or roadmap.count(END) != 1 or roadmap.index(BEGIN) > roadmap.index(END):
        raise ValueError('Expected one delimited frontier section in the roadmap')
    listing = '\n'.join('- `' + n + '`' for n in names)
    section = f'\n### Kernel-checked frontier statements\n\n{listing}\n\n'
    roadmap = roadmap.split(BEGIN)[0] + BEGIN + section + END + roadmap.split(END)[1]
    rels = [f'verification/lean/AroProofs/{m}.lean' for m in ('Inventory', *MODULES)]
    rels.append('research/FRONTIER_D200_BENCHMARK.csv')
    bundle = dict(version=1, topic='coupled-frontier', title='Observation, timing and readout',
                  evidence={p: hashlib.sha256((root / p).read_bytes()).hexdigest() for p in rels},
                  sections=dict(map=['Observed state → affine transport; purchased date → available history; '
                                     'prefix dictionary → admissible readout. Change only one at a time.'],
                                propositions=['Kernel-checked statements by module:\n\n' + listing],
                                traps=['A shared sign must maximize the cost row too. A static schedule '
                                       'does not force static actions. Nesting need not imply convergence.'],
                                practice=['For 200 sites and three purchases compare the affine reserve '
                                          '7400 with the lifted reserve 2450. Hold the dates fixed. '
                                          'Which row constraint makes a hinge sufficient?',
                                          'Replay: python3 -B -m pytest -q domains/ogu_aro/tests/test_frontier_d200.py']))
    bundle_path = Path('learn/bundles/coupled-frontier.json')
    replace(root, bundle_path, json.dumps(bundle, indent=2) + '\n')
    guide = render_bundle(root, bundle_path)
    for name, note in zip(REQUIRED_GUIDE_FILES, guide.notes, strict=True):
        replace(root, Path('learn/guides') / guide.topic / name, note)
    replace(root, 'research/atlas/atlas.json', json.dumps(atlas, ensure_ascii=False, indent=2) + '\n')
    replace(root, 'research/atlas/ATLAS.md', render_atlas_md(atlas))
    replace(root, 'docs/ROADMAP.md', roadmap)
    return len(names)
