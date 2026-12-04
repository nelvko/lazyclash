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
import codecs
import importlib.util
import json
import os
from pathlib import Path
import re
import sys
import tempfile
import time
import unicodedata
import uuid

from e2e_instance import UserInstance

from tui_layout import sidebar_visible


HERE = Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location("lazyclash_onboarding_terminal", HERE / "pty-smoke.py")
SMOKE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(SMOKE)
PREVIEW_SPEC = importlib.util.spec_from_file_location("lazyclash_onboarding_preview", HERE / "theme-preview.py")
PREVIEW = importlib.util.module_from_spec(PREVIEW_SPEC)
PREVIEW_SPEC.loader.exec_module(PREVIEW)
SIZES = [(160, 45), (120, 32), (80, 24), (60, 20), (120, 18)]
FIRST_INSTALL_CASES = ("unsupported", "start-port", "resolve-retry", "prepare-retry", "local-retry", "pinned", "import")
WRAPPER = """import fcntl, os, struct, sys, termios
for key in ('NO_COLOR', 'COLORTERM', 'CLICOLOR', 'CLICOLOR_FORCE', 'TERM_PROGRAM', 'TMUX', 'TMUX_PANE'):
    os.environ.pop(key, None)
os.environ.update(TERM='xterm-256color', LAZYCLASH_LANG=sys.argv[4])
if sys.argv[3] == 'truecolor': os.environ['COLORTERM'] = 'truecolor'
if sys.argv[3] == '256': os.environ['COLORTERM'] = '256color'
if sys.argv[3] == 'no-color': os.environ['NO_COLOR'] = '1'
fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack('HHHH', int(sys.argv[2]), int(sys.argv[1]), 0, 0))
os.execv(sys.argv[5], sys.argv[5:])
"""
SGR = re.compile(rb"\x1b\[([0-9;:]*)m")
RGB = re.compile(rb"\x1b\[[0-9;:]*[34]8[;:]2[;:]")
INDEXED = re.compile(rb"\x1b\[[0-9;:]*[34]8[;:]5[;:]")
OSC_SET = re.compile(rb"\x1b\](?:10|11);(?!\?)")
DEFAULT_STYLE = ("#d8dee9", "#303841", False, 0)


class StyledScreen(SMOKE.Screen):
    """Keep SGR attributes alongside the existing, tested VT cell geometry."""
    def __init__(self, columns, rows):
        super().__init__(columns, rows)
        self.style = DEFAULT_STYLE
        self.styles = [[self.style] * columns for _ in range(rows)]
        self.style_decoder = codecs.getincrementaldecoder("utf-8")("replace")

    def resize(self, columns, rows):
        self.styles = [(row[:columns] + [self.style] * columns)[:columns] for row in self.styles[:rows]]
        self.styles.extend([[self.style] * columns for _ in range(rows - len(self.styles))])
        super().resize(columns, rows)

    def scroll(self, top, bottom, count):
        count = max(-(bottom - top + 1), min(count, bottom - top + 1))
        region = self.styles[top:bottom + 1]
        blank = [[self.style] * self.columns for _ in range(abs(count))]
        self.styles[top:bottom + 1] = region[count:] + blank if count >= 0 else blank + region[:count]
        super().scroll(top, bottom, count)

    def feed(self, chunk):
        for char in self.style_decoder.decode(chunk):
            width = SMOKE.char_width(char) if self.state == "text" and ord(char) >= 32 and char != "\x7f" else 0
            super().feed(char.encode("utf-8"))
            if width:
                self.styles[self.y][self.x - width:self.x] = [self.style] * width

    def csi(self, final, sequence):
        if final == "m":
            params = [[int(value) if value.isdigit() else 0 for value in group.split(":")]
                      for group in sequence.split(";")]
            fg, bg, bold, underline = self.style
            index = 0
            while index < len(params):
                code, *subparams = params[index]
                if code == 0:
                    fg, bg, bold, underline = DEFAULT_STYLE
                elif code in (1, 22):
                    bold = code == 1
                elif code == 4:
                    underline = subparams[0] if subparams else 1
                elif code == 24:
                    underline = 0
                elif code == 39:
                    fg = DEFAULT_STYLE[0]
                elif code == 49:
                    bg = DEFAULT_STYLE[1]
                elif code in (38, 48, 58):
                    color_params = subparams or [group[0] for group in params[index + 1:index + 5]]
                    mode = color_params[0] if color_params else 0
                    length = 3 if mode == 2 else (1 if mode == 5 else 0)
                    if length and len(color_params) > length:
                        start = 2 if subparams and mode == 2 and len(color_params) >= 5 else 1
                        channels = color_params[start:start + length]
                        color = tuple(channels) if mode == 2 else PREVIEW.palette(channels[0])
                        if code == 38:
                            fg = color
                        elif code == 48:
                            bg = color
                        if not subparams:
                            index += length + 1
                elif 30 <= code <= 37 or 90 <= code <= 97:
                    fg = PREVIEW.palette(code - 30 if code < 90 else code - 90 + 8)
                elif 40 <= code <= 47 or 100 <= code <= 107:
                    bg = PREVIEW.palette(code - 40 if code < 100 else code - 100 + 8)
                index += 1
            self.style = fg, bg, bold, underline
            return
        if sequence.startswith("?") and final == "h" and sequence in ("?1049", "?1047"):
            self.styles = [[self.style] * self.columns for _ in range(self.rows)]
        numbers = [int(value) if value.isdigit() else 0 for value in sequence.split(";")]
        n = numbers[0] or 1
        if final == "J":
            mode = numbers[0]
            if mode in (2, 3):
                self.styles = [[self.style] * self.columns for _ in range(self.rows)]
            elif mode == 0:
                self.styles[self.y][self.x:] = [self.style] * (self.columns - self.x)
                for row in range(self.y + 1, self.rows):
                    self.styles[row] = [self.style] * self.columns
            elif mode == 1:
                for row in range(self.y):
                    self.styles[row] = [self.style] * self.columns
                self.styles[self.y][:self.x + 1] = [self.style] * (self.x + 1)
        elif final == "K":
            start, end = (0, self.columns) if numbers[0] == 2 else ((0, self.x + 1) if numbers[0] == 1 else (self.x, self.columns))
            self.styles[self.y][start:end] = [self.style] * (end - start)
        elif final == "X":
            end = min(self.columns, self.x + n)
            self.styles[self.y][self.x:end] = [self.style] * (end - self.x)
        elif final == "P":
            self.styles[self.y] = (self.styles[self.y][:self.x] + self.styles[self.y][self.x + n:] + [self.style] * n)[:self.columns]
        elif final == "@":
            self.styles[self.y] = (self.styles[self.y][:self.x] + [self.style] * n + self.styles[self.y][self.x:])[:self.columns]
        super().csi(final, sequence)


def settle(terminal):
    deadline, quiet = time.monotonic() + 4, 0
    while time.monotonic() < deadline:
        mark = len(terminal.raw)
        terminal.read(0.03)
        complete = not terminal.screen.synchronized and terminal.screen.state == "text"
        quiet = quiet + 1 if len(terminal.raw) == mark and complete else 0
        if quiet == 2:
            return
    raise AssertionError("PTY did not settle\n" + terminal.screen.text())


def png(screen, path, font_path, cjk_path, size):
    from PIL import Image, ImageDraw, ImageFont
    font = ImageFont.truetype(str(font_path), size)
    cjk = ImageFont.truetype(str(cjk_path), size) if cjk_path else font
    if cjk_path and cjk_path.suffix.lower() == ".ttc":
        # macOS PingFang's default face is HK and contains blank glyphs for
        # some simplified characters. Prefer the SC regular face for zh-Hans.
        for index in range(32):
            try:
                candidate = ImageFont.truetype(str(cjk_path), size, index=index)
            except OSError:
                break
            family, weight = candidate.getname()
            if "SC" in family and weight == "Regular":
                cjk = candidate
                break
    emoji_path = Path("/System/Library/Fonts/Apple Color Emoji.ttc")
    emoji = ImageFont.truetype(str(emoji_path), 20) if emoji_path.is_file() else None
    bold = font
    if font_path.suffix.lower() == ".ttc":
        for index in range(1, 8):
            try:
                candidate = ImageFont.truetype(str(font_path), size, index=index)
            except OSError:
                break
            if candidate.getname()[1] == "Bold":
                bold = candidate
                break
    cell_w = round(font.getlength("M"))
    ascent, descent = font.getmetrics()
    underline_y = ascent + descent + 1
    double_underline = any(style[3] == 2 for row in screen.styles for style in row)
    cell_h = underline_y + (3 if double_underline else 2)
    # Terminals fall back to a symbol font for the one-cell information icon.
    # Menlo has no circled i; its CJK fallback contains the glyph at full width.
    info_font = cjk.font_variant(size=cell_w)
    image = Image.new("RGB", (screen.columns * cell_w, screen.rows * cell_h), DEFAULT_STYLE[1])
    draw = ImageDraw.Draw(image)
    for y, row in enumerate(screen.cells):
        for x, text in enumerate(row):
            if not text:
                continue
            fg, bg, heavy, underline = screen.styles[y][x]
            cells = 2 if unicodedata.east_asian_width(text[0]) in "WF" else 1
            left, top = x * cell_w, y * cell_h
            draw.rectangle((left, top, left + cells * cell_w - 1, top + cell_h - 1), fill=bg)
            chosen = cjk if ord(text[0]) >= 0x2E80 else (bold if heavy else font)
            if 0x2800 <= ord(text[0]) <= 0x28FF:
                dots = ord(text[0]) - 0x2800
                radius = max(1, cell_w // 10)
                for bit, (column, row) in enumerate(((0, 0), (0, 1), (0, 2), (1, 0), (1, 1), (1, 2), (0, 3), (1, 3))):
                    if dots & (1 << bit):
                        center_x = left + round(cell_w * (column + 1) / 3)
                        center_y = top + round(cell_h * (row + 1) / 5)
                        draw.ellipse((center_x - radius, center_y - radius, center_x + radius, center_y + radius), fill=fg)
            elif text in "│─┌┐└┘├┤┬┴┼":
                center_x, center_y = left + cell_w // 2, top + cell_h // 2
                if text in "│┌┐├┤┬┼":
                    draw.line((center_x, center_y, center_x, top + cell_h - 1), fill=fg)
                if text in "│└┘├┤┴┼":
                    draw.line((center_x, top, center_x, center_y), fill=fg)
                if text in "─┐┘┤┬┴┼":
                    draw.line((left, center_y, center_x, center_y), fill=fg)
                if text in "─┌└├┬┴┼":
                    draw.line((center_x, center_y, left + cell_w - 1, center_y), fill=fg)
            elif text == "ⓘ" and cjk_path:
                x0, y0, x1, y1 = info_font.getbbox(text)
                draw.text((left + (cell_w - x1 - x0) // 2, top + (cell_h - y1 - y0) // 2),
                          text, font=info_font, fill=fg)
            elif text == "💤" and emoji:
                draw.text((left + max(0, (cells * cell_w - 20) // 2), top + max(0, (cell_h - 20) // 2)),
                          text, font=emoji, embedded_color=True)
            elif text == "▔":
                draw.rectangle((left, top, left + cell_w - 1, top + max(1, round(cell_h / 8)) - 1), fill=fg)
            elif text in ("▆", "▂"):
                height = round(cell_h * (3 if text == "▆" else 1) / 4)
                draw.rectangle((left, top + cell_h - height, left + cell_w - 1, top + cell_h - 1), fill=fg)
            elif text in ("▄", "▀", "▗", "▝"):
                first_x = left + round(cell_w / 2) if text in ("▗", "▝") else left
                half_height = cell_h // 2
                first_y = top if text in ("▀", "▝") else top + cell_h - half_height
                draw.rectangle((first_x, first_y, left + cell_w - 1, first_y + half_height - 1), fill=fg)
            elif text == "▌":
                draw.rectangle((left, top, left + max(1, round(cell_w / 2)) - 1, top + cell_h - 1), fill=fg)
            else:
                # The selected font already paints the text glyph. Some Pillow
                # backends otherwise draw VS15 itself as a missing glyph.
                draw.text((left, top + 1), text.replace("\ufe0e", ""), font=chosen, fill=fg)
            if underline:
                # Leave room for CJK fallback glyphs below the Latin baseline.
                line_y = top + underline_y
                draw.line((left, line_y, left + cells * cell_w - 1, line_y), fill=fg)
                if underline == 2:
                    draw.line((left, line_y + 2, left + cells * cell_w - 1, line_y + 2), fill=fg)
    image.save(path)


def capture(terminal, output, name, args):
    # Gaps between complete frames are shorter than the busy spinner period.
    # Drain all partial PTY chunks before rendering a screenshot, including on
    # terminals where synchronized output has not been negotiated.
    settle(terminal)
    (output / (name + ".txt")).write_text(terminal.screen.text() + "\n")
    # Each checkpoint already has its rendered screen. Keep the cumulative
    # transcript once, at the end of the session or on failure.
    if name in ("failed", "final"):
        (output / (name + ".ansi")).write_bytes(terminal.raw)
    if args.png:
        png(terminal.screen, output / (name + ".png"), args.font, args.cjk_font, args.font_size)


def assert_uninstalled(home):
    if (home / "installation").exists():
        raise AssertionError("PTY exercise installed a core")


def check_install_frame(screen, title, profile):
    sidebar = sidebar_visible(screen.columns, screen.rows)
    left, right = (22, screen.columns - 4) if sidebar else (2, screen.columns - 3)
    lines = screen.text().splitlines()
    row = next(y for y, line in enumerate(lines) if title in line)
    assert SMOKE.cell_width(lines[row].split(title)[0]) == left + 2, lines[row]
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


def reveal_install_text(terminal, needle):
    """Find a transfer row or footer in a compact, scrollable installation card."""
    settle(terminal)
    if needle in terminal.screen.text():
        return
    terminal.key(b"\x1b[H")
    for _ in range(10):
        settle(terminal)
        if needle in terminal.screen.text():
            return
        terminal.key(b"\x1b[6~")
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
        green = (0x99, 0xc7, 0x94) if profile == "truecolor" else PREVIEW.palette(114)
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
    return ({"overview": "概览", "core": "内核状态", "absent": "未安装", "stopped": "已停止", "network_card": "网络设置",
             "install": "下载并安装", "elapsed": "已用时", "cancelled": "已取消安装",
             "installed": "已安装", "downloading": "下载中", "ready": "已就绪", "missing": "部分订阅规则", "timeout": "连接超时",
             "profiles": "订阅", "quit": "q 退出", "more": "安装选项", "details": "显示详情",
             "summary": "查看摘要", "manager": "服务管理", "specific": "指定 Mihomo 版本", "identifier": "版本号",
             "local": "本地 Mihomo 可执行文件", "path": "绝对路径", "configure": "配置下载方式",
             "network": "下载方式", "prefix": "加速地址",
             "checking": "正在查询 Mihomo 版本", "path_hint": "请输入以 / 开头",
             "check_failed": "版本查询失败", "change_method": "更改下载方式", "specify_file": "填写内核路径",
             "choices": ("直连", "GitHub 加速", "指定代理"), "retry": "重试", "view": "查看概览",
             "start": "启动内核", "starting": "正在启动", "running": "运行中",
             "refresh_failed": "服务状态刷新失败", "refresh": "刷新", "reading": "正在读取内核状态", "go_install": "前往安装",
             "save": "保存", "proxy": "代理服务器地址", "stable": "稳定版", "import": "导入订阅",
             "url": "订阅链接或本地文件路径", "conflict": "启动端口冲突", "manual_port": "手动修改",
             "start_port": "使用该端口启动", "cancel": "取消"}
            if language == "zh-Hans" else
            {"overview": "Overview", "core": "Core Status", "absent": "Not installed", "stopped": "Stopped", "network_card": "Network Settings",
             "install": "Download and install", "elapsed": "Elapsed", "cancelled": "Installation canceled.",
             "installed": "Installed", "downloading": "Downloading", "ready": "Ready", "missing": "Some subscription rules", "timeout": "Connection timed out",
             "profiles": "Profiles", "quit": "q Quit", "more": "Install options", "details": "Show details",
             "summary": "View summary", "manager": "Service manager", "specific": "Specify Mihomo version", "identifier": "Version number",
             "local": "Local Mihomo executable", "path": "Absolute path", "configure": "Configure download method",
             "network": "Download method", "prefix": "Acceleration URL",
             "checking": "Checking Mihomo version", "path_hint": "Enter an absolute",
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
    terminal.key(b"\x1b[H")  # A notification may cover the pinned clock on short screens.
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
    terminal.click_text(labels["more"])
    terminal.wait(labels["summary"])
    terminal.wait(labels["manager"])
    capture(terminal, output, name + "-expanded", args)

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
    terminal.wait("socks5://127.0.0.1:1080")
    capture(terminal, output, name + "-network-proxy", args)
    terminal.click_text(labels["save"])
    terminal.wait_absent(labels["proxy"])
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
        terminal.click_text(labels["more"])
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
        terminal.wait("onboarding-subscription.yaml")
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
            wrapper = WRAPPER
            if args.test_binary:
                environment = {"LAZYCLASH_INSTALL_PTY_REPORT": str(report), "LAZYCLASH_INSTALL_PTY_SCENARIO": scenario}
                wrapper = WRAPPER.replace("os.execv(sys.argv[5], sys.argv[5:])", "os.environ.update(" + repr(environment) + "); os.environ['LAZYCLASH_INSTALL_PTY_LANGUAGE']=sys.argv[4]; os.execv(sys.argv[5], sys.argv[5:])")
                arguments = [str(binary), "-test.run=^TestInstallFlowPTYFixture$", "-test.count=1"]
            else:
                instance = UserInstance(binary, home, "lazyclash-onboarding-" + uuid.uuid4().hex[:12])
                arguments = instance.product("--lang", language)
            command = [sys.executable, "-c", wrapper, str(columns), str(rows), profile, language, *arguments]
            terminal = SMOKE.Terminal(command)
            terminal.screen = StyledScreen(columns, rows)
            expected = {"checks": 1, "resolves": 0, "prepares": 0, "installs": 0, "starts": 0, "imports": 0}
            try:
                terminal.wait(labels["core"])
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
                check_install_frame(terminal.screen, labels["core"], profile)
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
                    terminal.click_text(labels["more"])
                    settle(terminal)
                    for label in actions:
                        terminal.wait(label)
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
                        else:
                            assert labels["missing"] not in terminal.screen.text(), terminal.screen.text()
                        check_group_heading(terminal, labels, {"geo-cancel": 0, "partial": 3, "publish-fail": 0}.get(scenario, 4))
                        check_clock_position(terminal, labels, "header")
                        check_installed_core(terminal, labels, profile, "stopped")
                        capture(terminal, output, name + "-result-files", args)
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
                terminal.wait(labels["core"])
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
                if OSC_SET.search(raw):
                    raise AssertionError("TUI changed terminal foreground/background settings")
                if profile == "truecolor" and not RGB.search(raw):
                    raise AssertionError("True Color run emitted no RGB styles")
                if profile == "256" and (RGB.search(raw) or not INDEXED.search(raw)):
                    raise AssertionError("256-color run used unsupported color styling")
                if profile == "no-color" and any(part not in (b"", b"0") for match in SGR.finditer(raw) for part in match.group(1).split(b";")):
                    raise AssertionError("NO_COLOR run emitted styling")
                print("PASS:", name, expected, flush=True)
            except Exception:
                (output / (name + "-failed.txt")).write_text(terminal.screen.text() + "\n")
                (output / (name + "-failed.ansi")).write_bytes(bytes(terminal.raw))
                if args.png:
                    png(terminal.screen, output / (name + "-failed.png"), args.font, args.cjk_font, args.font_size)
                raise
            finally:
                terminal.cleanup()


def capture_arguments(parser):
    parser.add_argument("--png", action="store_true", help="Also redraw actual PTY cell states as PNG (requires Pillow)")
    parser.add_argument("--font", type=Path, help="Monospace TTF/TTC; defaults to Menlo or DejaVu Sans Mono")
    parser.add_argument("--cjk-font", type=Path, help="Chinese TTF/TTC; defaults to installed PingFang or Noto CJK")
    parser.add_argument("--font-size", type=int, default=18)


def configure_fonts(parser, args):
    if not args.png:
        return
    from PIL import Image  # noqa: F401
    fonts = [args.font] if args.font else [Path("/System/Library/Fonts/Menlo.ttc"), Path("/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf")]
    args.font = next((font for font in fonts if font.is_file()), None)
    if args.font is None:
        parser.error("--font must select an existing monospace TTF/TTC file")
    cjk_fonts = ([args.cjk_font] if args.cjk_font else
                 [Path("/System/Library/Fonts/PingFang.ttc"),
                  *Path("/System/Library/AssetsV2").glob("com_apple_MobileAsset_Font*/*/AssetData/PingFang.ttc"),
                  Path("/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc"),
                  Path("/System/Library/Fonts/Supplemental/Songti.ttc")])
    args.cjk_font = next((font for font in cjk_fonts if font.is_file()), None)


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
