"""Full offline verification must exercise every collected test, including optional suites."""

import pytest


def pytest_addoption(parser):
    parser.addoption(
        "--require-complete",
        action="store_true",
        help="Fail if collection or execution skips or deselects any test",
    )


def pytest_configure(config):
    if config.getoption("--require-complete"):
        config.pluginmanager.register(_RequireComplete())


class _RequireComplete:
    incomplete = False

    def pytest_collectreport(self, report):
        self.incomplete |= report.skipped

    def pytest_runtest_logreport(self, report):
        self.incomplete |= report.skipped

    def pytest_deselected(self, items):
        self.incomplete |= bool(items)

    def pytest_sessionfinish(self, session, exitstatus):
        if exitstatus == pytest.ExitCode.OK and (
            self.incomplete or session.config.option.collectonly
        ):
            session.exitstatus = pytest.ExitCode.TESTS_FAILED
