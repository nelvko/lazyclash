#!/usr/bin/env python3
"""Verify first-run installation guidance through a real controlling PTY.

Uses disposable empty homes and random service names. The production binary
shows inline guidance and its read-only version check, without installing
a core or starting a service. --test-binary selects an explicit in-memory Go
fixture that also exercises one-click installation and cancellation, with no
network, executable or service. Captures current VT screens and raw ANSI.
Optional --png redraws the actual PTY cell state with Pillow; these are not
native terminal-app screenshots.
"""
import argparse

import json
import os
from pathlib import Path
import re
import sys
import tempfile
import time
import uuid

from e2e_instance import UserInstance

from tui_layout import sidebar_visible

from pty_checks import RGB, check_color_profile
from pty_capture import (
    DEFAULT_STYLE, capture, capture_arguments, capture_failure, configure_fonts, png,
)

import pty_driver as SMOKE
from pty_driver import StyledScreen, WRAPPER


SIZES = [(160, 45), (120, 32), (80, 24), (60, 20), (120, 18)]
FIRST_INSTALL_CASES = ("unsupported", "start-port", "resolve-retry", "prepare-retry", "local-retry", "pinned", "import")


def settle(terminal):
    terminal.settle(description="PTY did not settle")


def assert_uninstalled(home):
    if (home / "installation").exists():
        raise AssertionError("PTY exercise installed a core")


def check_install_frame(screen, title, profile):
    sidebar = sidebar_visible(screen.columns, screen.rows)
    left, right = (22, screen.columns - 4) if sidebar else (2, screen.columns - 3)
    width = min(right - left + 1, 72)
    right = left + width - 1
    inset = 3 if width == 72 else 2
    lines = screen.text().splitlines()
    row = next(y for y, line in enumerate(lines) if title in line)
    assert SMOKE.cell_width(lines[row].split(title)[0]) == left + inset, lines[row]
    if profile != "no-color":
        backgrounds = [cell[1] for cell in screen.styles[row]]
        assert backgrounds[left - 1] != backgrounds[left] == backgrounds[right] != backgrounds[right + 1], backgrounds


def focus_control(terminal, label):
    """Use the real focus order; focused controls may scroll into view."""
    for _ in range(24):
        settle(terminal)
        if re.search(r"›\s*(?:\[\s*)?" + re.escape(label), terminal.screen.text()):
            return
        terminal.key(b"\t")
    raise AssertionError("Control is not keyboard accessible: " + label + "\n" + terminal.screen.text())


def reveal_install_text(terminal, needle, rows_after=0):
    """Find a transfer row or footer in a compact, scrollable installation card."""
    def visible():
        lines = terminal.screen.text().splitlines()
        return any(needle in line and (not rows_after or row + rows_after < terminal.screen.rows - 1)
                   for row, line in enumerate(lines))

    settle(terminal)
    if visible():
        return
    terminal.key(b"\x1b[H")
    for _ in range(10):
        settle(terminal)
        if visible():
            return
        # A visible file name can still have its wrapped metrics below the
        # viewport. Scroll by one row so the whole transfer stays in view.
        terminal.key(b"\x1b[B" if needle in terminal.screen.text() else b"\x1b[6~")
    raise AssertionError(f"Cannot scroll to {needle!r}\n{terminal.screen.text()}")


def check_group_heading(terminal, labels, ready, *, downloading=False):
    terminal.key(b"\x1b[H")
    phase = labels["downloading"] + " · " if downloading else ""
    expected = f'GeoData  {phase}{labels["ready"]} {ready}/4'
    terminal.wait(expected)
    settle(terminal)
    lines = terminal.screen.text().splitlines()
    heading_index = next(i for i, line in enumerate(lines) if expected in line)
    heading = lines[heading_index]
    group_col = SMOKE.cell_width(heading.split("GeoData")[0])
    assert not "".join(terminal.screen.cells[heading_index + 1][group_col:]).strip(), lines[heading_index + 1]
    assert "geoip.metadb" in lines[heading_index + 2], lines[heading_index + 2]
    bars = []
    for name in ("Mihomo", "geoip.metadb"):
        index = next(i for i, line in enumerate(lines) if name in line)
        line = lines[index]
        assert SMOKE.cell_width(line.split(name)[0]) == group_col + 2, line
        bar_line = index + int(not re.search(r"[▂━─]{3,}", line))
        match = re.search(r"[▂━─]{3,}", lines[bar_line])
        assert match, lines[bar_line]
        bars.append((bar_line - index, SMOKE.cell_width(lines[bar_line][:match.start()])))
    assert bars[0] == bars[1], bars
    if terminal.screen.columns <= 60:
        assert bars[0] == (1, group_col + 2), bars
    elif terminal.screen.columns >= 120:
        assert bars[0][0] == 0, bars


def check_ready_result_files(terminal, labels, output, name, args):
    summary = f'GeoData {labels["ready"]} 4/4'
    closed, opened = "▸ " + summary, "▾ " + summary
    focus_control(terminal, closed)
    files = ("geoip.metadb", "GeoSite.dat", "GeoIP.dat", "ASN.mmdb")
    assert all(filename not in terminal.screen.text() for filename in files), terminal.screen.text()
    terminal.key(b"\r")
    terminal.wait(opened)
    for filename in files:
        reveal_install_text(terminal, filename)
        line = next(line for line in terminal.screen.text().splitlines() if filename in line)
        assert "✓" in line and not re.search(r"[▂━─]{3,}", line), line
    capture(terminal, output, name + "-result-files", args)
    focus_control(terminal, opened)
    terminal.key(b"\r")
    terminal.wait(closed)


def check_staged_files(terminal, labels, scenario, language):
    staged = "已下载" if language == "zh-Hans" else "Downloaded"
    terminal.wait(staged)
    # The worker has finished the last transfer before publication can start.
    reveal_install_text(terminal, "ASN.mmdb")
    deadline = time.monotonic() + 3
    while not re.search(r"ASN\.mmdb[^\n]*" + staged, terminal.screen.text()):
        if time.monotonic() > deadline:
            raise AssertionError("Last transfer never reached staging\n" + terminal.screen.text())
        terminal.read(0.1)
    check_group_heading(terminal, labels, 0)
    for filename in ("geoip.metadb", "GeoSite.dat", "GeoIP.dat", "ASN.mmdb"):
        if scenario == "partial" and filename == "GeoSite.dat":
            continue
        reveal_install_text(terminal, filename)
        assert re.search(re.escape(filename) + r"[^\n]*" + staged, terminal.screen.text()), terminal.screen.text()


def check_installed_core(terminal, labels, profile, status="installed"):
    lines = terminal.screen.text().splitlines()
    title = next(line for line in lines if labels["core"] in line)
    assert labels[status] in title and "✓" not in title, title
    row = next(i for i, line in enumerate(lines) if "Mihomo" in line)
    assert "✓" in lines[row], lines[row]
    if profile != "no-color":
        column = terminal.screen.cells[row].index("✓")
        green = (0x99, 0xc7, 0x94) if profile == "truecolor" else SMOKE.palette(114)
        assert terminal.screen.styles[row][column][0] == green, terminal.screen.styles[row][column]


def check_transfer_metrics(terminal, filename, percent, size, rate, eta=None):
    lines = terminal.screen.text().splitlines()
    index = next(i for i, line in enumerate(lines) if filename in line)
    row = lines[index]
    assert percent in row, row
    if terminal.screen.columns <= 60:
        assert re.search(r"[▂━─]{3,}", lines[index + 1]), lines[index + 1]
        assert size in lines[index + 2] and rate in lines[index + 3], lines[index:index + 4]
        if eta:
            assert eta in lines[index + 3], lines[index + 3]
    elif terminal.screen.columns >= 120:
        assert re.search(r"[▂━─]{3,}", row) and row.index(percent) < row.index(size) < row.index(rate), row
        if eta and terminal.screen.columns >= 160:
            assert row.index(rate) < row.index(eta), row


def visible_tracks(screen):
    lines = screen.text().splitlines()
    tracks = {}
    for filename in ("Mihomo", "geoip.metadb", "GeoSite.dat", "GeoIP.dat", "ASN.mmdb"):
        for i, line in enumerate(lines):
            if filename not in line:
                continue
            for row in range(i, min(i + 2, len(lines))):
                bar = re.search(r"[▂━─]{3,}", lines[row])
                if bar:
                    tracks[filename] = (row + 1, SMOKE.cell_width(lines[row][:bar.start()]) + 1, len(bar.group()))
                    break
            break
    assert "Mihomo" in tracks, screen.text()
    return tracks


def elapsed_seconds(terminal, label):
    screen = terminal.screen.text()
    clocks = re.findall(re.escape(label) + r"\s+(\d+(?::\d{2}){1,2})", screen)
    assert len(clocks) == 1, screen
    seconds = 0
    for part in clocks[0].split(":"):
        seconds = seconds * 60 + int(part)
    return seconds


def check_clock_position(terminal, labels, placement):
    lines = terminal.screen.text().splitlines()
    pattern = re.compile(re.escape(labels["elapsed"]) + r" +(\d+(?::\d{2}){1,2})")
    clocks = [(i, match) for i, line in enumerate(lines) for match in pattern.finditer(line)]
    assert len(clocks) == 1, terminal.screen.text()
    row, match = clocks[0]
    columns = terminal.screen.columns
    right = columns if columns < 38 else columns - (5 if sidebar_visible(columns, terminal.screen.rows) else 4)
    assert SMOKE.cell_width(lines[row][:match.end()]) == right, lines[row]
    if placement == "pinned":
        assert row < 3 and labels["core"] not in terminal.screen.text(), terminal.screen.text()
    else:
        title_row = next(i for i, line in enumerate(lines) if labels["core"] in line)
        if placement == "wrapped":
            assert row > title_row, terminal.screen.text()
        elif columns >= 80:
            assert row == title_row, terminal.screen.text()
        else:
            mihomo = next(i for i, line in enumerate(lines) if "Mihomo" in line)
            assert title_row <= row < mihomo, terminal.screen.text()
    return row


def words(language):
    return ({"overview": "概览", "core": "内核状态", "install_title": "Mihomo 内核", "absent": "未安装", "stopped": "已停止", "network_card": "网络设置",
             "install": "下载并安装", "elapsed": "已用时", "cancelled": "已取消安装",
             "installed": "已安装", "downloading": "下载中", "ready": "已就绪", "missing": "部分订阅规则", "timeout": "连接超时",
             "profiles": "订阅", "quit": "q 退出", "details": "显示详情",
             "source": "内核来源", "specific": "指定版本", "identifier": "版本标签",
             "local": "本地文件", "path": "可执行文件绝对路径", "configure": "配置下载方式",
             "network": "下载方式", "prefix": "加速地址",
             "checking": "正在查询…", "path_hint": "请输入以 / 开头",
             "check_failed": "版本查询失败", "change_method": "更改下载方式", "specify_file": "填写内核路径",
             "choices": ("直连", "GitHub 加速", "指定代理"), "retry": "重试", "view": "查看概览",
             "start": "启动内核", "starting": "正在启动", "running": "运行中",
             "refresh_failed": "服务状态刷新失败", "refresh": "刷新", "reading": "正在读取内核状态", "go_install": "前往安装",
             "save": "保存", "proxy": "代理服务器地址", "stable": "稳定版", "import": "导入订阅",
             "url": "订阅链接或本地文件路径", "conflict": "启动端口冲突", "manual_port": "手动修改",
             "start_port": "使用该端口启动", "cancel": "取消"}
            if language == "zh-Hans" else
            {"overview": "Overview", "core": "Core Status", "install_title": "Mihomo core", "absent": "Not installed", "stopped": "Stopped", "network_card": "Network Settings",
             "install": "Download and install", "elapsed": "Elapsed", "cancelled": "Installation canceled.",
             "installed": "Installed", "downloading": "Downloading", "ready": "Ready", "missing": "Some subscription rules", "timeout": "Connection timed out",
             "profiles": "Profiles", "quit": "q Quit", "details": "Show details",
             "source": "Core source", "specific": "Specific version", "identifier": "Version tag",
             "local": "Local file", "path": "Absolute executable path", "configure": "Configure download method",
             "network": "Download method", "prefix": "Acceleration URL",
             "checking": "Checking…", "path_hint": "Enter an absolute",
             "check_failed": "Version check failed", "change_method": "Change download method", "specify_file": "Enter core path",
             "choices": ("Direct", "GitHub acceleration", "Custom proxy"), "retry": "Retry", "view": "View overview",
             "start": "Start core", "starting": "Starting", "running": "Running",
             "refresh_failed": "Could not refresh the service status", "refresh": "Refresh", "reading": "Reading core status", "go_install": "Go to installation",
             "save": "Save", "proxy": "Proxy server address", "stable": "Stable", "import": "Import subscription",
             "url": "Subscription URL or local file path", "conflict": "Start port conflict", "manual_port": "Edit manually",
             "start_port": "Use this port and start", "cancel": "Cancel"})


def check_delayed_refresh(terminal, output, name, labels, report, args):
    reveal_install_text(terminal, labels["reading"])
    screen = terminal.screen.text()
    assert labels["stopped"] not in screen and labels["downloading"] not in screen, screen
    assert "Cancel GeoData download" not in screen and "取消 GeoData 下载" not in screen, screen
    finished = elapsed_seconds(terminal, labels["elapsed"])
    terminal.key(b"\x1b")  # The backend has already finished the installation.
    deadline = time.monotonic() + 2
    while time.monotonic() < deadline:
        terminal.read(0.15)
    assert elapsed_seconds(terminal, labels["elapsed"]) == finished, terminal.screen.text()
    capture(terminal, output, name + "-reading-status", args)
    Path(str(report) + ".refresh").touch()
    reveal_install_text(terminal, labels["refresh_failed"])
    focus_control(terminal, labels["refresh"])
    assert labels["start"] not in terminal.screen.text(), terminal.screen.text()
    capture(terminal, output, name + "-status-unknown", args)
    # The failure notification can cover the clock at any window size.
    terminal.click_text("×")
    terminal.wait_absent("×")
    terminal.key(b"\x1b[H")
    terminal.wait(labels["core"])
    terminal.wait(labels["elapsed"])
    assert elapsed_seconds(terminal, labels["elapsed"]) == finished, terminal.screen.text()
    Path(str(report) + ".service").write_text("inactive")
    focus_control(terminal, labels["refresh"])
    terminal.key(b"\r")
    terminal.wait(labels["start"])
    terminal.wait_absent(labels["refresh_failed"])
    if "×" in terminal.screen.text():  # The failure notification can cover the pinned clock.
        terminal.click_text("×")
        terminal.wait_absent("×")


def check_external_changes(terminal, output, name, labels, report, args):
    service = Path(str(report) + ".service")
    service.write_text("active")
    Path(str(report) + ".watch").touch()
    terminal.wait(labels["running"])
    reveal_install_text(terminal, labels["view"])
    terminal.wait_absent(labels["start"])
    capture(terminal, output, name + "-externally-started", args)
    service.write_text("inactive")
    terminal.wait(labels["start"])
    capture(terminal, output, name + "-externally-stopped", args)
    terminal.key(b"3")
    terminal.wait_absent(labels["view"])
    service.write_text("absent")
    terminal.key(b"g")
    terminal.wait(labels["go_install"])
    terminal.click_text(labels["go_install"])
    terminal.wait(labels["install"])
    terminal.wait("v1.19.33")
    terminal.wait_absent(labels["start"])
    capture(terminal, output, name + "-externally-uninstalled", args)


def exercise_options(terminal, output, name, labels, args):
    original_size = terminal.screen.columns, terminal.screen.rows
    terminal.wait(labels["source"])
    terminal.wait(labels["network"])

    def configure_route():
        terminal.click_text(labels["choices"][0])
        terminal.wait(labels["choices"][2])
        terminal.key(b"\x1b[F")  # Last menu entry opens custom settings.
        terminal.key(b"\r")
        terminal.wait(labels["choices"][2])

    configure_route()
    for label in labels["choices"]:
        terminal.wait(label)
    capture(terminal, output, name + "-network-direct", args)
    terminal.key(b"\x1b[C")  # Direct -> GitHub acceleration
    terminal.wait(labels["prefix"])
    prefix = "https://pty.invalid/"
    terminal.replace_default_acceleration_url(prefix)
    capture(terminal, output, name + "-network-accelerated", args)
    terminal.key(b"\t")  # Clear address
    terminal.key(b"\t")  # Preview full URL
    terminal.key(b"\r")
    for _ in range(12):
        settle(terminal)
        if "version.txt" in terminal.screen.text():
            break
        terminal.key(b"\x1b[B")
    terminal.wait("version.txt")
    capture(terminal, output, name + "-network-url-preview", args)
    terminal.key(b"\x1b[Z")  # Clear address
    terminal.key(b"\x1b[Z")  # Address field
    settle(terminal)
    for columns, rows in ((60, 20), (80, 24), (120, 32)):
        terminal.resize(columns, rows)
        settle(terminal)
        terminal.wait(prefix)
        terminal.key(b"x")
        terminal.wait(prefix + "x")
        terminal.key(b"\x7f")
        terminal.wait_absent(prefix + "x")
        capture(terminal, output, name + "-network-resize-%dx%d" % (columns, rows), args)
    terminal.key(b"\x1b")
    terminal.wait_absent(labels["prefix"])
    # Reopening must restore the applied direct method and discard the draft.
    configure_route()
    terminal.wait_absent(prefix)
    terminal.wait_absent(labels["prefix"])
    capture(terminal, output, name + "-network-discarded", args)
    terminal.click_text(labels["choices"][2])
    terminal.wait(labels["proxy"])
    terminal.key(b"\t")
    terminal.key(b"socks5://127.0.0.1:1080")
    terminal.wait("*" * 12)
    capture(terminal, output, name + "-network-proxy", args)
    terminal.click_text(labels["save"])
    terminal.wait_absent(labels["choices"][1])
    terminal.wait(labels["choices"][2])
    terminal.wait("v1.19.33")
    capture(terminal, output, name + "-network-applied", args)
    terminal.resize(*original_size)
    settle(terminal)
    terminal.click_text("v1.19.33")
    terminal.wait(labels["specific"])
    terminal.key(b"\x1b[B")
    terminal.key(b"\r")
    terminal.wait(labels["identifier"])
    terminal.key(b"v1.19.32")
    terminal.wait("v1.19.32")
    capture(terminal, output, name + "-specific", args)
    terminal.click_text(labels["specific"])
    terminal.wait(labels["local"])
    terminal.key(b"\x1b[F")
    terminal.key(b"\r")
    terminal.wait(labels["path"])
    terminal.key(b"/opt/mihomo")
    terminal.wait("/opt/mihomo")
    terminal.wait_absent(labels["identifier"])
    capture(terminal, output, name + "-local", args)
    # Both inputs are drafts. Leave input editing before the shared page
    # navigation and exit checks, so their shortcuts do not enter the path.
    terminal.key(b"\x1b")


def exercise_first_install(terminal, output, name, labels, args, report, scenario, expected):
    if scenario == "unsupported":
        for key in (b"i", b"b", b"\t", b"\r"):
            terminal.key(key)
            settle(terminal)
            screen = terminal.screen.text()
            assert labels["checking"] not in screen and labels["install"] not in screen, screen
        terminal.key(b"\x1b")
        terminal.key(b"1")
        expected["checks"] = 0
        return
    if scenario == "start-port":
        screen = terminal.screen.text()
        assert "127.0.0.1:7897" not in screen and labels["conflict"] not in screen, screen
    if scenario == "local-retry":
        terminal.key(b"b")
        terminal.wait(labels["path"])
        terminal.key(b"/opt/mihomo")
        terminal.wait("/opt/mihomo")
    elif scenario == "pinned":
        reveal_install_text(terminal, labels["stable"])
        terminal.click_text(labels["stable"])
        terminal.wait(labels["specific"])
        terminal.key(b"\x1b[B")
        terminal.key(b"\r")
        terminal.wait(labels["identifier"])
        terminal.key(b"v1.19.32")
        terminal.wait("v1.19.32")
        capture(terminal, output, name + "-specific", args)
    else:
        focus_control(terminal, labels["install"])
    # No transfer checkpoint is needed for these interaction cases.
    for stage in ("download", "geo"):
        Path(str(report) + "." + stage).touch()
    terminal.key(b"\r")
    expected.update(resolves=int(scenario != "local-retry"), prepares=1, installs=1)
    if scenario in ("resolve-retry", "prepare-retry", "local-retry"):
        failed = "resolve" if scenario == "resolve-retry" else "prepare"
        terminal.wait("fixture " + failed + " failed")
        capture(terminal, output, name + "-failed-stage", args)
        focus_control(terminal, labels["retry"])
        terminal.key(b"\r")
        expected[failed + "s"] += 1
    terminal.wait(labels["import"])
    settle(terminal)
    screen = terminal.screen.text()
    assert re.search(r"›\s*(?:\[\s*)?" + re.escape(labels["import"]), screen), screen
    middle = labels["start"]
    assert screen.index(labels["view"]) < screen.index(middle) < screen.index(labels["import"]), screen
    capture(terminal, output, name + "-result", args)
    terminal.key(b"\x1b[Z")
    settle(terminal)
    assert re.search(r"›\s*(?:\[\s*)?" + re.escape(middle), terminal.screen.text()), terminal.screen.text()
    if scenario == "start-port":
        assert "127.0.0.1:7897" not in screen and labels["conflict"] not in screen, screen
        terminal.key(b"\r")
        expected["starts"] = 1
        terminal.wait(labels["conflict"])
        terminal.wait("7898")
        terminal.wait(labels["manual_port"])
        terminal.wait(labels["start_port"])
        settle(terminal)
        screen = terminal.screen.text()
        assert re.search(r"›\s*(?:\[\s*)?" + re.escape(labels["cancel"]), screen), screen
        capture(terminal, output, name + "-conflict", args)
        terminal.key(b"\r")
        terminal.wait_absent(labels["conflict"])
        terminal.wait(labels["import"])
        focus_control(terminal, labels["view"])
        terminal.key(b"\r")
    elif scenario == "import":
        terminal.key(b"\t")
        terminal.key(b"\r")
        terminal.wait(labels["url"])
        capture(terminal, output, name + "-input", args)
        terminal.key(b"/tmp/onboarding-subscription.yaml")
        # A narrow input scrolls to the end. The fixture checks the complete submitted path.
        terminal.wait("subscription.yaml")
        terminal.key(b"\r\r")  # Both submissions precede the validation result.
        Path(str(report) + ".import").touch()
        terminal.wait("First subscription")
        capture(terminal, output, name + "-imported", args)
        expected["imports"] = 1
        terminal.key(b"1")
        terminal.wait(labels["stopped"])
    else:
        focus_control(terminal, labels["view"])
        terminal.key(b"\r")
        terminal.wait(labels["stopped"])


def run(binary, output, language, profile, sizes, args, scenario):
    labels = words(language)
    with tempfile.TemporaryDirectory(prefix="lazyclash-onboarding-pty-") as temporary:
        home = Path(temporary) / "home"
        for columns, rows in sizes:
            name = "%s-%s-%sx%s-%s" % (language, profile, columns, rows, scenario)
            report = Path(temporary) / (name + "-calls.json")
            if args.test_binary:
                environment = {"LAZYCLASH_INSTALL_PTY_REPORT": str(report),
                               "LAZYCLASH_INSTALL_PTY_SCENARIO": scenario,
                               "LAZYCLASH_INSTALL_PTY_LANGUAGE": language}
                terminal = SMOKE.Terminal.fixture(
                    binary, "TestInstallFlowPTYFixture", environment=environment, language=language,
                    profile=profile, screen_type=StyledScreen, columns=columns, rows=rows)
            else:
                instance = UserInstance(binary, home, "lazyclash-onboarding-" + uuid.uuid4().hex[:12])
                arguments = instance.product("--lang", language)
                command = [sys.executable, "-c", WRAPPER, str(columns), str(rows), profile, language, *arguments]
                terminal = SMOKE.Terminal(command)
                terminal.screen = StyledScreen(columns, rows)
            expected = {"checks": 1, "resolves": 0, "prepares": 0, "installs": 0, "starts": 0, "imports": 0}
            try:
                terminal.wait(labels["install_title"])
                terminal.wait(labels["absent"])
                if scenario == "unsupported":
                    terminal.wait("Linux")
                elif scenario in ("check-retry", "check-local", "pinned"):
                    actions = [labels[key] for key in ("change_method", "specify_file", "retry")]
                    if scenario == "check-local":
                        terminal.wait(labels["checking"])
                        capture(terminal, output, name + "-checking", args)
                        for label in actions:
                            assert label not in terminal.screen.text(), terminal.screen.text()
                        Path(str(report) + ".checking").touch()
                    terminal.wait(labels["check_failed"])
                    for label in actions:
                        terminal.wait(label)
                    text = terminal.screen.text()
                    positions = [text.index(label) for label in actions]
                    assert positions == sorted(positions), text
                    assert "Fixture version check failed" not in text, text
                else:
                    terminal.wait(labels["install"])
                    if args.test_binary:
                        terminal.wait("v1.19.33")
                capture(terminal, output, name + "-initial", args)
                check_install_frame(terminal.screen, labels["install_title"], profile)
                screen = terminal.screen.text()
                if labels["network_card"] in screen:
                    raise AssertionError("Fresh overview displayed an installed-only card")
                if labels["quit"] not in screen.splitlines()[-1]:
                    raise AssertionError("Quit hint is not in the final terminal row")
                if scenario in FIRST_INSTALL_CASES:
                    exercise_first_install(terminal, output, name, labels, args, report, scenario, expected)
                elif scenario == "options":
                    exercise_options(terminal, output, name, labels, args)
                    expected["checks"] = 2
                elif scenario == "check-local":
                    terminal.click_text(labels["specify_file"])
                    terminal.wait(labels["path"])
                    terminal.wait("/usr/local/bin/mihomo")
                    terminal.wait_absent(labels["check_failed"])
                    terminal.wait_absent(labels["path_hint"])
                    capture(terminal, output, name + "-file-empty", args)
                    terminal.key(b"opt/mihomo")
                    terminal.wait(labels["path_hint"])
                    capture(terminal, output, name + "-file-relative", args)
                    terminal.key(b"\x01/")  # Prefix the existing draft with a slash.
                    terminal.wait("/opt/mihomo")
                    terminal.wait_absent(labels["path_hint"])
                    capture(terminal, output, name + "-file-path", args)
                    terminal.key(b"\x1b")
                elif args.test_binary:
                    if scenario == "check-retry":
                        terminal.click_text(labels["change_method"])
                        focus_control(terminal, labels["choices"][0])
                        terminal.key(b"\r")  # Open the focused download-method selector.
                        terminal.wait(labels["choices"][2])
                        terminal.key(b"\x1b")
                        terminal.wait_absent(labels["choices"][2])
                        terminal.wait(labels["check_failed"])
                        focus_control(terminal, labels["retry"])
                        terminal.key(b"\r")
                        terminal.wait("v1.19.33")
                        terminal.wait_absent(labels["check_failed"])
                        expected["checks"] = 2
                        capture(terminal, output, name + "-retried", args)
                        focus_control(terminal, labels["install"])
                    if scenario == "phases":
                        focus_control(terminal, labels["install"])
                        terminal.key(b"\r")
                    else:
                        terminal.click_text(labels["install"])
                    terminal.wait(labels["elapsed"])
                    # Verify the default viewport before any Home or scrolling.
                    terminal.wait("60%")
                    settle(terminal)
                    check_transfer_metrics(terminal, "Mihomo", "60%", "12.0 / 20.0 MiB", "2.0 MiB/s")
                    check_group_heading(terminal, labels, 0)
                    download_heading = labels["core"] + "  · " + labels["downloading"]
                    terminal.wait(download_heading)
                    clock_row = check_clock_position(terminal, labels, "header")
                    if scenario == "slow-stall" and elapsed_seconds(terminal, labels["elapsed"]) == 0:
                        terminal.wait(labels["elapsed"] + " 0:01")
                    core_elapsed = elapsed_seconds(terminal, labels["elapsed"])
                    capture(terminal, output, name + "-download", args)
                    if scenario == "phases":
                        tracks = visible_tracks(terminal.screen)
                        # Kitty identifies repeats; legacy terminals send ordinary CRs.
                        terminal.key(b"\x1b[13;1:2u\r\r")
                    if scenario == "success" and (columns, rows) == (60, 20):
                        for small_width in (38, 20):
                            terminal.resize(small_width, rows)
                            settle(terminal)
                            terminal.key(b"\x1b[H")
                            terminal.wait(labels["core"])
                            settle(terminal)
                            check_clock_position(terminal, labels, "wrapped")
                            capture(terminal, output, f"{name}-clock-{small_width}x{rows}", args)
                        terminal.resize(columns, rows)
                        reveal_install_text(terminal, "60%")
                    expected.update(resolves=1, prepares=1, installs=1)
                    if scenario != "cancel":
                        Path(str(report) + ".download").touch()
                        if scenario == "phases":
                            titles = (("正在解压", "正在检查可执行文件", "安装中") if language == "zh-Hans"
                                      else ("Extracting", "Checking executable", "Installing"))
                            for stage, label in zip(("extract", "verify", "deploy"), titles):
                                terminal.wait(label)
                                capture(terminal, output, name + "-" + stage, args)
                                assert visible_tracks(terminal.screen) == tracks, terminal.screen.text()
                                assert check_clock_position(terminal, labels, "header") == clock_row
                                Path(str(report) + "." + stage).touch()
                        if scenario in ("resume", "restart"):
                            terminal.wait("Mihomo 安装包下载中断" if language == "zh-Hans" else "Mihomo package download interrupted")
                            for label in (labels["change_method"], labels["retry"]):
                                terminal.wait(label)
                            capture(terminal, output, name + "-interrupted", args)
                            terminal.click_text(labels["retry"])
                            terminal.wait(labels["core"] + "  · " + labels["downloading"])
                            terminal.wait("60%" if scenario == "resume" else "5%")
                            capture(terminal, output, name + "-retry-transfer", args)
                            expected["installs"] = 2
                            Path(str(report) + ".retry").touch()
                        terminal.key(b"\x1b[H")
                        terminal.wait("75%")
                        check_group_heading(terminal, labels, 0, downloading=True)
                        check_installed_core(terminal, labels, profile)
                        assert check_clock_position(terminal, labels, "header") == clock_row
                        if scenario == "phases":
                            assert visible_tracks(terminal.screen) == tracks, terminal.screen.text()
                        geo_elapsed = elapsed_seconds(terminal, labels["elapsed"])
                        assert geo_elapsed >= core_elapsed, terminal.screen.text()
                        reveal_install_text(terminal, "25%")
                        capture(terminal, output, name + "-geodata", args)
                        if "ASN.mmdb" not in terminal.screen.text():
                            terminal.key(b"\x1b[F")
                        for filename in ("GeoIP.dat", "ASN.mmdb"):
                            terminal.wait(filename)
                        if scenario == "slow-stall":
                            terminal.key(b"\x1b[H")
                            reveal_install_text(terminal, "GeoSite.dat", rows_after=3 if columns <= 60 else 0)
                            Path(str(report) + ".sample").touch()
                            eta = "约剩" if language == "zh-Hans" else "min left"
                            idle = "秒未收到数据" if language == "zh-Hans" else "No data for"
                            terminal.wait(eta)
                            terminal.wait("KiB/s")
                            check_transfer_metrics(terminal, "GeoSite.dat", "25%", "/ 8.0 MiB", "KiB/s", eta)
                            capture(terminal, output, name + "-slow", args)
                            terminal.wait(idle)
                            terminal.wait_absent(eta)
                            terminal.wait_absent("KiB/s")
                            capture(terminal, output, name + "-stalled", args)
                            # The backend is blocked on resume-data. Page and
                            # download state are fixed while the UI clock ticks.
                            if columns == 60 and rows == 20:
                                terminal.key(b"\x1b[H")
                                terminal.wait(labels["core"])
                                terminal.wait(labels["elapsed"])
                                assert "ASN.mmdb" not in terminal.screen.text()
                                check_clock_position(terminal, labels, "header")
                                first = elapsed_seconds(terminal, labels["elapsed"])
                                deadline = time.monotonic() + 5
                                while time.monotonic() < deadline:
                                    terminal.read(0.15)
                                    if (not terminal.screen.synchronized and terminal.screen.state == "text" and
                                            elapsed_seconds(terminal, labels["elapsed"]) >= first + 2):
                                        break
                                else:
                                    raise AssertionError("Installation timer did not advance while stalled\n" + terminal.screen.text())
                                capture(terminal, output, name + "-stalled-clock", args)
                                terminal.key(b"\x1b[F")
                                terminal.wait("ASN.mmdb")
                                settle(terminal)
                                terminal.wait(labels["elapsed"])
                                check_clock_position(terminal, labels, "pinned")
                                assert elapsed_seconds(terminal, labels["elapsed"]) >= first + 2
                                capture(terminal, output, name + "-scrolled-clock", args)
                                terminal.key(b"\x1b[H")
                                terminal.wait(labels["core"])
                            reveal_install_text(terminal, "GeoSite.dat", rows_after=3 if columns <= 60 else 0)
                            Path(str(report) + ".resume-data").touch()
                            terminal.wait("16.0 KiB/s")
                            terminal.wait_absent(idle)
                            terminal.wait_absent(eta)
                            capture(terminal, output, name + "-receiving-again", args)
                        if scenario == "check-retry":
                            terminal.key(b"3")
                            terminal.wait_absent(labels["core"])
                        if scenario == "geo-cancel":
                            cancel_geo = "取消 GeoData 下载" if language == "zh-Hans" else "Cancel GeoData download"
                            reveal_install_text(terminal, cancel_geo)
                            terminal.click_text(cancel_geo)
                        else:
                            Path(str(report) + ".geo").touch()
                        if scenario in ("success", "partial"):
                            terminal.key(b"\x1b[F")
                            terminal.wait("50%")
                            check_group_heading(terminal, labels, 0, downloading=True)
                            check_installed_core(terminal, labels, profile)
                            terminal.key(b"\x1b[F")
                            terminal.wait("50%")
                            capture(terminal, output, name + "-geodata-remaining", args)
                            for filename in ("GeoIP.dat", "ASN.mmdb"):
                                assert re.search(re.escape(filename) + r"[^\n]*50%", terminal.screen.text()), terminal.screen.text()
                            Path(str(report) + ".geo-remaining").touch()
                        if scenario in ("success", "partial", "publish-fail"):
                            check_staged_files(terminal, labels, scenario, language)
                            capture(terminal, output, name + "-staged", args)
                            Path(str(report) + ".publish").touch()
                        if scenario == "result-sync":
                            check_delayed_refresh(terminal, output, name, labels, report, args)
                        if scenario == "check-retry":
                            terminal.wait(labels["stopped"])
                            assert labels["core"] not in terminal.screen.text(), "Background completion switched pages"
                            terminal.key(b"1")
                        reveal_install_text(terminal, labels["view"])
                        terminal.wait(labels["elapsed"])
                        screen = terminal.screen.text()
                        assert screen.index(labels["elapsed"]) < screen.index(labels["view"]), screen
                        check_clock_position(terminal, labels, "header" if labels["core"] in screen else "pinned")
                        finished = elapsed_seconds(terminal, labels["elapsed"])
                        assert finished >= geo_elapsed, screen
                        if scenario == "slow-stall" and columns == 60 and rows == 20:
                            deadline = time.monotonic() + 2
                            while time.monotonic() < deadline:
                                terminal.read(0.15)
                            settle(terminal)
                            assert elapsed_seconds(terminal, labels["elapsed"]) == finished, terminal.screen.text()
                        if scenario in ("partial", "geo-cancel", "publish-fail"):
                            terminal.wait(labels["missing"])
                            check_group_heading(terminal, labels, {"geo-cancel": 0, "partial": 3, "publish-fail": 0}[scenario])
                            capture(terminal, output, name + "-result-files", args)
                        else:
                            assert labels["missing"] not in terminal.screen.text(), terminal.screen.text()
                            check_ready_result_files(terminal, labels, output, name, args)
                            terminal.key(b"\x1b[H")
                            terminal.wait(labels["core"])
                        check_clock_position(terminal, labels, "header")
                        check_installed_core(terminal, labels, profile, "stopped")
                        if scenario == "partial":
                            reveal_install_text(terminal, labels["timeout"])
                            reveal_install_text(terminal, "2.0 / 8.0 MiB")
                        elif scenario == "geo-cancel":
                            reveal_install_text(terminal, "712.0 KiB / 9.0 MiB")
                        elif scenario == "publish-fail":
                            reveal_install_text(terminal, "服务在校验配置时发生变化" if language == "zh-Hans" else "service changed while validating")
                            capture(terminal, output, name + "-publication-error", args)
                        # Allow a snapshot refresh, then navigate away and back.
                        # Neither background completion nor re-entry acknowledges the result.
                        terminal.key(b"3")
                        terminal.wait_absent(labels["view"])
                        terminal.key(b"1")
                        reveal_install_text(terminal, labels["view"])
                        terminal.wait(labels["start"])
                        screen = terminal.screen.text()
                        assert screen.index(labels["view"]) < screen.index(labels["start"]), screen
                        capture(terminal, output, name + "-success", args)
                        if scenario == "result-sync":
                            check_external_changes(terminal, output, name, labels, report, args)
                            expected["checks"] += 1
                        elif scenario in ("start", "start-retry"):
                            terminal.click_text(labels["start"])
                            if scenario == "start-retry":
                                terminal.wait("fixture listener occupied")
                                reveal_install_text(terminal, labels["start"])
                                capture(terminal, output, name + "-start-error", args)
                                terminal.click_text(labels["start"])
                            terminal.wait(labels["starting"])
                            terminal.wait(labels["view"])
                            capture(terminal, output, name + "-starting", args)
                            terminal.key(b"\r")  # A second activation must not start twice.
                            Path(str(report) + ".start").touch()
                            expected["starts"] = 2 if scenario == "start-retry" else 1
                            terminal.wait(labels["running"])
                        else:
                            focus_control(terminal, labels["view"])
                            terminal.key(b"\r")
                            terminal.wait(labels["stopped"])
                        terminal.wait_absent(labels["view"])
                        if scenario != "result-sync":
                            terminal.wait(labels["network_card"])
                    else:
                        terminal.key(b"\x1b")
                        terminal.wait(labels["cancelled"])
                        terminal.wait("v1.19.33")
                        capture(terminal, output, name + "-cancelled", args)
                uninstalled = scenario in ("options", "cancel", "check-local", "unsupported", "result-sync")
                terminal.wait(labels["install_title" if uninstalled else "core"])
                capture(terminal, output, name + "-overview", args)
                terminal.key(b"3")
                terminal.wait(labels["profiles"])
                capture(terminal, output, name + "-profiles", args)
                terminal.exit()
                assert_uninstalled(home)
                if args.test_binary:
                    report_text = report.read_text()
                    (output / report.name).write_text(report_text)
                    calls = json.loads(report_text)
                    if calls != expected:
                        raise AssertionError("Installation flow duplicated or skipped a backend stage: expected %r, got %r" % (expected, calls))
                raw = bytes(terminal.raw)
                (output / (name + ".ansi")).write_bytes(raw)
                check_color_profile(raw, profile, require_rgb=profile == "truecolor",
                                    require_indexed=profile == "256", allow_combined_resets=True)
                print("PASS:", name, expected, flush=True)
            except Exception:
                capture_failure(terminal, output, args, name=name + "-failed")
                raise
            finally:
                terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--test-binary", action="store_true", help="Use an opt-in TUI test binary with in-memory install/check fixture; no real network, core or service")
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append", help="Repeat to select languages; default: both")
    parser.add_argument("--profile", choices=["truecolor", "256", "no-color"], action="append", help="Repeat to select capabilities; default: all")
    parser.add_argument("--size", action="append", help="Repeat COLSxROWS; default: 160x45,120x32,80x24,60x20,120x18")
    parser.add_argument("--scenario", choices=["cancel", "success", "start", "start-retry", "check-retry", "check-local", "options", "partial", "geo-cancel", "resume", "restart", "slow-stall", "phases", "publish-fail", "result-sync", *FIRST_INSTALL_CASES], action="append", help="Default: cancel (unsupported on non-Linux product builds). Other cases require --test-binary")
    capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite)


def run_suite(args, parser):
    sizes = []
    for value in args.size or []:
        try:
            size = tuple(int(value) for value in value.lower().split("x"))
            if len(size) != 2 or min(size) < 12:
                raise ValueError()
            sizes.append(size)
        except ValueError:
            parser.error("--size must be COLSxROWS with both dimensions at least 12")
    configure_fonts(parser, args)
    default_scenario = "unsupported" if not args.test_binary and sys.platform != "linux" else "cancel"
    if not args.test_binary and any(scenario != default_scenario for scenario in args.scenario or []):
        parser.error(f"the product binary on this platform supports --scenario {default_scenario}")
    binary = args.binary.resolve()
    if not binary.is_file() or not os.access(binary, os.X_OK):
        parser.error("--binary must select an already built executable")
    output = args.output.resolve() / (time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6])
    output.mkdir(parents=True)
    for language in args.lang or ["en", "zh-Hans"]:
        for profile in args.profile or ["truecolor", "256", "no-color"]:
            for scenario in args.scenario or [default_scenario]:
                run(binary, output, language, profile, sizes or SIZES, args, scenario)


if __name__ == "__main__":
    main()
