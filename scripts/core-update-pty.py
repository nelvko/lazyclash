#!/usr/bin/env python3
"""Exercise the Settings version row, maintenance and upgrade through a real PTY.

The opt-in fixture uses no network, managed storage, core executable or system service.
The report counts calls so opening the management UI cannot silently auto-check.
"""
import argparse
import json
from pathlib import Path
import sys
import time

from pty_checks import load_labels


def exercise(preview, binary, output, language, profile, args):
    output.mkdir(parents=True, exist_ok=True)
    report = output / "calls.json"
    words = load_labels(language)
    check = words["core_update.check"]
    more = words["core_update.more"]
    change = words["wizard.manual_install"]
    remove = words["settings.remove"] + "…"
    upgrade = words["core_update.upgrade"]
    compare = "v1.19.32 → v1.19.33"
    environment = {"LAZYCLASH_CORE_UPDATE_PTY_REPORT": str(report), "LAZYCLASH_CORE_UPDATE_PTY_LANGUAGE": language}
    terminal = preview.Terminal.fixture(
        binary, "TestCoreUpdatePTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen, columns=160, rows=45)
    try:
        terminal.wait("○ " + words["dashboard.status.stopped"])
        terminal.key(b"7")
        version_link = "v1.19.32 ❯"
        terminal.wait(version_link)
        version_x, row = terminal.screen.find_text(version_link)
        name_x = next(x for x, y in terminal.screen.text_positions("Mihomo") if y == row)
        assert name_x < version_x and check not in terminal.screen.text()
        preview.capture(terminal, output, "settings", args)
        terminal.click((name_x + version_x) // 2, row)
        terminal.wait(check)
        terminal.wait(more)
        assert all(label not in terminal.screen.text() for label in (change, remove, upgrade))
        preview.capture(terminal, output, "manage", args)
        terminal.click_text(more)
        terminal.wait(change)
        terminal.wait(remove)
        preview.capture(terminal, output, "more-actions", args)
        terminal.click_text(remove)
        terminal.wait(words["settings.removeConfirm"])
        preview.capture(terminal, output, "remove-confirm", args)
        terminal.key(b"\r")  # The uninstall confirmation defaults to Cancel.
        terminal.wait(remove)
        terminal.click_text(more)
        terminal.wait_absent(change)
        terminal.settle()
        terminal.click_text(check)
        terminal.wait(compare)
        terminal.wait(upgrade)
        preview.capture(terminal, output, "check", args)
        for width, height in [(120, 32), (80, 24), (60, 20), (40, 16), (120, 18), (160, 45)]:
            terminal.resize(width, height)
            deadline = time.monotonic() + 5
            while time.monotonic() < deadline:
                terminal.read(0.1)
                screen = terminal.screen.text()
                effect = "new version takes effect" if language == "en" else words["core_update.impact_stopped"]
                if not terminal.screen.synchronized and all(text in screen for text in (upgrade, compare, effect)):
                    break
            else:
                raise AssertionError("upgrade confirmation became inaccessible after resize\n" + terminal.screen.text())
            preview.capture(terminal, output, "check-%dx%d" % (width, height), args)
        terminal.key(b"\t\t\r")  # Return, Check again, Confirm upgrade.
        terminal.wait("Fixture transfer")
        terminal.key(b"\x1b")
        terminal.wait(words["core_update.cancelled"])
        assert words["core_update.failed"] not in terminal.screen.text()
        preview.capture(terminal, output, "cancel-result", args)
        terminal.key(b"\r")
        terminal.wait(version_link)
        terminal.wait(words["settings.core"])
        terminal.exit()
        assert json.loads(report.read_text()) == {"checks": 1, "upgrades": 1}, "management/check duplicated a backend call"
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS %s/%s: version row, More actions, explicit upgrade and cancellation" % (language, profile), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, help="Use an existing TUI test binary (default: build a temporary one)")
    sys.dont_write_bytecode = True
    import pty_driver as preview
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append", help="Repeat to select languages; default: both")
    parser.add_argument("--profile", choices=["truecolor", "256", "no-color"], action="append", help="Repeat to select color capabilities; default: all")
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    preview.configure_fonts(parser, args)
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor", "256", "no-color"):
            exercise(preview, args.binary, args.output.resolve() / language / profile, language, profile, args)


if __name__ == "__main__":
    main()
