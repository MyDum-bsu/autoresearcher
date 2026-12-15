#!/usr/bin/env python3
"""Headless Chromium Playwright verifier for Autoresearcher v6 explorer.html.

Verifies:
  - Embedded <script> passes `node --check` cleanly
  - 0 console errors and 0 page errors at Desktop (1440x900) and Mobile (390x844)
  - 0 horizontal overflow (scrollWidth <= innerWidth) at both viewports
  - Interactive DAG node click updates the synchronized Lean source inspector
  - Optional full-page desktop screenshot capture (--screenshot)
"""

from __future__ import annotations

import argparse
import json
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
from typing import Any

from playwright.sync_api import sync_playwright


def _check_embedded_js(html_text: str) -> None:
    node = shutil.which("node")
    if not node:
        return
    scripts = re.findall(r"<script[^>]*>(.*?)</script>", html_text, flags=re.S | re.I)
    for idx, js in enumerate(scripts):
        if not js.strip():
            continue
        with tempfile.NamedTemporaryFile("w", suffix=f"_{idx}.js", delete=False) as tf:
            tf.write(js)
            tmp_path = pathlib.Path(tf.name)
        try:
            proc = subprocess.run([node, "--check", str(tmp_path)], capture_output=True, text=True)
            if proc.returncode != 0:
                raise RuntimeError(f"node --check failed on script #{idx}: {proc.stderr}")
        finally:
            tmp_path.unlink(missing_ok=True)


def audit_explorer_html(
    html_path: pathlib.Path,
    *,
    screenshot_path: pathlib.Path | None = None,
) -> dict[str, Any]:
    html_path = html_path.resolve()
    if not html_path.is_file():
        raise FileNotFoundError(f"Explorer HTML not found: {html_path}")
    _check_embedded_js(html_path.read_text(encoding="utf-8"))

    url = html_path.as_uri()
    report: dict[str, Any] = {"file": str(html_path), "viewports": {}}

    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        try:
            for name, width, height in (("desktop", 1440, 900), ("mobile", 390, 844)):
                page = browser.new_page(viewport={"width": width, "height": height})
                console_errors: list[str] = []
                page_errors: list[str] = []
                page.on(
                    "console",
                    lambda msg, errs=console_errors: errs.append(msg.text)
                    if msg.type == "error"
                    else None,
                )
                page.on("pageerror", lambda err, errs=page_errors: errs.append(str(err)))

                page.goto(url, wait_until="load")
                overflow = page.evaluate(
                    "() => ({scrollW: document.documentElement.scrollWidth, innerW: window.innerWidth})"
                )
                node_count = page.locator("svg .dag-node").count()
                if node_count < 1:
                    raise RuntimeError(f"[{name}] expected >= 1 SVG DAG nodes, found 0")

                # Exercise interactive DAG click + inspector sync on desktop.
                inspector_after = ""
                if name == "desktop":
                    first_node = page.locator("svg .dag-node").first
                    first_node.click()
                    inspector_after = page.locator("#insp-title").inner_text()
                    code_rows = page.locator("#insp-code tbody tr").count()
                    if code_rows < 1:
                        raise RuntimeError("[desktop] clicking DAG node did not populate Lean code inspector")
                    # Also test explainer tab click.
                    page.locator("#tab-intuition").click()
                    if page.locator("#panel-intuition").is_hidden():
                        raise RuntimeError("[desktop] clicking intuition tab did not reveal panel")
                    page.locator("#tab-plain").click()
                    # Select the target node cleanly before capturing screenshot.
                    target_nodes = page.locator("svg .dag-node.node-target")
                    if target_nodes.count() > 0:
                        target_nodes.first.click()
                    if screenshot_path is not None:
                        screenshot_path.parent.mkdir(parents=True, exist_ok=True)
                        page.screenshot(path=str(screenshot_path), full_page=True)

                if console_errors:
                    raise RuntimeError(f"[{name}] console errors: {console_errors}")
                if page_errors:
                    raise RuntimeError(f"[{name}] page errors: {page_errors}")
                if overflow["scrollW"] > overflow["innerW"]:
                    raise RuntimeError(
                        f"[{name}] horizontal overflow detected: scrollWidth={overflow['scrollW']} > innerWidth={overflow['innerW']}"
                    )

                report["viewports"][name] = {
                    "width": width,
                    "height": height,
                    "scrollWidth": overflow["scrollW"],
                    "innerWidth": overflow["innerW"],
                    "dag_nodes": node_count,
                    "console_errors": 0,
                    "page_errors": 0,
                    "inspector_title": inspector_after,
                }
                page.close()
        finally:
            browser.close()

    return report


def main() -> int:
    parser = argparse.ArgumentParser(description="Playwright audit for explorer.html")
    parser.add_argument("html", type=pathlib.Path)
    parser.add_argument("--screenshot", type=pathlib.Path, default=None)
    args = parser.parse_args()
    rep = audit_explorer_html(args.html, screenshot_path=args.screenshot)
    print(json.dumps(rep, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
