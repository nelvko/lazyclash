#!/usr/bin/env python3
"""Verify language switching in a real PTY with an isolated, uninstalled home.

Build lazyclash first and pass the binary path. This only opens settings
and the initial installation/network forms; it never starts an installation.
"""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import tempfile
import time

from e2e_instance import UserInstance
from tui_layout import dropdown_option, dropdown_trigger


def load_terminal():
    path = Path(__file__).with_name("pty-smoke.py")
    spec = importlib.util.spec_from_file_location("lazyclash_pty", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module.Terminal


def click(terminal, label, last=False):
    """Locate text in terminal cells, including wide CJK characters."""
    terminal.wait(label)
    settle(terminal)
    matches = []
    for y, cells in enumerate(terminal.screen.cells):
        for x, cell in enumerate(cells):
            if cell and "".join(cells[x:]).startswith(label):
                matches.append((x, y))
    if matches:
        x, y = matches[-1] if last else matches[0]
        terminal.key(("\x1b[<0;%d;%dM\x1b[<0;%d;%dm" %
                      (x + 1, y + 1, x + 1, y + 1)).encode())
        return
    raise AssertionError("No clickable text: " + label)


def capture(terminal, output, name):
    settle(terminal)
    if output:
        output.mkdir(parents=True, exist_ok=True)
        (output / (name + ".txt")).write_text(terminal.screen.text())


def settle(terminal):
    """Wait for a complete quiet frame, including terminals without sync mode."""
    deadline = time.monotonic() + 3
    quiet = 0
    while time.monotonic() < deadline:
        before = len(terminal.raw)
        terminal.read(0.1)
        if len(terminal.raw) == before and not terminal.screen.synchronized and terminal.screen.state == "text":
            quiet += 1
            if quiet == 2:
                return
        else:
            quiet = 0
    raise AssertionError("Terminal did not finish drawing a frame\n" + terminal.screen.text())


def cancel_initial_lookup(terminal, title, network_choice):
    # Exercise the first-run modal even if the automatic version query is in flight.
    terminal.wait(title)
    terminal.key(b"n")
    terminal.wait(network_choice)
    terminal.key(b"\x1b")
    terminal.wait_absent(network_choice)
    settle(terminal)


def run(binary, output):
    Terminal = load_terminal()
    with tempfile.TemporaryDirectory(prefix="lazyclash-i18n-pty-") as home:
        command = UserInstance(binary, home, "lazyclash-i18n-" + str(os.getpid())).product()
        env = ["/usr/bin/env", "LAZYCLASH_LANG="]
        terminal = Terminal([*env, "LC_ALL=C", *command])
        try:
            terminal.wait("Overview")
            cancel_initial_lookup(terminal, "Core Status", "GitHub acceleration")
            # Closing the modal resumes the lookup. Settings enables its download row when it finishes.
            terminal.wait_absent("Checking Mihomo version", timeout=40)
            terminal.key(b"7")
            terminal.wait("Language")
            click(terminal, "Download settings")
            terminal.wait("GitHub acceleration")
            click(terminal, "Custom proxy")
            terminal.wait("Proxy server address")
            terminal.key(b"\t")
            proxy = "socks5://127.0.0.1:1080"
            terminal.key(proxy.encode())
            terminal.wait(proxy)
            click(terminal, "Save")
            terminal.wait_absent("Proxy server address")
            assert json.loads((Path(home) / "preferences.json").read_text())["Network"] == {"method": "proxy", "proxy_url": proxy}
            click(terminal, dropdown_trigger(terminal, "Auto"))
            dropdown_option(terminal, "Auto", checked=True)
            dropdown_option(terminal, "English")
            click(terminal, dropdown_option(terminal, "简体中文"))
            terminal.wait("常规")
            dropdown_trigger(terminal, "简体中文")
            capture(terminal, output, "settings-zh-120x40")
            assert json.loads((Path(home) / "preferences.json").read_text())["Language"] == "zh-Hans"
            mark = len(terminal.text())
            terminal.resize(80, 24)
            terminal.wait("语言", after=mark)
            capture(terminal, output, "settings-zh-80x24")
            mark = len(terminal.text())
            terminal.resize(120, 40)
            terminal.wait("设置", after=mark)
            terminal.wait("q 退出")
            terminal.key(b"?")
            terminal.wait_absent("q 退出")
            terminal.wait("常规")
            capture(terminal, output, "settings-zh-hints-hidden")
            terminal.exit()
        finally:
            terminal.cleanup()

        # An ordinary new invocation must pick up both saved preferences.
        terminal = Terminal([*env, "LC_ALL=C", *command])
        try:
            terminal.wait("概览")
            cancel_initial_lookup(terminal, "内核状态", "GitHub 加速")
            terminal.key(b"7")
            terminal.wait("语言")
            dropdown_trigger(terminal, "简体中文")
            terminal.wait_absent("q 退出")
            terminal.key("？".encode())
            terminal.wait("q 退出")
            terminal.wait("常规")
            capture(terminal, output, "settings-zh-hints-shown")
            terminal.key(b"1")
            terminal.wait("内核状态")
            terminal.key(b"n")
            terminal.wait("代理服务器地址")
            terminal.wait(proxy)
            capture(terminal, output, "network-zh")
            click(terminal, "直连")
            click(terminal, "取消")
            terminal.wait_absent("GitHub 加速")
            assert json.loads((Path(home) / "preferences.json").read_text())["Network"] == {"method": "proxy", "proxy_url": proxy}
            terminal.key(b"7")
            terminal.wait("语言")
            click(terminal, dropdown_trigger(terminal, "简体中文"))
            dropdown_option(terminal, "简体中文", checked=True)
            click(terminal, dropdown_option(terminal, "English"))
            terminal.wait("General")
            dropdown_trigger(terminal, "English")
            capture(terminal, output, "settings-en")
            assert json.loads((Path(home) / "preferences.json").read_text())["Language"] == "en"
            click(terminal, dropdown_trigger(terminal, "English"))
            click(terminal, dropdown_option(terminal, "Auto"))
            dropdown_trigger(terminal, "Auto")
            terminal.exit()
        finally:
            terminal.cleanup()
        assert json.loads((Path(home) / "preferences.json").read_text())["Language"] == "auto"
        # Reopen the same home in a Chinese locale after saving Auto in English.
        terminal = Terminal([*env, "LC_ALL=zh_CN.UTF-8", *command])
        try:
            terminal.wait("概览")
            cancel_initial_lookup(terminal, "内核状态", "GitHub 加速")
            terminal.key(b"7")
            terminal.wait("语言")
            click(terminal, dropdown_trigger(terminal, "自动"))
            dropdown_option(terminal, "自动", checked=True)
            capture(terminal, output, "settings-zh-auto")
            terminal.key(b"\x1b")
            terminal.exit()
        finally:
            terminal.cleanup()
        assert not (Path(home) / "installation").exists(), "smoke test installed a core"
    print("PASS: language switching, CJK mouse targets, footer toggle and persistence, network form and resize")


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    test_artifacts.run_pty(parser, run_suite)


def run_suite(args, parser):
    run(args.binary.resolve(), args.output)


if __name__ == "__main__":
    main()
