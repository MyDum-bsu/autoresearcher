"""Give the frozen pilot tests the same package layout as the claim gate."""

import shutil
import sys
import tempfile
from pathlib import Path

from verification.gates.verify_claim import ROOT, _stage_episodes_sandbox


def pytest_configure(config):
    sandbox = tempfile.TemporaryDirectory(prefix="aro-pytest-pilot-")
    config.add_cleanup(sandbox.cleanup)
    shutil.copytree(ROOT / "verification/oracles/m0/pilot", Path(sandbox.name) / "pilot")
    _stage_episodes_sandbox(ROOT, sandbox.name)
    sys.path.insert(0, sandbox.name)
    config.add_cleanup(lambda: sys.path.remove(sandbox.name))
