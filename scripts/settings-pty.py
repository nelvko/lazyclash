#!/usr/bin/env python3
"""Verify Settings in a real controlling PTY with an opt-in memory backend.

No core, network, managed files or service is used. Optional PNGs redraw actual
PTY cells and colors; they are not native terminal-app screenshots.
"""
import argparse
import json
from pathlib import Path
import re
import sys
import time
import uuid

from tui_layout import dropdown_option, dropdown_trigger, sidebar_visible

from pty_checks import check_color_profile, load_labels


SIZES = ((240, 45), (200, 40), (160, 45), (120, 32), (105, 32), (104, 32),
         (100, 28), (99, 28), (84, 24), (83, 24), (80, 24), (60, 20), (40, 16), (240, 45))


def labels(language):
    return load_labels(language)


def position(terminal, label):
    return terminal.screen.require_text(label)


def click(terminal, point):
    terminal.click(*point)


def check_dialog_heading(terminal, words, title, body):
    # The account editor and its settings row have the same title. Match it
    # above the dialog body, at the body's left inset.
    x, body_y = position(terminal, words[body])
    matches = [y for y, row in enumerate(terminal.screen.cells[:body_y])
               if "".join(row[x:]).startswith(words[title])]
    assert matches, (title, x, body_y)
    y = matches[-1]
    # At a two-cell inset the no-color modal outline occupies the outer cell.
    assert "".join(terminal.screen.cells[y][x-2:x]) in ("  ", "│ "), "unexpected title marker"
    assert terminal.screen.cells[y+1][x] == "─", "missing divider below title"


def check_port_row(terminal, words, key):
    x, y = position(terminal, words["access." + key])
    row = terminal.screen.cells[y]
    left = row.index("│", x)
    right = row.index("│", left + 1)
    value = "7897" if key == "mixed" else words["access.disabled"]
    assert "".join(row[left+1:right]).strip().startswith(value), (key, y, row[left:right+1])
    caption = "".join(row[x:left]).strip()
    expected = words["access." + key] + ("" if key == "http" else " ⓘ")
    assert caption == expected, (key, caption)
    if key == "mixed":
        assert "×" in row[left:right], "clear action must use ×"
    return left, right, y


def check_port_frames(terminal, fields, *, framed):
    rows = terminal.screen.cells
    for left, right, y in fields:
        corners = (rows[y-1][left], rows[y-1][right], rows[y+1][left], rows[y+1][right])
        if framed:
            assert corners == ("╭", "╮", "╰", "╯"), ("field frame", y, corners)
        else:
            assert corners[0] != "╭" and corners[2] != "╰", ("compact field", y, corners)


def check_wide_port_spacing(terminal, words, fields):
    check_port_frames(terminal, fields, framed=True)
    rows = terminal.screen.cells
    start, standard_y = position(terminal, words["access.standard"])
    _, transparent_y = position(terminal, words["access.transparent"])
    right = fields[0][1]
    # Only check cells inside the modal. The dashboard is still visible outside.
    def blank(y):
        assert not "".join(rows[y][start:right+1]).strip(), ("expected blank row", y)

    for heading, group in ((standard_y, fields[:3]), (transparent_y, fields[3:])):
        first_y = group[0][2]
        blank(heading + 1)
        assert first_y - 1 == heading + 2, ("heading to input", heading, first_y)
        for previous, current in zip(group, group[1:]):
            assert current[2] - previous[2] == 3, ("within group", previous, current)
    socks_bottom = fields[2][2] + 1
    blank(socks_bottom + 1)
    blank(socks_bottom + 2)
    assert transparent_y == socks_bottom + 3, ("between groups", socks_bottom, transparent_y)
    last_bottom = fields[-1][2] + 1
    blank(last_bottom + 1)
    assert rows[last_bottom+2][start] == "─", "missing footer separator after bottom margin"


def hover(terminal, x, y):
    terminal.hover(x, y)
    terminal.settle()


def switch_track(enabled):
    return "░░░░██" if enabled else "██░░░░"


def card_bounds(screen, label_x):
    sidebar = sidebar_visible(screen.columns, screen.rows)
    left, end = (22, screen.columns - 3) if sidebar else (2, screen.columns - 2)
    if end - left >= 80:
        split = left + (end - left - 2) // 2
        if label_x < split:
            end = split
        else:
            left = split + 2
    return left, end


def check_card_stacks(terminal, words, columns):
    screen = terminal.screen
    starts = []
    for column in columns:
        previous = None
        for heading in column:
            x, y = position(terminal, words["settings." + heading])
            left, end = card_bounds(screen, x)
            assert x == left + 2, heading
            if previous is None:
                starts.append((x, y))
            else:
                prev_heading, prev_x, prev_y = previous
                assert x == prev_x and y > prev_y, heading + " is out of order"
                # Bottom padding, inter-card gap and top padding.
                assert all(not "".join(row[left:end]).strip() for row in screen.cells[y-3:y]), heading
                if prev_heading != "mihomo":
                    assert "".join(screen.cells[y-4][left:end]).strip(), heading + " has trailing blank rows"
            previous = heading, x, y
    if len(starts) == 2:
        (left_x, left_y), (right_x, right_y) = starts
        assert left_x < right_x and left_y == right_y


def check_switch(terminal, words, key, enabled, profile):
    label_x, y = position(terminal, words[key])
    row = terminal.screen.cells[y]
    _, right = card_bounds(terminal.screen, label_x)
    track_x = right - 8
    assert "".join(row[track_x:right]) == switch_track(enabled) + "  ", key
    before_track = "".join(row[label_x:track_x])
    annotated = key in ("dashboard.interface.keyHints", "settings.unifiedDelay", "settings.tcpConcurrent")
    label = words[key] + (" ⓘ" if annotated else "")
    assert before_track.startswith(label) and before_track[len(label):].strip(" ›") == "", (key, before_track)
    if profile != "no-color":
        styles = terminal.screen.styles[y]
        rail_x, thumb_x = (track_x, track_x + 4) if enabled else (track_x + 2, track_x)
        rail = styles[rail_x]
        assert rail[0] == rail[1] and rail[1] != styles[right-1][1], (key, "rail", rail)
        assert styles[thumb_x][0] != rail[0], (key, "thumb", styles[thumb_x])
    return track_x, y


def open_setting_dropdown(terminal, words, key):
    label_x, y = position(terminal, words[key])
    _, right = card_bounds(terminal.screen, label_x)
    # The trigger wraps below the label in compact layouts.
    for row_y in range(y, min(y+4, len(terminal.screen.cells))):
        row = terminal.screen.cells[row_y]
        if "▾" in row[label_x:right]:
            click(terminal, (row.index("▾", label_x, right), row_y))
            return
    raise AssertionError("Missing dropdown for " + key)


def open_lan_editor(terminal, words):
    terminal.click_text(words["settings.allowLAN"])
    terminal.wait("bind-address")


def save_lan_toggle(terminal, words):
    open_lan_editor(terminal, words)
    terminal.key(b" ")
    terminal.settle()
    terminal.click_text(words["profile_settings.save"])


def apply_settings_review(terminal, words):
    terminal.wait(words["ports.apply"])
    terminal.settle()
    _, footer_y = position(terminal, words["ports.back_edit"])
    click(terminal, terminal.screen.require_text(words["ports.apply"], first_row=footer_y))
    terminal.wait_absent(words["ports.back_edit"])
    dismiss_toasts(terminal)


def toggle_setting(terminal, words, key, enabled, profile):
    click(terminal, check_switch(terminal, words, key, enabled, profile))
    dismiss_toasts(terminal)
    check_switch(terminal, words, key, not enabled, profile)


def focus(terminal, label, row_label, footer_hint=""):
    pattern = re.compile(r"›\s*(?:[<\[]\s*)?" + re.escape(label))
    if label in (switch_track(True), switch_track(False)):
        # Several settings share the same rail. Match the focused rail on its own row.
        pattern = re.compile(re.escape(row_label) + r"[^\n]*› *" + re.escape(label))
    row_marker = re.compile(r"› +" + re.escape(row_label.split()[0]))
    for _ in range(36):
        terminal.settle()
        screen = terminal.screen.text()
        if terminal.screen.columns <= 40 and footer_hint:
            # A narrow footer may omit the focused action. Match the marker
            # to the control on its own row to distinguish identical switches.
            if any(row_label in row and label in row and (pattern.search(row) or row_marker.search(row))
                   for row in screen.splitlines()[:-1]):
                return
        if (pattern.search(screen) or row_marker.search(screen)) and label in screen and footer_hint in screen.splitlines()[-1]:
            return
        terminal.key(b"\t")
    raise AssertionError("Tab did not reveal " + label + "\n" + terminal.screen.text())


def dismiss_toasts(terminal):
    for _ in range(8):
        terminal.settle()
        # A save can publish its new snapshot before its busy footer closes.
        # Wait for the next action to be enabled before returning to the caller.
        if "Ctrl+C" in terminal.screen.text().splitlines()[-1]:
            terminal.wait_absent("Ctrl+C")
            continue
        if "×" not in terminal.screen.text():
            return
        click(terminal, position(terminal, "×"))
    raise AssertionError("Toasts still cover the Settings cards")


def fixture_terminal(preview, binary, report, language, profile, *, no_bind_ips=False, switches=False, keepalive=False):
    environment = {"LAZYCLASH_SETTINGS_PTY_REPORT": str(report), "LAZYCLASH_SETTINGS_PTY_LANGUAGE": language}
    if switches:
        environment["LAZYCLASH_SETTINGS_PTY_SWITCHES"] = "1"
    if keepalive:
        environment["LAZYCLASH_SETTINGS_PTY_KEEPALIVE_RESTART"] = "1"
    if no_bind_ips:
        environment["LAZYCLASH_SETTINGS_PTY_NO_BIND_IPS"] = "1"
    return preview.Terminal.fixture(
        binary, "TestSettingsPTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen)


def check_stable_hover(terminal, y, left, right, points):
    screen = terminal.screen
    cells, styles = screen.cells[y][left:right], screen.styles[y][left:right]
    for x in points:
        hover(terminal, x, y)
        assert screen.cells[y][left:right] == cells, ("hover changed row text", x, y)
        assert screen.styles[y][left:right] == styles, ("hover changed row style", x, y)


def check_tab_hover(preview, terminal, names, starts, left, right, profile, output, args):
    screen = terminal.screen
    x, y = position(terminal, names[0])
    selected = starts[2]
    widths = [preview.cell_width(name) for name in names]
    rail = ["─"] * (selected - x) + ["━"] * widths[2] + ["─"] * (right - 2 - selected - widths[2])
    hover(terminal, left, y)
    panel = screen.styles[y][left][1]
    labels = screen.cells[y][left:right]
    idle = screen.styles[y][left:right]
    rule = screen.styles[y+1][left:right]
    accent = screen.styles[y][selected][0]
    if profile != "no-color":
        assert all(style[1] == panel for style in idle + rule), "pointer-away left a highlighted cell"
        assert accent[2] > accent[0] and all(
            style[0] == accent for style in screen.styles[y+1][selected:selected+widths[2]]
        ), "the selected segment does not share the title accent"
        assert all(style[0] != accent for style in
                   screen.styles[y+1][x:selected] + screen.styles[y+1][selected+widths[2]:right-2]
                   ), "the selected segment exceeds the title"
        assert screen.styles[y][selected][2] and not screen.styles[y][x][2]

    for tab, state in ((0, "access-hover"), (2, "current-hover"), (None, "pointer-away")):
        if tab is None:
            points = [left]
        else:
            start, end = starts[tab]-1, starts[tab]+widths[tab]
            points = [start, end, starts[tab]]
        for target in points:
            hover(terminal, target, y)
            assert screen.cells[y][left:right] == labels, ("hover changed tab text", state, target)
            assert screen.cells[y+1][x:right-2] == rail, "hover moved the active underline"
            assert screen.styles[y+1][left:right] == rule, "hover recolored the underline"
            assert screen.styles[y][left:right] == idle, ("hover recolored a tab", state, target)
        preview.capture(terminal, output, "resources-focused-%s-%dx%d" % (state, screen.columns, screen.rows), args)


def check_tab_strip(preview, terminal, words, profile, output, args):
    terminal.resize(200, 46)
    terminal.settle()
    click(terminal, position(terminal, words["settings.tab.access"]))
    for width, height in ((200, 46), (40, 24)):
        terminal.resize(width, height)
        terminal.settle()
        names = [words["settings.tab." + tab] for tab in ("access", "network", "resources")]
        if names[0] not in terminal.screen.text():
            names = [words["settings.tab." + tab + ".compact"] for tab in ("access", "network", "resources")]
        # Reveal the complete Access pane in the single-column viewport.
        if width == 40:
            for _ in range(8):
                if position(terminal, names[0])[1] <= 6:
                    break
                terminal.mouse_event(65, 36, 11)
                terminal.settle()
        x, y = position(terminal, names[0])
        left, right = card_bounds(terminal.screen, x)
        assert x == left + 2, "the first tab should start at the card inset"
        strip = "".join(terminal.screen.cells[y][x:right])
        starts = []
        for name in names:
            prefix, found, _ = strip.partition(name)
            assert found, name
            starts.append(x + preview.cell_width(prefix))
        gaps = [b - a - preview.cell_width(name) for a, b, name in zip(starts, starts[1:], names)]
        if width == 200:
            assert gaps == [4, 4], gaps
        else:
            assert gaps[0] == gaps[1] and min(gaps) >= 1, gaps
        items = ["proxyInbound", "proxyPorts", "allowLAN", "accessRules",
                 "proxyAuth", "proxyAddress", "controlAPI", "externalControl"]
        points = [position(terminal, words["settings." + item]) for item in items]
        offsets = [b[1]-a[1] for a, b in zip(points, points[1:])]
        assert all(delta >= (2 if width == 200 else 1) for delta in offsets), (points, offsets)
        assert points[2][0] == points[3][0] == points[4][0], "LAN access, access rules and authentication should align"
        address = "http://127.0.0.1:7897"
        assert address in terminal.screen.text(), "missing local proxy address"
        summary = words["settings.authNotConfigured"] + " ❯"
        auth_x, auth_y = points[4]
        wraps = preview.cell_width(words["settings.proxyAuth"] + "  " + summary) > right-2-auth_x
        assert position(terminal, summary) == (right-2-preview.cell_width(summary), auth_y+int(wraps))
        # In the single column, the General card's height affects how many
        # wheel steps are needed to reveal Core Management.
        def next_card_position():
            steps = 0
            while width == 40 and words["settings.core"] not in terminal.screen.text() and steps < height:
                terminal.mouse_event(65, 36, 11)
                terminal.settle()
                steps += 1
            row = position(terminal, words["settings.core"])[1]
            for _ in range(steps):
                terminal.mouse_event(64, 36, 11)
                terminal.settle()
            return steps, row

        next_card_y = next_card_position()
        preview.capture(terminal, output, "ports-access-%dx%d" % (width, height), args)
        row_x, row_y = points[1]
        check_stable_hover(terminal, row_y, left, right, (row_x, right-3))
        lan_x, lan_y = points[2]
        check_stable_hover(terminal, lan_y, left, right, (lan_x, right-3))
        # Keyboard focus stays on the selected tab as the mouse moves.
        for key in ("settings.ipv6", "settings.geoGroup"):
            terminal.key(b"\x1b[C")
            terminal.wait(words[key])
            terminal.settle()
            assert next_card_position() == next_card_y, "tab switch moved the next card"
        x, y = position(terminal, names[0])
        check_tab_hover(preview, terminal, names, starts, left, right, profile, output, args)
        click(terminal, (x, y))
        terminal.settle()
    terminal.resize(160, 45)
    terminal.settle()
    click(terminal, position(terminal, words["settings.tab.access"]))
    terminal.wait(words["settings.proxyPorts"])


def check_proxy_auth(preview, terminal, words, output, args):
    usernames = ("desktop", "tablet")
    passwords = ("demo-desktop", "demo-tablet")

    def check_summary_redaction():
        assert all(password not in terminal.screen.text() for password in passwords), "summary displayed a proxy password"

    def check_count(count):
        if count == 0:
            label = words["settings.authNotConfigured"]
        elif count == 1:
            label = words["settings.authOneUser"]
        else:
            label = words["settings.authUserCount"] % count
        terminal.wait(label + " ❯")
        title = words["settings.proxyAuth"]
        x, y = position(terminal, title)
        _, end = card_bounds(terminal.screen, x)
        row = "".join(terminal.screen.cells[y][x:end])
        assert row[len(title):].strip() == label + " ❯", row
        assert all(name not in row for name in usernames), "settings row exposed account details"
        check_summary_redaction()

    def open_editor():
        terminal.click_text(words["settings.proxyAuth"])
        terminal.wait(words["access.authTitle"])
        terminal.wait(words["access.authAdd"])
        check_dialog_heading(terminal, words, "access.authTitle", "access.authHint")

    def review():
        # Removing an account resizes the dialog and moves its action row.
        terminal.settle()
        terminal.click_text(words["profile_settings.save"])
        terminal.wait(words["ports.reviewed"])
        terminal.settle()
        check_summary_redaction()

    def apply_count(count):
        terminal.click_text(words["ports.apply"])
        terminal.wait_absent(words["ports.back_edit"])
        dismiss_toasts(terminal)
        check_count(count)

    check_count(0)
    preview.capture(terminal, output, "proxy-auth-not-configured", args)
    open_editor()
    for index, (username, password) in enumerate(zip(usernames, passwords)):
        if index:
            terminal.click_text(words["access.authAdd"])
        terminal.key(username.encode())
        terminal.wait(username)
        terminal.key(b"\t" + password.encode())
        terminal.wait(password)
        account_row = next(row for row in terminal.screen.cells if username in "".join(row))
        assert password in "".join(account_row), "wide account fields should share a row and show the password"
    preview.capture(terminal, output, "proxy-auth-edit", args)
    terminal.click_text(words["access.authBypass"])
    terminal.wait("skip-auth-prefixes")
    terminal.key(b"\t192.0.2.0/24")
    terminal.wait("192.0.2.0/24")
    preview.capture(terminal, output, "auth-exceptions-160x45", args)
    terminal.resize(40, 24)
    terminal.settle()
    terminal.wait("192.0.2.0/24")
    assert words["profile_settings.save"] in terminal.screen.text()
    preview.capture(terminal, output, "auth-exceptions-40x24", args)
    terminal.resize(160, 45)
    terminal.settle()
    review()
    terminal.wait("192.0.2.0/24")
    assert all(word in terminal.screen.text() for word in words["access.authPrefixAdded"].split())
    for username in usernames:
        terminal.wait(username)
    preview.capture(terminal, output, "proxy-auth-review", args)
    apply_count(2)
    preview.capture(terminal, output, "proxy-auth-count", args)
    open_editor()
    for username in usernames:
        terminal.wait(username)
    terminal.wait(words["access.authOnePrefix"])
    actions = []
    for password in passwords:
        terminal.wait(password)
        _, y = position(terminal, password)
        copy_x, _ = terminal.screen.require_text(words["access.copyAddress"], first_row=y, last_row=y+1)
        remove_x, _ = terminal.screen.require_text(words["access.authRemove"], first_row=y, last_row=y+1)
        assert remove_x-copy_x-preview.cell_width(words["access.copyAddress"]) == 4, "unexpected gap between Copy and Remove"
        assert terminal.screen.styles[y][copy_x][1] == terminal.screen.styles[y][remove_x][1], "Copy should be plain text beside the password"
        actions.append(((copy_x, y), (remove_x, y)))
    preview.capture(terminal, output, "proxy-auth-saved-160x45", args)
    cancel = position(terminal, words["ports.cancel"])
    terminal.click(*actions[0][0])
    notice = words["notification.copyRequested"]
    terminal.wait(notice)
    x, y = position(terminal, notice)
    assert x > terminal.screen.columns // 2 and y < actions[0][0][1], "copy notification should appear in the upper right"
    assert "✓" in terminal.screen.cells[y][:x] and "×" in terminal.screen.cells[y][x:], "missing notification controls"
    preview.capture(terminal, output, "proxy-auth-copy-notification-160x45", args)
    terminal.wait_absent(notice)
    assert position(terminal, words["ports.cancel"]) == cancel
    for (cx, y), (rx, _) in actions:
        assert terminal.screen.require_text(words["access.copyAddress"], first_row=y, last_row=y+1) == (cx, y)
        assert terminal.screen.require_text(words["access.authRemove"], first_row=y, last_row=y+1) == (rx, y)
    terminal.click(*actions[1][0])
    terminal.wait(notice)
    terminal.click_text("×")
    terminal.wait_absent(notice)
    terminal.wait(passwords[1])
    terminal.click_text(usernames[0])
    terminal.resize(40, 16)
    terminal.settle()
    terminal.wait(words["access.authTitle"])
    preview.capture(terminal, output, "proxy-auth-40x16", args)
    for _ in range(6):
        if usernames[1] in terminal.screen.text():
            break
        terminal.key(b"\t")
        terminal.settle()
    assert usernames[1] in terminal.screen.text(), "compact viewport did not reveal the second account"
    terminal.resize(160, 45)
    terminal.settle()
    terminal.click_text(words["access.authRemove"])
    terminal.wait_absent(usernames[0])
    terminal.settle()
    terminal.click_text(words["ports.cancel"])
    terminal.wait_absent(words["access.authAdd"])
    terminal.wait(words["settings.proxyAuth"])
    terminal.settle()
    check_count(2)
    open_editor()
    for username in usernames:
        terminal.wait(username)
    for remaining, removed in ((1, usernames[0]), (0, usernames[1])):
        terminal.click_text(words["access.authRemove"])
        terminal.wait_absent(removed)
        terminal.settle()
        if remaining == 0:
            terminal.click_text(words["access.authBypass"])
            terminal.wait(words["access.authBypassReadOnly"])
            terminal.wait("192.0.2.0/24")
            review()
            terminal.wait(words["ports.lastUser"])
            apply_count(remaining)
        else:
            terminal.click_text(words["profile_settings.save"])
            terminal.wait_absent(words["access.authAdd"])
            dismiss_toasts(terminal)
            check_count(remaining)
        if remaining:
            open_editor()
            terminal.wait(usernames[1])
    open_editor()
    terminal.click_text(words["access.authBypass"])
    terminal.wait(words["access.authBypassReadOnly"])
    terminal.wait("192.0.2.0/24")
    terminal.key(b"\x1b")
    terminal.wait_absent(words["access.authAdd"])
    check_summary_redaction()


def check_bind_address(preview, binary, output, language, profile, args, no_ips):
    output.mkdir(parents=True)
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile, no_bind_ips=no_ips)
    ipv6 = "[2001:db8:1234:5678:abcd:1234:5678:1979]"

    def commit_edit():
        terminal.click_text(words["profile_settings.save"])
        terminal.wait_absent(words["ports.cancel"])
        dismiss_toasts(terminal)

    def reveal_rules():
        for _ in range(terminal.screen.rows):
            if words["settings.accessRules"] in terminal.screen.text():
                return
            terminal.mouse_event(65, 36, 11)
            terminal.settle()

    def check_summary(summary):
        label = words["settings.accessRules"]
        x, y = position(terminal, label)
        right = card_bounds(terminal.screen, x)[1]
        actual = "".join(terminal.screen.cells[y][x:right]).removeprefix(label).strip()
        if not actual:
            actual = "".join(terminal.screen.cells[y + 1][x:right]).strip()
        assert actual == summary, (actual, summary, terminal.screen.text())

    def ipv6_hit_point():
        x, first = position(terminal, "[2001:")
        rows = terminal.screen.cells
        left = max(i for i in range(x) if rows[first][i] == "│") + 1
        right = rows[first].index("│", x)
        label = ""
        for y in range(first, len(rows)):
            if rows[y][left-1] != "│" or rows[y][right] != "│":
                break
            cells = rows[y][left:right]
            label += "".join(cells).replace(" ", "").strip("›✓")
            if label.endswith("eth0"):
                break
        assert label == ipv6 + "eth0", (label, terminal.screen.text())
        if terminal.screen.columns == 40:
            assert y > first, "The long IPv6 option should wrap at 40 columns"
        return left + next(i for i, cell in enumerate(cells) if cell.strip()), y

    try:
        terminal.wait("Settings preview")
        terminal.key(b"7")
        terminal.wait(words["settings.allowLAN"])
        for width, height in ((160, 45), (40, 24)):
            terminal.resize(160, 45)
            terminal.settle()
            terminal.click_text(words["settings.tab.access"])
            terminal.resize(width, height)
            terminal.settle()
            reveal_rules()
            check_summary(words["access.rulesDefault"] + " ❯")
            open_lan_editor(terminal, words)
            if width == 40:
                terminal.key(b" ")  # Inspect the disabled draft after the wide-screen save.
            terminal.wait("127.0.0.1")
            assert words["access.allInterfaces"] not in terminal.screen.text()
            preview.capture(terminal, output, f"lan-readonly-{width}x{height}", args)
            terminal.key(b" ")
            terminal.key(b"\t")  # The enabled switch is followed by the address.
            terminal.settle()
            if no_ips:
                terminal.wait(words["access.allInterfaces"])
                assert "192.0.2.20" not in terminal.screen.text()
                preview.capture(terminal, output, f"manual-{width}x{height}", args)
                terminal.key(b"\x05\x15invalid")
                terminal.wait(words["diagnostic.settings.bindAddress"][:9])
                terminal.key(b"\x05\x15" + (b"192.0.2.71" if width == 160 else b"fd00::71"))
                terminal.settle()
                terminal.click_text(words["access.allInterfaces"])
                terminal.settle()
                assert "invalid" not in terminal.screen.text()
                terminal.key(b"\x05\x15" + (b"192.0.2.71" if width == 160 else b"fd00::71"))
            else:
                terminal.key(b"\x1b[B")
                terminal.wait("192.0.2.20")
                terminal.wait("[2001:")
                terminal.settle()
                last_line = ipv6_hit_point()
                preview.capture(terminal, output, f"dropdown-{width}x{height}", args)
                if width == 160:
                    terminal.mouse_event(65, 0, 0)  # Outside the centered dialog.
                    terminal.key(b"\r")
                    terminal.wait_absent("192.0.2.20")
                    terminal.wait_absent("[2001:")
                    assert "│ *" in terminal.screen.text()
                    preview.capture(terminal, output, "outside-wheel-enter", args)
                    terminal.key(b"\x1b[B")  # Reopen on the retained wildcard.
                    terminal.wait("192.0.2.20")
                    x, y = position(terminal, "192.0.2.20")
                else:
                    x, y = last_line  # The last line of the wrapped IPv6 option.
                terminal.mouse_event(65, x, y)
                terminal.key(b"\r")
                terminal.settle()
                if width == 160:
                    terminal.wait("192.0.2.20")
                    terminal.wait_absent("[2001:")
                else:
                    terminal.wait_absent("eth0")
                    terminal.wait("2001:db8:")
                    terminal.key(b"\x1b[B")
                    terminal.wait("eth0")
                    click(terminal, last_line)
            terminal.settle()
            commit_edit()
            if no_ips or width == 160:
                value = ("192.0.2.71" if width == 160 else "[fd00::71]") if no_ips else "192.0.2.20"
                terminal.wait(value + " ❯")
            if not no_ips:
                reveal_rules()
                terminal.click_text(words["settings.accessRules"])
                terminal.wait("0.0.0.0/0")
                terminal.key(b"\t")
                terminal.wait("192.168.1.50/32")
                terminal.click_text("192.168.1.50/32")
                terminal.key(b"192.0.2.90/32")
                terminal.settle()
                commit_edit()
                check_summary(words["access.rulesCounts"] % (2, 1) + " ❯")
                preview.capture(terminal, output, f"custom-{width}x{height}", args)
                terminal.click_text(words["settings.accessRules"])
                terminal.wait(words["access.rulesReset"])
                terminal.click_text(words["access.rulesReset"])
                terminal.settle()
                commit_edit()
                check_summary(words["access.rulesDefault"] + " ❯")
        terminal.exit()
        saved = json.loads(report.read_text())
        assert saved["port_applies"] == (2 if no_ips else 6)
        assert saved["bind_address"] == ("[fd00::71]" if no_ips else ipv6)
    finally:
        terminal.cleanup()


def check_download_settings(preview, terminal, words, output, args):
    # Start on the Settings row. Test and preview use the in-memory release
    # fixture, so these checks never depend on a public accelerator or proxy.
    terminal.click_text(words["settings.downloadSettings"])
    terminal.wait(words["wizard.network.direct_help"])
    preview.capture(terminal, output, "download-direct-160x45", args)
    terminal.click_text(words["wizard.method.accelerated"])
    terminal.wait(words["wizard.network.prefix"])
    terminal.replace_default_acceleration_url("https://mirror.example/")
    terminal.click_text(words["wizard.network.preview_toggle"])
    terminal.wait("https://mirror.example/https://github.com/")
    preview.capture(terminal, output, "download-preview-160x45", args)
    terminal.click_text(words["wizard.test_connection"])
    terminal.wait(words["wizard.network.tests_passed"])
    assert words["wizard.network.file_download"] not in terminal.screen.text()
    terminal.click_text(words["wizard.network.tests_passed"])
    terminal.wait(words["wizard.network.file_download"])
    preview.capture(terminal, output, "download-tests-160x45", args)
    terminal.click_text(words["wizard.method.proxy"])
    terminal.wait(words["wizard.network.proxy_url"])
    terminal.key(b"\t")
    terminal.key(b"socks5://127.0.0.1:1088")
    terminal.wait("127.0.0.1:1088")
    terminal.resize(40, 24)
    terminal.settle()
    terminal.wait("127.0.0.1:1088")
    preview.capture(terminal, output, "download-proxy-40x24", args)
    terminal.click_text(words["wizard.network.save"])
    terminal.wait_absent(words["wizard.network.proxy_url"])
    terminal.resize(160, 45)
    terminal.settle()
    terminal.wait(words["wizard.method.proxy"] + " ❯")
    terminal.click_text(words["settings.downloadSettings"])
    terminal.wait("socks5://127.0.0.1:1088")
    terminal.click_text(words["wizard.method.direct"])
    terminal.wait(words["wizard.network.direct_help"])
    terminal.click_text(words["wizard.cancel"])
    terminal.wait_absent(words["wizard.network.direct_help"])
    terminal.wait(words["wizard.method.proxy"] + " ❯")


def check_switch_interactions(preview, terminal, words, profile, output, args):
    hints = "dashboard.interface.keyHints"
    point = check_switch(terminal, words, hints, True, profile)
    click(terminal, point)
    terminal.wait("░░░░◌")
    terminal.key(b" ?\r")
    # The footer remains visible and the waiting marker stays on the confirmed side.
    assert words["dashboard.footer.quit"] in terminal.screen.text().splitlines()[-1]
    preview.capture(terminal, output, "preference-save-pending", args)
    terminal.wait("write failed")
    preview.capture(terminal, output, "failed-write-restored", args)
    dismiss_toasts(terminal)
    check_switch(terminal, words, hints, True, profile)
    terminal.key(b"\x14")
    terminal.settle()
    check_switch(terminal, words, hints, False, profile)
    click(terminal, check_switch(terminal, words, hints, False, profile))
    terminal.settle()
    check_switch(terminal, words, hints, True, profile)

    save_lan_toggle(terminal, words)
    terminal.wait(words["ports.confirmSave"])
    terminal.resize(40, 24)
    terminal.settle()
    # English values and Chinese labels can wrap across the modal's frame.
    review = re.sub(r"[\s│]", "", terminal.screen.text())
    for key in ("access.lanListenAddress", "access.lanSources", "access.lanAllSources",
                "access.lanAuth", "access.lanNoAccounts", "ports.back_edit", "ports.apply"):
        assert re.sub(r"\s", "", words[key]) in review, (key, terminal.screen.text())
    cancel_x, cancel_y = position(terminal, words["ports.back_edit"])
    enable_x, enable_y = terminal.screen.require_text(words["ports.apply"], first_row=cancel_y)
    assert (cancel_y, cancel_x) < (enable_y, enable_x)
    preview.capture(terminal, output, "allow-lan-confirm-40x24", args)
    terminal.key(b"\r")
    terminal.wait_absent(words["ports.reviewed"])
    terminal.resize(160, 45)
    terminal.settle()
    terminal.click_text(words["profile_settings.save"])
    terminal.wait(words["ports.confirmSave"])
    apply_settings_review(terminal, words)
    terminal.wait("http://" + words["settings.lanIP"] + ":7897")
    save_lan_toggle(terminal, words)
    terminal.wait_absent(words["ports.cancel"])
    terminal.wait("http://127.0.0.1:7897")
    click(terminal, position(terminal, words["settings.tab.network"].split()[0]))
    terminal.wait(words["settings.keepAliveIdle"])
    toggle_setting(terminal, words, "settings.ipv6", True, profile)
    toggle_setting(terminal, words, "settings.ipv6", False, profile)
    preview.capture(terminal, output, "settings-switches-160x45", args)

    terminal.resize(80, 24)
    terminal.settle()
    terminal.key(b"\x1b[H")
    terminal.settle()
    terminal.wait(words[hints])
    check_switch(terminal, words, hints, True, profile)
    preview.capture(terminal, output, "settings-switches-80x24", args)


def check_keepalive_restart(preview, terminal, words, output, args):
    terminal.click_text(words["settings.tab.network"].split()[0])
    terminal.wait(words["settings.keepAliveIdle"])

    def change_idle():
        terminal.settle()
        click(terminal, position(terminal, words["settings.keepAliveIdle"]))
        terminal.key(b"\x05\x1552")

    change_idle()
    terminal.click_text(words["settings.tab.resources"].split()[0])
    terminal.wait(words["settings.keepAliveRestartTitle"])
    terminal.resize(40, 24)
    terminal.settle()
    body = re.sub(r"[\s│]", "", terminal.screen.text())
    for value in (words["settings.keepAliveIdle"], words["settings.seconds"] % "52",
                  words["ports.restart_warning"], words["ports.cancel"], words["ports.apply_restart"]):
        assert re.sub(r"\s", "", value) in body, (value, terminal.screen.text())
    cancel_x, cancel_y = position(terminal, words["ports.cancel"])
    apply_x, apply_y = position(terminal, words["ports.apply_restart"])
    assert (cancel_y, cancel_x) < (apply_y, apply_x)
    preview.capture(terminal, output, "keepalive-restart-40x24", args)
    terminal.key(b"\r")
    terminal.wait_absent(words["settings.keepAliveRestartTitle"])
    terminal.resize(160, 45)
    terminal.settle()
    terminal.wait(words["settings.geodataLoader"])
    terminal.click_text(words["settings.tab.network"].split()[0])
    terminal.wait(words["settings.keepAliveIdle"])
    assert words["settings.seconds"] % "52" not in terminal.screen.text()
    change_idle()
    terminal.key(b"\t")
    terminal.wait(words["ports.apply_restart"])
    terminal.settle()
    terminal.click_text(words["ports.apply_restart"])
    terminal.wait_absent(words["settings.keepAliveRestartTitle"])
    terminal.wait(words["settings.seconds"] % "52")


def exercise(preview, binary, output, language, profile, args):
    if args.bind_only:
        for no_ips in (False, True):
            check_bind_address(preview, binary, output / ("manual" if no_ips else "options"),
                               language, profile, args, no_ips)
        print(f"PASS {language}/{profile}: bind address selection and manual fallback, access rules, 160x45 and 40x24", flush=True)
        return
    output.mkdir(parents=True)
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile, switches=args.switches_only,
                                keepalive=args.keepalive_only)
    try:
        terminal.wait("Settings preview")
        terminal.key(b"7")
        terminal.wait(words["settings.interface"])
        terminal.settle()
        if args.keepalive_only:
            check_keepalive_restart(preview, terminal, words, output, args)
            terminal.exit()
            calls = json.loads(report.read_text())
            assert calls["core_changes"] == [["keep-alive-idle", "52"]], calls
            print(f"PASS {language}/{profile}: keepalive restart, default Cancel and explicit Apply at 40x24", flush=True)
            return
        if args.download_only:
            check_download_settings(preview, terminal, words, output, args)
            terminal.exit()
            print(f"PASS {language}/{profile}: download tabs, URL preview, connection test, Save and Cancel at 160x45 and 40x24", flush=True)
            return
        if args.switches_only:
            check_switch_interactions(preview, terminal, words, profile, output, args)
            terminal.exit()
            calls = json.loads(report.read_text())
            assert calls["hint_saves"] == 3 and not calls["hints_hidden"], calls
            assert calls["core_changes"] == [["ipv6", "off"], ["ipv6", "on"]], calls
            assert calls["port_applies"] == 2, calls
            print(f"PASS {language}/{profile}: preference retry, LAN confirmation at 40x24, direct disable, and IPv6 controls", flush=True)
            return
        for heading in ("settings.interface", "settings.mihomo", "settings.core"):
            terminal.wait(words[heading])
        terminal.wait("7897 ❯")
        download = words["settings.downloadSettings"]
        method = words["wizard.method.direct"] + " ❯"
        version_x, version_y = position(terminal, "Mihomo")
        download_x, download_y = position(terminal, download)
        assert download_x == version_x and download_y > version_y
        assert words["core_update.check"] not in terminal.screen.text()
        assert position(terminal, method)[1] == download_y
        assert "lazyclash doctor" not in terminal.screen.text()
        check_card_stacks(terminal, words, (("interface", "core"), ("mihomo",)))
        preview.capture(terminal, output, "settings-wide", args)
        click(terminal, (download_x, download_y))
        terminal.wait(words["wizard.method.accelerated"])
        preview.capture(terminal, output, "download-settings", args)
        terminal.key(b"\x1b")
        terminal.wait_absent(words["wizard.method.accelerated"])
        terminal.wait(words["settings.proxyAuth"])
        if not args.modals_only:
            check_tab_strip(preview, terminal, words, profile, output, args)
        if args.tabs_only:
            terminal.exit()
            print("PASS %s/%s: row spacing, tab spacing, keyboard selection and pointer hover at 200x46 and 40x24" % (language, profile), flush=True)
            return
        check_proxy_auth(preview, terminal, words, output, args)
        if args.auth_only:
            terminal.exit()
            assert json.loads(report.read_text())["auth_changes"] == [2, 1, 0]
            print("PASS %s/%s: proxy users, editable passwords, review, persistence, cancel, removal and compact viewport" % (language, profile), flush=True)
            return
        # A tall single column lets the same terminal frame expose the entire reading order.
        terminal.resize(80, 80)
        terminal.settle()
        check_card_stacks(terminal, words, (("interface", "mihomo", "core"),))
        preview.capture(terminal, output, "settings-single-column", args)
        terminal.resize(160, 45)
        terminal.settle()

        tab_y = position(terminal, words["settings.core"])[1]

        def select_tab(tab):
            # On a 160-cell canvas each tab has room for its first word.
            click(terminal, position(terminal, words["settings.tab." + tab].split()[0]))
            terminal.settle()
            assert position(terminal, words["settings.core"])[1] == tab_y, "tab switch moved the next card"

        click(terminal, position(terminal, words["settings.externalControl"]))
        terminal.wait(words["access.controlTitle"])
        terminal.wait(words["access.controlEnabled"])
        check_dialog_heading(terminal, words, "access.controlTitle", "access.controlEnabled")
        terminal.wait("example-api-key")
        terminal.key(b" ")
        terminal.settle()
        switch_x, switch_y = position(terminal, words["access.controlEnabled"])
        assert switch_track(False) in "".join(terminal.screen.cells[switch_y][switch_x:])
        terminal.wait(words["access.controlReadOnly"])
        terminal.wait_absent(words["access.random"])
        terminal.wait("127.0.0.1:9097")
        preview.capture(terminal, output, "external-control-paused-draft", args)
        terminal.key(b" ")
        terminal.wait(words["access.random"])
        terminal.settle()
        switch_x, switch_y = position(terminal, words["access.controlEnabled"])
        assert switch_track(True) in "".join(terminal.screen.cells[switch_y][switch_x:])
        preview.capture(terminal, output, "external-control-wide", args)
        random_x, key_y = position(terminal, words["access.random"])
        copy_x, _ = terminal.screen.require_text(words["access.copyAddress"], first_row=key_y, last_row=key_y+1)
        for x in (random_x, copy_x):
            assert terminal.screen.styles[key_y][x][1] == terminal.screen.styles[key_y-1][x][1], "Key actions should use the dialog background"
        terminal.click(random_x, key_y)
        terminal.wait_absent("example-api-key")
        key_row = "".join(terminal.screen.cells[key_y])
        assert any(re.fullmatch(r"[A-Za-z0-9_-]{32}", word) for word in key_row.split()), "random key was not displayed in full"
        terminal.key(b"\x1b")
        terminal.wait_absent(words["access.controlTitle"])
        terminal.click_text(words["settings.externalControl"])
        terminal.wait("example-api-key")
        terminal.click_text(words["access.tlsSection"])
        terminal.wait(words["access.cert"])
        preview.capture(terminal, output, "external-control-tls", args)
        terminal.resize(40, 24)
        terminal.settle()
        terminal.wait(words["profile_settings.save"])
        preview.capture(terminal, output, "external-control-40x24", args)
        terminal.resize(160, 45)
        terminal.settle()
        address_x, address_y = position(terminal, words["access.address"])
        click(terminal, (address_x + 4, address_y + 2))
        terminal.key(b"\x05\x15127.0.0.1:9098")
        terminal.wait("127.0.0.1:9098")
        terminal.key(b"\r")
        terminal.wait(words["ports.reviewed"])
        terminal.wait("127.0.0.1:9098")
        assert "example-api-key" not in terminal.screen.text(), "review displayed the API access key"
        preview.capture(terminal, output, "external-control-review", args)
        terminal.click_text(words["ports.apply_restart"])
        terminal.wait_absent(words["access.controlTitle"])
        dismiss_toasts(terminal)
        click(terminal, position(terminal, words["settings.proxyPorts"]))
        terminal.wait(words["access.proxyTitle"])
        terminal.wait(words["access.tproxy"])
        terminal.settle()
        keys = ("mixed", "http", "socks", "redir", "tproxy")
        check_dialog_heading(terminal, words, "access.proxyTitle", "access.standard")
        fields = [check_port_row(terminal, words, key) for key in keys]
        assert len({(left, right) for left, right, _ in fields}) == 1, fields
        ys = [y for _, _, y in fields]
        assert ys == sorted(set(ys)), fields
        assert position(terminal, words["access.standard"])[1] < ys[0]
        assert ys[2] < position(terminal, words["access.transparent"])[1] < ys[3]
        check_wide_port_spacing(terminal, words, fields)
        preview.capture(terminal, output, "proxy-ports-wide", args)
        tip_text = words["access.mixed.tooltip"][:12]
        label_x, label_y = position(terminal, words["access.mixed"])
        icon_x = terminal.screen.cells[label_y].index("ⓘ", label_x)
        hover(terminal, icon_x, label_y)
        terminal.wait(tip_text)
        preview.capture(terminal, output, "proxy-ports-tooltip", args)
        hover(terminal, label_x, label_y)
        terminal.wait_absent(tip_text)
        terminal.key(b"\x1bOP")  # F1 shows the focused field's explanation.
        terminal.wait(tip_text)
        terminal.key(b"\x1b")
        terminal.wait_absent(tip_text)
        terminal.wait(words["access.proxyTitle"])
        terminal.resize(200, 46)
        terminal.settle()
        wider = [check_port_row(terminal, words, key) for key in keys]
        assert len({(left, right) for left, right, _ in wider}) == 1, wider
        check_wide_port_spacing(terminal, words, wider)
        preview.capture(terminal, output, "proxy-ports-200x46", args)
        terminal.resize(40, 24)
        terminal.settle()
        mixed = check_port_row(terminal, words, "mixed")
        check_port_frames(terminal, [mixed], framed=False)
        left, right, _ = mixed
        terminal.wait(words["profile_settings.save"])
        preview.capture(terminal, output, "proxy-ports-40x24", args)
        for key in keys[1:]:
            terminal.key(b"\t")
            terminal.settle()
            field = check_port_row(terminal, words, key)
            check_port_frames(terminal, [field], framed=False)
            assert field[:2] == (left, right), (key, field)
        terminal.resize(40, 16)
        terminal.settle()
        check_port_frames(terminal, [check_port_row(terminal, words, "tproxy")], framed=False)
        terminal.wait(words["profile_settings.save"])
        preview.capture(terminal, output, "proxy-ports-40x16", args)
        terminal.resize(160, 45)
        terminal.settle()
        http_left, http_right, http_y = fields[1]
        click(terminal, ((http_left+http_right)//2, http_y))
        terminal.key(b"65536\r")
        terminal.wait(words["access.portRange"])
        _, error_y = position(terminal, words["access.portRange"])
        # A full-height field has a bottom border below the label/value row.
        assert error_y == position(terminal, words["access.http"])[1] + 2
        preview.capture(terminal, output, "proxy-ports-invalid", args)
        # Zero normalizes to the disabled placeholder when a field loses focus.
        terminal.key(b"\x05\x150")
        terminal.wait_absent(words["access.portRange"])
        mixed_left, _, mixed_y = check_port_row(terminal, words, "mixed")
        click(terminal, (mixed_left + 2, mixed_y))
        terminal.settle()
        check_port_row(terminal, words, "http")
        click(terminal, ((http_left+http_right)//2, http_y))
        terminal.key(b"8880")
        terminal.settle()
        terminal.wait("8880")
        preview.capture(terminal, output, "proxy-ports-save", args)
        terminal.key(b"\r")
        terminal.wait_absent(words["access.proxyTitle"])
        terminal.settle()
        port_summary = (words["settings.portCount"] % 2) + " ❯"
        terminal.wait(port_summary)
        if args.modals_only:
            terminal.exit()
            calls = json.loads(report.read_text())
            assert calls["auth_changes"] == [2, 1, 0] and calls["port_applies"] == 2, calls
            print("PASS %s/%s: three access dialogs, TLS disclosure, responsive field layout, review, apply and cancel" % (language, profile), flush=True)
            return
        for host in (words["settings.lanIP"], "127.0.0.1"):
            save_lan_toggle(terminal, words)
            if host == words["settings.lanIP"]:
                terminal.wait(words["ports.confirmSave"])
                apply_settings_review(terminal, words)
            else:
                terminal.wait_absent(words["ports.cancel"])
            terminal.wait("http://" + host + ":7897")
        select_tab("network")
        terminal.wait(words["settings.keepAliveIdle"])
        preview.capture(terminal, output, "settings-connections", args)
        tip_x, tip_y = position(terminal, words["settings.tcpConcurrent"])
        icon_x = terminal.screen.cells[tip_y].index("ⓘ", tip_x)
        tip_text = words["settings.tcpConcurrent.tooltip"][:8]
        hover(terminal, icon_x, tip_y)
        terminal.wait(tip_text)
        hover(terminal, tip_x, tip_y)
        terminal.wait_absent(tip_text)

        def set_number(key, value, formatted):
            click(terminal, position(terminal, words[key]))
            terminal.key(b"\x05\x15" + value.encode() + b"\r")
            terminal.wait(formatted)
            dismiss_toasts(terminal)

        set_number("settings.keepAliveIdle", "57", words["settings.seconds"] % "57")
        set_number("settings.keepAliveInterval", "9", words["settings.seconds"] % "9")
        switch_defaults = {
            "dashboard.interface.keyHints": True, "settings.autostart": True,
            "settings.ipv6": True, "settings.unifiedDelay": False,
            "settings.tcpConcurrent": False, "settings.tcpKeepAlive": True,
        }
        for key in ("dashboard.language.title", "settings.startPage", "settings.theme", "settings.logLevel", "settings.findProcessMode", *switch_defaults):
            x, y = position(terminal, words[key])
            row = terminal.screen.cells[y]
            left, right = card_bounds(terminal.screen, x)
            inset = 2 if key in {"dashboard.language.title", "settings.startPage", "settings.theme", "dashboard.interface.keyHints", "settings.autostart"} else 4
            assert x == left + inset and row[right-2:right] == [" ", " "], key
            if key in switch_defaults:
                check_switch(terminal, words, key, switch_defaults[key], profile)
            else:
                assert any(line[right-4] == "▾" for line in terminal.screen.cells[y:y+2]), "misaligned dropdown: " + key

        select_tab("resources")
        terminal.wait(words["settings.geodataLoader"])
        preview.capture(terminal, output, "settings-resources", args)
        click(terminal, check_switch(terminal, words, "settings.geoAutoUpdate", False, profile))
        dismiss_toasts(terminal)
        set_number("settings.geoUpdateInterval", "48", words["settings.hours"] % "48")
        open_setting_dropdown(terminal, words, "settings.geodataLoader")
        terminal.click_text(dropdown_option(terminal, words["settings.loaderStandard"]))
        dismiss_toasts(terminal)
        click(terminal, check_switch(terminal, words, "settings.storeFakeIP", False, profile))
        dismiss_toasts(terminal)
        assert words["settings.etagHint"] not in terminal.screen.text()
        label_x, label_y = position(terminal, words["settings.etagSupport"])
        left, end = card_bounds(terminal.screen, label_x)
        check_stable_hover(terminal, label_y, left, end, (label_x, end-1))
        preview.capture(terminal, output, "settings-row-hover", args)
        click(terminal, (label_x, label_y))
        check_switch(terminal, words, "settings.etagSupport", True, profile)
        select_tab("network")

        native = {"en": "English", "zh-Hans": "简体中文"}
        current = dropdown_trigger(terminal, native[language])
        trigger_x, trigger_y = position(terminal, current)
        left, right = card_bounds(terminal.screen, trigger_x)
        check_stable_hover(terminal, trigger_y, left, right, (trigger_x,))
        terminal.click_text(current)
        dropdown_option(terminal, native[language], checked=True)
        terminal.key(b"\x1b")
        terminal.wait_absent("✓")
        terminal.resize(26, 24)
        terminal.settle()
        terminal.wait(current)
        label_x, label_y = position(terminal, words["dashboard.language.title"])
        trigger = position(terminal, current)
        # Two focus cells and one face-padding cell precede the value.
        assert trigger == (label_x + 3, label_y + 1), "wrapped dropdown did not start below its label"
        preview.capture(terminal, output, "settings-wrapped-26x24", args)
        click(terminal, trigger)
        dropdown_option(terminal, native[language], checked=True)
        terminal.key(b"\x1b")
        terminal.wait_absent("✓")
        terminal.key(b"\t")
        terminal.key(b"\r")
        dropdown_option(terminal, words["dashboard.page.overview"], checked=True)
        terminal.key(b"\x1b")
        terminal.wait_absent("✓")
        terminal.key(b"\t")
        terminal.settle()
        wrapped = position(terminal, switch_track(True))
        label = position(terminal, words["dashboard.interface.keyHints"].split()[0])
        assert wrapped[1] > label[1] and wrapped[0] == label[0] + 2, "switch did not wrap at the label inset"
        if profile == "no-color":
            assert terminal.screen.cells[label[1]][label[0]-2:label[0]] == ["›", " "]
            assert terminal.screen.cells[wrapped[1]][label[0]:wrapped[0]] == [" ", " "]
        else:
            assert terminal.screen.cells[wrapped[1]][label[0]:wrapped[0]] == ["›", " "]
        preview.capture(terminal, output, "switch-wrapped-26x24", args)
        click(terminal, wrapped)
        terminal.wait(switch_track(False))
        terminal.key(b"\x14")
        terminal.wait(switch_track(True))
        dismiss_toasts(terminal)
        terminal.resize(160, 45)
        terminal.settle()

        toggle_setting(terminal, words, "settings.ipv6", True, profile)
        toggle_setting(terminal, words, "settings.unifiedDelay", False, profile)
        preview.capture(terminal, output, "mihomo-settings-wide", args)
        toggle_setting(terminal, words, "settings.unifiedDelay", True, profile)

        terminal.click_text(dropdown_trigger(terminal, "info"))
        dropdown_option(terminal, "info", checked=True)
        for level in ("debug", "warning", "error", "silent"):
            dropdown_option(terminal, level)
        preview.capture(terminal, output, "log-level-menu-wide", args)
        terminal.click_text(dropdown_option(terminal, "debug"))
        debug_trigger = dropdown_trigger(terminal, "debug")
        dismiss_toasts(terminal)

        toggle_setting(terminal, words, "settings.tcpConcurrent", False, profile)
        toggle_setting(terminal, words, "settings.tcpKeepAlive", True, profile)

        select_tab("resources")
        click(terminal, check_switch(terminal, words, "settings.etagSupport", True, profile))
        dismiss_toasts(terminal)
        check_switch(terminal, words, "settings.etagSupport", False, profile)
        select_tab("network")

        open_setting_dropdown(terminal, words, "settings.findProcessMode")
        dropdown_option(terminal, words["settings.processAsNeeded"], checked=True)
        dropdown_option(terminal, words["settings.processOff"])
        terminal.click_text(dropdown_option(terminal, words["settings.processAlways"]))
        process_trigger = dropdown_trigger(terminal, words["settings.processAlways"])
        dismiss_toasts(terminal)

        def check_canvas(rgb):
            if profile == "truecolor":
                color = tuple(bytes.fromhex(rgb))
                assert any(cell[1] == color for row in terminal.screen.styles for cell in row), rgb

        light = words["settings.theme.light"]
        dark = words["settings.theme.dark"]
        auto = words["settings.theme.auto"]
        dark_trigger = dropdown_trigger(terminal, dark)
        terminal.click_text(dark_trigger)
        _, checked_y = position(terminal, dropdown_option(terminal, dark, checked=True))
        assert position(terminal, dropdown_option(terminal, light))[1] == checked_y - 1, "Light must precede Dark"
        assert position(terminal, dropdown_option(terminal, auto))[1] == checked_y - 2, "Auto must precede Light"
        preview.capture(terminal, output, "theme-menu-wide", args)
        terminal.key(b"\x1b[A")
        terminal.key(b"\x1b")
        terminal.wait_absent("✓")
        terminal.wait(dark_trigger)

        terminal.key(b"\r")  # Canceling the dropdown returns focus to its trigger.
        dropdown_option(terminal, dark, checked=True)
        terminal.key(b"\x1b[A")
        terminal.key(b"\r")
        light_trigger = dropdown_trigger(terminal, light)
        check_canvas("eef2f5")
        terminal.click_text(light_trigger)
        checked_x, checked_y = position(terminal, dropdown_option(terminal, light, checked=True))
        pending_x, pending_y = position(terminal, dropdown_option(terminal, auto))
        terminal.key(b"\x1b[A")
        terminal.settle()
        dropdown_option(terminal, light, checked=True)
        dropdown_option(terminal, auto)
        assert terminal.screen.cells[pending_y][pending_x-1] == "›", "light theme has no pending choice marker"
        assert terminal.screen.cells[checked_y][checked_x-1] == " ", "saved value retained the pending choice marker"
        mark = len(terminal.raw)
        terminal.key(b"\r")
        terminal.wait(words["settings.themeAuto"] % dark)
        terminal.settle()
        check_canvas("2e3842")
        assert b"\x1b]11;?" in terminal.raw[mark:], "Auto did not query the terminal background"
        terminal.send(b"\x1b]11;rgb:ffff/ffff/ffff\x07")
        terminal.wait(words["settings.themeAuto"] % light)
        check_canvas("eef2f5")
        terminal.key(b"\r")  # Reopen the theme control even when the language also reads Auto.
        dropdown_option(terminal, auto, checked=True)
        terminal.click_text(dropdown_option(terminal, dark))
        terminal.wait(dark_trigger)

        other = "zh-Hans" if language == "en" else "en"
        assert native[other] not in terminal.screen.text(), "closed language dropdown shows both languages"
        assert position(terminal, words["settings.startPage"])[1] == position(terminal, current)[1] + 2, "unexpected text below the language control"
        current_point = position(terminal, current)
        click(terminal, current_point)
        expanded = dropdown_trigger(terminal, native[language], expanded=True)
        assert position(terminal, expanded) == current_point
        assert position(terminal, dropdown_option(terminal, native[language], checked=True))[0] == current_point[0], "option label did not line up with the trigger"
        pending_option = dropdown_option(terminal, native[other])
        pending_x, pending_y = position(terminal, pending_option)
        normal_style = terminal.screen.styles[pending_y][pending_x]
        preview.capture(terminal, output, "language-menu-wide", args)
        move = b"\x1b[B" if language == "en" else b"\x1b[A"
        terminal.key(move)
        terminal.settle()
        dropdown_option(terminal, native[language], checked=True)
        dropdown_option(terminal, native[other])
        if profile == "no-color":
            assert "›" in terminal.screen.cells[pending_y][:pending_x], "pending row lacks a visible cursor"
        else:
            assert terminal.screen.styles[pending_y][pending_x][1] != normal_style[1], "pending row did not highlight"
            assert "›" not in terminal.screen.cells[pending_y], "color dropdown shows a redundant cursor"
        preview.capture(terminal, output, "language-menu-pending", args)
        terminal.key(b"\x1b")
        terminal.wait_absent(native[other])
        preview.capture(terminal, output, "language-focused", args)
        terminal.key(b"\r")
        dropdown_option(terminal, native[language], checked=True)
        terminal.key(move)
        terminal.key(b"\r")
        click(terminal, current_point)  # The pending save disables the trigger.
        terminal.wait(labels(other)["settings.interface"])
        switched = dropdown_trigger(terminal, native[other])
        terminal.settle()
        preview.capture(terminal, output, "language-switched", args)
        terminal.click_text(switched)
        dropdown_option(terminal, native[other], checked=True)
        terminal.click_text(dropdown_option(terminal, native[language]))
        terminal.wait(words["settings.interface"])
        terminal.settle()

        # The explanation is available from the icon and the focused switch,
        # including when the footer itself is hidden.
        x, y = check_switch(terminal, words, "dashboard.interface.keyHints", True, profile)
        label_x, _ = position(terminal, words["dashboard.interface.keyHints"])
        icon_x = terminal.screen.cells[y].index("ⓘ", label_x, x)
        tip_text = words["settings.keyHints.tooltip"][:8]
        assert tip_text not in terminal.screen.text()
        assert position(terminal, words["settings.theme"])[1] == y + 2
        hover(terminal, icon_x, y)
        terminal.wait(tip_text)
        preview.capture(terminal, output, "footer-hints-tooltip", args)
        hover(terminal, label_x, y)
        terminal.wait_absent(tip_text)
        focus(terminal, switch_track(True), words["dashboard.interface.keyHints"], words["navigation.controls.hideHints"])
        click(terminal, (x + 4, y))
        terminal.settle()
        check_switch(terminal, words, "dashboard.interface.keyHints", False, profile)
        preview.capture(terminal, output, "hints-hidden", args)
        terminal.key(b"?")
        terminal.wait(tip_text)
        terminal.key(b"\x1b")
        terminal.wait_absent(tip_text)
        terminal.key(b"\x14")
        terminal.settle()
        check_switch(terminal, words, "dashboard.interface.keyHints", True, profile)

        # Completed preference Toasts can cover the right card's heading.
        # Close them through their real mouse targets before measuring layout.
        dismiss_toasts(terminal)

        select_tab("access")
        for width, height in SIZES:
            terminal.resize(width, height)
            terminal.settle()
            terminal.key(b"\x1b[H")
            terminal.settle()
            terminal.wait(words["settings.interface"])
            sidebar = sidebar_visible(width, height)
            left, right = (22, width - 4) if sidebar else (2, width - 3)
            columns = 2 if right - left + 1 >= 80 else 1
            title_x, title_y = position(terminal, words["settings.interface"])
            assert title_x == left + 2
            headings = "".join(terminal.screen.cells[title_y][left:right+1])
            assert (words["settings.mihomo"] in headings) == (columns == 2)
            tab_names = [words["settings.tab.access"], words["settings.tab.access.compact"]]
            for y, row in enumerate(terminal.screen.cells[title_y:-1], title_y):
                cells = row[left:right+1]
                assert "┌" not in cells and "┐" not in cells, "card decorations in settings body"
                if "─" in cells or "━" in cells:
                    labels_row = "".join(terminal.screen.cells[y-1][left:right+1])
                    assert any(name in labels_row for name in tab_names), "unexpected separator outside the tab strip"
            preview.capture(terminal, output, "settings-%dx%d" % (width, height), args)

            # Scroll down and up in the body. The short view must reveal lower
            # groups; each Tab pass then reveals the exact focused control.
            before = terminal.screen.text()
            for _ in range(8):
                terminal.mouse_event(65, width - 4, height // 2 - 1)
            terminal.settle()
            if columns == 1:
                assert before != terminal.screen.text(), "wheel did not scroll the narrow Settings body"
            preview.capture(terminal, output, "scrolled-%dx%d" % (width, height), args)
            if width == 40:
                focus(terminal, current, words["dashboard.language.title"])
                terminal.key(b"\r")
                dropdown_option(terminal, native[language], checked=True)
                preview.capture(terminal, output, "language-menu-compact", args)
                terminal.key(b"\x1b")
                terminal.wait_absent(native[other])
                focus(terminal, dark_trigger, words["settings.theme"])
                terminal.key(b"\r")
                dropdown_option(terminal, dark, checked=True)
                preview.capture(terminal, output, "theme-menu-compact", args)
                terminal.key(b"\x1b")
                terminal.wait_absent("✓")
                focus(terminal, port_summary, words["settings.proxyPorts"], words["navigation.controls.editPorts"])
                terminal.key(b"\x1b[Z")  # The active tab precedes its pane.
                terminal.key(b"\x1b[C")
                focus(terminal, debug_trigger, words["settings.logLevel"])
                terminal.key(b"\r")
                dropdown_option(terminal, "debug", checked=True)
                preview.capture(terminal, output, "log-level-menu-compact", args)
                terminal.key(b"\x1b")
                terminal.wait_absent("✓")
                terminal.settle()
                focus(terminal, switch_track(False), words["settings.ipv6"])
                terminal.key(b"\r")
                dismiss_toasts(terminal)
                preview.capture(terminal, output, "mihomo-settings-40x16", args)
                focus(terminal, process_trigger, words["settings.findProcessMode"])
                terminal.key(b"\r")
                dropdown_option(terminal, words["settings.processAlways"], checked=True)
                preview.capture(terminal, output, "process-menu-40x16", args)
                terminal.key(b"\x1b")
                terminal.wait_absent("✓")
                focus(terminal, switch_track(True), words["settings.ipv6"])
                terminal.key(b"\x1b[Z")
                terminal.settle()
                terminal.key(b"\x1b[D")
                terminal.wait(port_summary)
            focus(terminal, method, download)
            preview.capture(terminal, output, "tab-download-%dx%d" % (width, height), args)
            if width == 40:
                # Reopening immediately verifies the trigger kept keyboard focus.
                for _ in range(2):
                    terminal.key(b"\r")
                    terminal.wait(words["wizard.method.accelerated"])
                    terminal.key(b"\x1b")
                    terminal.wait_absent(words["wizard.method.accelerated"])
            focus(terminal, port_summary, words["settings.proxyPorts"], words["navigation.controls.editPorts"])
            terminal.key(b"\r")
            terminal.wait(words["access.proxyTitle"])
            terminal.wait("7897")
            preview.capture(terminal, output, "ports-%dx%d" % (width, height), args)
            terminal.key(b"\x1b")
            terminal.wait_absent(words["access.proxyTitle"])
            terminal.settle()
            assert re.search(r"› +" + re.escape(words["settings.proxyPorts"]), terminal.screen.text()), "port return lost its trigger focus"
            for _ in range(8):
                terminal.mouse_event(64, width - 4, height // 2 - 1)
            terminal.key(b"\x1b[H")
            terminal.settle()

        # Logs remains reachable directly from the main navigation.
        terminal.key(b"6")
        terminal.wait("settings-pty readonly log")
        preview.capture(terminal, output, "navigation-open-logs", args)
        terminal.key(b"7")
        terminal.wait(words["settings.interface"])
        terminal.settle()
        preview.capture(terminal, output, "logs-return-settings", args)

        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["language_saves"] == 2 and calls["language"] == language, calls
        assert calls["hint_saves"] == 4 and not calls["hints_hidden"], calls
        assert calls["theme_saves"] == 3 and calls["theme"] == "dark", calls
        assert calls["core_changes"] == [["keep-alive-idle", "57"], ["keep-alive-interval", "9"],
                                         ["geo-auto-update", "on"], ["geo-update-interval", "48"],
                                         ["geodata-loader", "standard"], ["profile.store-fake-ip", "on"],
                                         ["ipv6", "off"], ["unified-delay", "on"],
                                         ["unified-delay", "off"], ["log-level", "debug"],
                                         ["tcp-concurrent", "on"], ["disable-keep-alive", "on"],
                                         ["etag-support", "off"], ["find-process-mode", "always"],
                                         ["ipv6", "on"]], calls
        assert calls["port_reads"] == len(SIZES) + 5, calls  # Includes reopening external control after cancel.
        assert calls["auth_changes"] == [2, 1, 0], calls
        assert calls["log_streams"] == 1, calls
        assert calls["service_changes"] == calls["mode_changes"] == 0 and calls["port_applies"] == 4, calls
        raw = bytes(terminal.raw)
        check_color_profile(raw, profile)
        (output / "pty.raw").write_bytes(raw)
        print("PASS %s/%s: equal-height tabs, proxy review, controller apply, LAN access, numeric values, resource controls, preferences, resize, focus and logs; %s" % (language, profile, json.dumps(calls)), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    scenario = parser.add_mutually_exclusive_group()
    scenario.add_argument("--switches-only", action="store_true", help="Verify pending, failed and confirmed slider actions")
    scenario.add_argument("--keepalive-only", action="store_true", help="Verify the TCP keepalive restart confirmation")
    scenario.add_argument("--download-only", action="store_true", help="Verify and capture download methods, tests and saved selections")
    scenario.add_argument("--tabs-only", action="store_true", help="Verify and capture tab spacing, row spacing, focus and hover")
    scenario.add_argument("--auth-only", action="store_true", help="Verify and capture the proxy authentication editor")
    scenario.add_argument("--bind-only", action="store_true", help="Verify bind address choices, manual fallback and access rule summaries")
    scenario.add_argument("--modals-only", action="store_true", help="Verify and capture all three port and access dialogs")
    parser.add_argument("--binary", type=Path, help="Use an existing TUI test binary (default: build a temporary one)")
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append")
    parser.add_argument("--profile", choices=["truecolor", "256", "no-color"], action="append")
    sys.dont_write_bytecode = True
    import pty_driver as preview
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    preview.configure_fonts(parser, args)
    output = args.output.resolve() / (time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6])
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor", "256", "no-color"):
            exercise(preview, args.binary, output / language / profile, language, profile, args)


if __name__ == "__main__":
    main()
