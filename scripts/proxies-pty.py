#!/usr/bin/env python3
"""Verify Proxies using a real controlling PTY and an explicit Go test fixture.

All backend state is in memory: no network, core installation, managed files,
system services or real proxy traffic are used. Optional PNGs redraw actual
PTY cells and attributes; they are not native terminal-app screenshots.
"""
import argparse
import importlib.util
import json
from pathlib import Path
import re
import sys
import time

from tui_layout import SIDEBAR_MIN_WIDTH, sidebar_visible


MEMBERS = ("AUTO", "HK 01", "HK 02", "JP 01", "SG 01", "US 01", "DIRECT", "REJECT")
MODES = ("rule", "global", "direct")
DISCLOSURE_COLLAPSED = "⌄"
DISCLOSURE_EXPANDED = "⌃"
ENTER_PROXY_GROUP = "→"
LOCATE_CURRENT_ICON = "⌖"
SORT_GROUP_ICONS = {"default": "≡", "delay": "ms", "name": "A-Z"}
TEST_GROUP_ICON = "⚡︎"
MINI_DOT_SPINNER_FRAMES = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
GROUP_ICONS = DISCLOSURE_COLLAPSED + DISCLOSURE_EXPANDED
CARD_INSET = 2
CARD_ICON_WIDTH = 2
GROUP_TRAILING = re.compile(rf"(?P<count>\d+)[ \t]+(?P<icon>[{GROUP_ICONS}])[ \t]*$")
CARD_META = re.compile(r"Shadowsocks|Trojan|VLESS|Hysteria2|VMess|(?:Selector|URLTest|Fallback|LoadBalance|Relay) · |\bDirect\b|\bReject\b")


def wait_until(terminal, predicate, label, timeout=12):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        terminal.read(0.05)
        if not terminal.screen.synchronized and predicate():
            return
        if terminal.closed:
            break
    raise AssertionError(label + "\n" + terminal.screen.text())


def labels(language):
    result = {}
    directory = Path(__file__).resolve().parents[1] / "internal" / "i18n" / "locales"
    for path in directory.glob(language + ".*.json"):
        result.update(json.loads(path.read_text()))
    return result


def control_position(terminal, label):
    # Include wrapped modes in the fixed rows of a narrow terminal.
    for y, row in enumerate(terminal.screen.cells[:8]):
        for x, cell in enumerate(row):
            if cell and "".join(row[x:]).startswith(label):
                return x, y
    raise AssertionError("Missing proxy control: " + label + "\n" + terminal.screen.text())


def proxy_mode_faces(terminal, words):
    labels = [words["dashboard.mode." + mode] for mode in MODES]
    positions = [control_position(terminal, label) for label in labels]
    widths = [cell_offset(terminal.screen.cells[y][x:], len(label))
              for (x, y), label in zip(positions, labels)]
    return [(x - 1, y, width + 1) for (x, y), width in zip(positions, widths)]


def assert_proxy_modes(terminal, words, selected_mode, profile, require_bar=True):
    inks = []
    for mode, (x, y, width) in zip(MODES, proxy_mode_faces(terminal, words)):
        row, styles = terminal.screen.cells[y], terminal.screen.styles[y]
        selected = mode == selected_mode
        if profile == "no-color":
            assert (row[x] in ("*", "+")) == selected, "wrong plain-text mode selection cue"
            continue
        label = styles[x + 1:x + width]
        surrounding = styles[x + width]
        assert all(style[1] == surrounding[1] for style in styles[x:x + width]), "mode tab has a separate background"
        assert all(style[2] == selected for style in label), "only the selected mode tab should be bold"
        assert not styles[x][3] and not surrounding[3], "mode tab underlined its padding"
        below = terminal.screen.cells[y + 1]
        bar = ["━"] * (width - 1)
        if selected and below[x + 1:x + width] == bar:
            assert require_bar, "short terminal used a separate indicator row"
            assert not any(style[3] for style in label), "thick mode bar duplicates a native underline"
            assert below[x] != "━" and below[x + width] != "━", "mode bar extends beyond its title"
            assert all(style[:2] == label[0][:2] for style in terminal.screen.styles[y + 1][x + 1:x + width]), (
                "mode indicator changed the accent or background")
        elif selected:
            assert not require_bar, "selected mode did not draw the thick title indicator"
            assert all(style[3] == 1 for style in label), "compact mode tab lost its native single underline"
        else:
            assert "━" not in below[x + 1:x + width] and not any(style[3] for style in label), (
                "idle mode tab acquired an indicator")
        inks.append(label[0][0])
    if inks:
        selected_ink = inks.pop(MODES.index(selected_mode))
        assert inks[0] == inks[1] != selected_ink, "selected mode lacks a separate accent color"


def proxy_header_positions(terminal, words):
    title = control_position(terminal, words["dashboard.page.proxies"])
    try:
        provider = control_position(terminal, words["providers.title.proxies"])
    except AssertionError:
        provider = control_position(terminal, "≡")
    modes = []
    bottom = max(title[1], provider[1])
    if terminal.screen.columns >= 50:
        modes = [control_position(terminal, words["dashboard.mode." + mode]) for mode in MODES]
        bottom = max(bottom, *(y for _, y in modes))
    return title, modes, provider, bottom


def assert_proxy_header(terminal, words, direct=False):
    rows = terminal.screen.text().splitlines()
    _, modes, provider, bottom = proxy_header_positions(terminal, words)
    header = "\n".join(rows[:bottom + 1])
    title = words["dashboard.page.proxies"]
    assert title in header, "proxy header lost its page title"
    if terminal.screen.columns == 80:
        assert f"lazyClash ▎ {title}" in header, "compact proxy title lost the marker or retained the slash"
    assert words["header.refresh"] not in header and "↻" not in header, "proxy header retained a manual refresh action"
    assert not re.search(r"\b\d+\s+groups\b|\d+\s*个代理组", header), "proxy header retained the group total"
    assert words["proxies.search_placeholder"] not in terminal.screen.text(), "browsing the directory opened search"
    if direct:
        search_hint = words["navigation.proxies.searchKey"]
        assert search_hint not in rows[-1], "Direct mode retained the footer search hint"
    if terminal.screen.columns >= 50:
        assert len({y for _, y in modes + [provider]}) == 1, "mode choices and provider action do not share a header row"
        faces = proxy_mode_faces(terminal, words)
        assert all(x + width + 2 == next_x for (x, _, width), (next_x, _, _) in zip(faces, faces[1:])), (
            "mode tabs lack consistent spacing: %r" % (faces,))
        # The provider label starts three cells into its button.
        x, _, width = faces[-1]
        assert provider[0] - 3 - (x + width) == 4, "mode/provider spacing changed"
        provider_label = words["providers.title.proxies"]
        if not "".join(terminal.screen.cells[provider[1]][provider[0]:]).startswith(provider_label):
            provider_label = "≡"
        provider_width = cell_offset(terminal.screen.cells[provider[1]][provider[0]:], len(provider_label))
        assert terminal.screen.columns - provider[0] - provider_width <= 4, "mode/provider cluster is not right-aligned"


def assert_compact_proxy_body(terminal, words, first_group):
    _, _, _, header_bottom = proxy_header_positions(terminal, words)
    x, first_y, _, _ = group_header(terminal, first_group)
    body = ["".join(row[max(0, x - 2):]).strip()
            for row in terminal.screen.cells[header_bottom + 1:-2]]
    assert "›" not in body, "proxy body retained a standalone focus-arrow row"
    assert not any(prefix in row for row in body for prefix in ("Direct mode:", "Direct 模式：")), "Direct explanation still occupies the proxy body"
    return first_y


def assert_direct_empty(terminal, words):
    assert_proxy_header(terminal, words, direct=True)
    description = words["proxies.direct.description"]
    title, _, _, header_bottom = proxy_header_positions(terminal, words)
    columns, rows = terminal.screen.columns, terminal.screen.rows
    sidebar = sidebar_visible(columns, rows)
    left = title[0] - 2 if sidebar else 2
    right = columns - (3 if sidebar else 2)
    # The content uses the full height below the fixed header and above the
    # one-line key hints. A header divider, when present, is outside that area.
    top = max(3 if rows >= 24 or columns < SIDEBAR_MIN_WIDTH else 2, header_bottom + 1)
    bottom = rows - 1
    for y in range(header_bottom + 1, min(5, bottom)):
        value = "".join(terminal.screen.cells[y][left:right]).strip()
        if value and set(value) == {"━"}:
            top = max(top, y + 1)

    content = []
    state = None
    for y in range(top, bottom):
        row = terminal.screen.cells[y]
        value = "".join(row[left:right]).strip()
        if not value:
            continue
        if columns < 50 and all(words["dashboard.mode." + mode] in value for mode in ("rule", "global", "direct")):
            top = y + 1  # Narrow modes remain outside the centered message area.
            continue
        content.append(value)
        for x in range(left, right):
            cell = row[x]
            if cell and "".join(row[x:]).startswith(description):
                assert state is None, "Direct empty state is duplicated"
                state = (x, y, cell_offset(row[x:], len(description)))
                break
    assert content == [description], "Direct body retained groups, nodes or extra controls: " + repr(content)
    assert state is not None, "Direct empty state is missing\n" + terminal.screen.text()
    state_x, state_y, state_width = state
    horizontal_error = abs(2 * state_x + state_width - left - right) / 2
    vertical_error = abs(2 * state_y + 1 - top - bottom) / 2
    assert horizontal_error <= 1, (
        "Direct message is not horizontally centered: message=%s, body=%s" %
        (state, (left, top, right, bottom)))
    assert vertical_error <= 1, (
        "Direct message is not vertically centered below fixed controls: message=%s, body=%s" %
        (state, (left, top, right, bottom)))
    return {"body": [left, top, right, bottom], "message": list(state),
            "horizontal_error_cells": horizontal_error, "vertical_error_rows": vertical_error}


def chosen(terminal, name):
    return any(re.search(r"▌\s*(?:›\s*)?" + re.escape(name) + r"(?:\s|$)", line)
               for line in terminal.screen.text().splitlines())


def wait_mode(terminal, label):
    def selected():
        x, y = control_position(terminal, label)
        return terminal.screen.cells[y][x - 1] in ("*", "+") or terminal.screen.styles[y][x][2]
    wait_until(terminal, selected, "routing mode was not confirmed: " + label)


def candidate_order(terminal):
    rows = terminal.screen.text().splitlines()
    result = []
    for index, line in enumerate(rows[:-1]):
        if GROUP_TRAILING.search(line) or not CARD_META.search(rows[index + 1]):
            continue
        found = [(line.index(name), name) for name in MEMBERS if name in line]
        result.extend(name for _, name in sorted(found))
    return result


def candidate_position(terminal, name, start_row=0):
    rows = terminal.screen.cells
    for y in range(start_row, len(rows) - 1):
        row = rows[y]
        following = "".join(rows[y + 1])
        if not CARD_META.search(following) or GROUP_TRAILING.search("".join(row)):
            continue
        for x, cell in enumerate(row):
            if cell and "".join(row[x:]).startswith(name):
                return x, y
    raise AssertionError("Candidate is not visible: " + name + "\n" + terminal.screen.text())


def click_cell(terminal, x, y):
    terminal.key(("\x1b[<0;%d;%dM\x1b[<0;%d;%dm" % (x + 1, y + 1, x + 1, y + 1)).encode())


def hover_cell(terminal, x, y):
    terminal.key(("\x1b[<35;%d;%dM" % (x + 1, y + 1)).encode())
    terminal.settle()


def terminal_color(preview, profile, rgb, ansi256):
    return preview.PREVIEW.palette(ansi256) if profile == "256" else tuple(bytes.fromhex(rgb))


def wheel_body(terminal, down=True):
    button = 65 if down else 64
    terminal.key(("\x1b[<%d;%d;%dM" % (button, terminal.screen.columns - 5, terminal.screen.rows // 2)).encode())
    terminal.settle()


def cell_offset(row, text_offset):
    consumed = 0
    for column, cell in enumerate(row):
        if not cell:
            continue
        if consumed >= text_offset:
            return column
        consumed += len(cell)
    return len(row)


def group_header(terminal, name):
    for y, row in enumerate(terminal.screen.cells):
        line = "".join(row)
        match = re.search(r"(?<!\S)" + re.escape(name) + r"(?=[ \t]{2,}|[ \t]›)", line)
        arrow = GROUP_TRAILING.search(line)
        if match and arrow:
            return cell_offset(row, match.start()), y, cell_offset(row, arrow.start("icon")), line
    raise AssertionError("Group header is not visible: " + name + "\n" + terminal.screen.text())


def open_group(terminal, name):
    terminal.settle()
    x, y, _, line = group_header(terminal, name)
    assert not any(icon in terminal.screen.cells[y][:x] for icon in GROUP_ICONS), "group retained a left disclosure arrow"
    if line.rstrip().endswith(DISCLOSURE_COLLAPSED):
        click_cell(terminal, x, y)
        terminal.settle()
    assert group_header(terminal, name)[3].rstrip().endswith(DISCLOSURE_EXPANDED), "group did not open: " + name


def collapse_all(terminal, words):
    # Completed selection notices can cover the toolbar's right-hand action.
    # Close their visible controls before deciding that no action is present.
    for _ in range(8):
        terminal.settle()
        if "×" not in terminal.screen.text():
            break
        terminal.click_text("×")
    else:
        raise AssertionError("selection notices still obstruct the toolbar")
    if words["proxies.collapse_all"] in terminal.screen.text():
        terminal.click_text(words["proxies.collapse_all"])
        terminal.settle()
    assert words["proxies.collapse_all"] not in terminal.screen.text(), "collapse-all action did not clear expansion state"
    assert not any("".join(row).rstrip().endswith(DISCLOSURE_EXPANDED) for row in terminal.screen.cells), "collapse-all left a visible group open"


def browse_group(terminal, words, name):
    collapse_all(terminal, words)
    terminal.key(b"\x1b[H")
    terminal.settle()
    # Move through collapsed headers so the viewport reveals off-screen groups.
    for _ in range(12):
        try:
            group_header(terminal, name)
        except AssertionError:
            terminal.key(b"\x1b[B")
            terminal.settle()
            continue
        open_group(terminal, name)
        return
    raise AssertionError("Group could not be reached: " + name + "\n" + terminal.screen.text())


def group_action_position(terminal, name, label):
    terminal.settle()
    _, y, _, line = group_header(terminal, name)
    offset = line.find(label)
    assert offset >= 0, "group action is absent: " + name + "/" + label
    return cell_offset(terminal.screen.cells[y], offset), y


def group_action(terminal, name, label):
    click_cell(terminal, *group_action_position(terminal, name, label))


def group_has_action(terminal, name, label):
    try:
        return label in group_header(terminal, name)[3]
    except AssertionError:
        return False  # A resize/update can temporarily clear a header mid-frame.


def group_progress(terminal, words, name, total):
    try:
        line = group_header(terminal, name)[3]
    except AssertionError:
        return False
    return re.search(r"(?<!\S)" + re.escape(words["proxies.cancel_test"]) + r"\s+\d+/" + str(total) + r"\b", line)


def wait_group_finished(terminal, words, name):
    # Inspect the first finished frame. Waiting for the bolt alone would also
    # pass if an intermediate summary replaced the action for a few seconds.
    def finished():
        try:
            line = group_header(terminal, name)[3]
        except AssertionError:
            return False
        if words["proxies.cancel_test"] in line:
            return False
        assert TEST_GROUP_ICON in line and not re.search(r"\d+/\d+", line), "finished group did not restore its test action: " + line
        return True

    wait_until(terminal, finished, "group test did not finish: " + name)


def cycle_group_sort(terminal, name, current, next_order):
    group_action(terminal, name, SORT_GROUP_ICONS[current])
    wait_until(terminal, lambda: group_has_action(terminal, name, SORT_GROUP_ICONS[next_order]),
               "%s sort did not advance from %s to %s" % (name, current, next_order))
    terminal.settle()


def assert_header_hover(preview, terminal, name, profile):
    terminal.key(b"\x1b[H")
    terminal.settle()
    x, y, arrow, line = group_header(terminal, name)
    left, right = x - 2, arrow + 2
    trailing = GROUP_TRAILING.search(line)
    assert trailing and y > 0, "header lacks right-aligned count and disclosure"
    cells = terminal.screen.cells[y]
    points = [(left, y - 1), (right - 1, y + 1), (x + len(name) + 2, y), (cell_offset(cells, trailing.start("count")), y)]
    icon_columns = [cell_offset(cells, line.index(label)) for label in
                    (TEST_GROUP_ICON, LOCATE_CURRENT_ICON, SORT_GROUP_ICONS["delay"])]
    points.extend((column, y) for column in icon_columns)
    hover_cell(terminal, 0, 0)
    normal = terminal.screen.styles[y - 1][left][1]
    idle_color = terminal_color(preview, profile, "a9afbc", 249)
    hover_color = terminal_color(preview, profile, "85b3e0", 110)
    if profile != "no-color":
        assert terminal.screen.styles[y][x][0] == hover_color, "expanded title lost its accent"
        assert all(terminal.screen.styles[y][column][0] == idle_color for column in icon_columns), (
            "idle group icons do not use the summary color")
    first_x, first_y = min((candidate_position(terminal, member) for member in MEMBERS), key=lambda p: (p[1], p[0]))
    assert first_y == y + 3, "unexpected distance from the group heading to the first node name"
    if profile == "no-color":
        assert not "".join(terminal.screen.cells[y + 2][left:right]).strip(), "plain header-to-card gap contains text"
    else:
        assert terminal.screen.cells[y + 2][first_x] == "▄", "first card edge does not follow the header"
    # This cell sits outside the card grid, on the same row as its top edge.
    click_cell(terminal, left, y + 2)
    terminal.settle()
    assert group_header(terminal, name)[3].rstrip().endswith(DISCLOSURE_EXPANDED), "clicking the gutter folded the group"
    click_cell(terminal, first_x, y + 1)
    terminal.settle()
    assert group_header(terminal, name)[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "bottom padding did not fold the group"
    open_group(terminal, name)
    assert group_header(terminal, name)[1] == y, "reopening the group moved its heading"
    for hx, hy in points:
        hover_cell(terminal, hx, hy)
        assert group_header(terminal, name)[3].rstrip().endswith(DISCLOSURE_EXPANDED), "hover folded its group"
        if profile == "no-color":
            continue
        hover = terminal.screen.styles[y - 1][left][1]
        assert hover != normal, "header padding did not receive hover background"
        for column in icon_columns:
            expected = hover_color if (column, y) == (hx, hy) else idle_color
            assert terminal.screen.styles[y][column][0] == expected, "hover did not accent only its icon"
        for row in (y - 1, y, y + 1):
            assert all(style[1] == hover for style in terminal.screen.styles[row][left:right]), "header hover has an uneven background"
        assert terminal.screen.styles[y + 2][first_x][1] == normal, "card edge shares header hover"


def group_fields(terminal, name, label, summary, narrow):
    name_x, y, arrow_x, line = group_header(terminal, name)
    trailing = GROUP_TRAILING.search(line)
    assert trailing, "missing member count: " + line
    type_y = y + int(narrow)
    cells = terminal.screen.cells[type_y]
    text = "".join(cells)
    pattern = re.escape(label) + (r"\s+·\s+" if narrow else r"\s+") + re.escape(summary)
    match = re.search(pattern, text)
    assert match, "missing group type and current node for %s: %s" % (name, text)
    type_x = cell_offset(cells, match.start())
    summary_x = cell_offset(cells, match.end() - len(summary))
    count_end = cell_offset(terminal.screen.cells[y], trailing.end("count"))
    assert terminal.screen.styles[y][count_end - 1][1] == terminal.screen.styles[type_y][type_x][1], "count has a separate panel: " + name
    if narrow:
        assert label not in line and type_x == name_x, "narrow type must start on its own line: " + name
    else:
        assert name_x < type_x < summary_x < count_end, "wide fields are out of order: " + name
    return name_x, type_x, summary_x, count_end, arrow_x


def assert_group_types(terminal, words, narrow, profile):
    columns = []
    distributed = words["proxies.distributed"]
    for name, label, summary in (("PROXY", "Selector", "HK 02"), ("Hong Kong", "Fallback", "HK 01"),
                                 ("BALANCE", "LoadBalance", distributed), ("CHAIN", "Relay", distributed),
                                 ("AUTO", "URLTest", "HK 02")):
        name_x, y, arrow, _ = group_header(terminal, name)
        fields = group_fields(terminal, name, label, summary, narrow)
        # In two-line headers the summary immediately follows its variable-width type.
        columns.append(fields[:2] + fields[3:] if narrow else fields)
        left, right = name_x - 2, arrow + 2
        top, bottom = y if narrow else y - 1, y + 2
        normal = terminal.screen.styles[top][left][1]
        # The first column of the group includes its keyboard focus marker.
        before = [row[left:right] for row in terminal.screen.cells[top - 1:bottom + 1]]
        hover_cell(terminal, fields[1], y + int(narrow))
        after = [row[left:right] for row in terminal.screen.cells[top - 1:bottom + 1]]
        assert before == after, "hovering %s changed the visible text or keyboard focus" % label
        if profile != "no-color":
            hover = terminal.screen.styles[top][left][1]
            assert hover != normal, "hovering %s did not highlight its group" % label
            for row in terminal.screen.styles[top:bottom]:
                assert all(style[1] == hover for style in row[left:right]), "incomplete group highlight for " + label
    assert len(set(columns)) == 1, "group columns do not align: " + repr(columns)


def click_candidate(terminal, name):
    terminal.settle()
    x, y = candidate_position(terminal, name)
    click_cell(terminal, x, y)


def card_bounds(terminal, name):
    x, y = candidate_position(terminal, name)
    left = x - CARD_INSET
    columns = set()
    for member in MEMBERS:
        try:
            columns.add(candidate_position(terminal, member)[0])
        except AssertionError:
            pass
    slots = sorted(columns)
    # All calling scenarios show at least two neighbouring slots. Infer their
    # width from the observed grid even in NO_COLOR.
    assert len(slots) >= 2, "cannot measure neighbouring node slots: " + name
    width = min(b - a for a, b in zip(slots, slots[1:])) - 1
    return left, y, left + width


def delay_position(terminal, name, label):
    left, y, right = card_bounds(terminal, name)
    row = terminal.screen.cells[y]
    start, end = left + CARD_INSET, right - CARD_INSET
    if label.isdecimal() or (len(label) == 1 and label in MINI_DOT_SPINNER_FRAMES):
        end -= CARD_ICON_WIDTH - 1
    cells = row[start:end]
    line = "".join(cells)
    assert row[end:right] == [" "] * (right - end) and line.endswith(" " + label), (
        "delay does not end in its expected column: %s %r, expected %r" % (name, row[left:right], label))
    # Map text back to terminal columns, retaining wide glyph continuation cells.
    x = start + cell_offset(cells, len(line) - len(label))
    return x, y, end


def assert_delay_color(terminal, name, label, expected):
    left, y, right = delay_position(terminal, name, label)
    foregrounds = {terminal.screen.styles[y][x][0] for x in range(left, right) if terminal.screen.cells[y][x].strip()}
    assert foregrounds == {expected}, "%s delay %r has colors %r, expected %r" % (name, label, foregrounds, expected)


def wait_delay(terminal, name, expected):
    def ready():
        try:
            delay_position(terminal, name, expected)
        except AssertionError:
            return False  # Incremental redraw can briefly clear a card row.
        return True
    wait_until(terminal, ready, "delay did not become %r for %s" % (expected, name))


def delay_spinner_frame(terminal, name):
    _, y, right = card_bounds(terminal, name)
    frame = terminal.screen.cells[y][right - CARD_INSET - CARD_ICON_WIDTH]
    assert len(frame) == 1 and frame in MINI_DOT_SPINNER_FRAMES, "%s has no MiniDot spinner: %r" % (name, frame)
    delay_position(terminal, name, frame)
    return frame


def wait_delay_spinner(terminal, name, previous=None, *, shared_with=()):
    frame = None

    def ready():
        nonlocal frame
        try:
            frame = delay_spinner_frame(terminal, name)
            return frame != previous and all(delay_spinner_frame(terminal, member) == frame for member in shared_with)
        except AssertionError:
            return False

    names = ", ".join((name, *shared_with))
    wait_until(terminal, ready, "%s did not display the expected MiniDot spinner frame" % names, timeout=3)
    return frame


def click_delay(terminal, name, label):
    terminal.settle()
    x, y, right = delay_position(terminal, name, label)
    click_cell(terminal, (x + right) // 2, y)


def assert_four_columns(terminal):
    positions = [candidate_position(terminal, name) for name in MEMBERS]
    xs = sorted({x for x, _ in positions})
    assert len(xs) == 4, "wide grid did not keep four columns: " + repr(positions)
    return xs


def assert_card_spacing(terminal, profile):
    positions = []
    for name in MEMBERS:
        try:
            positions.append(candidate_position(terminal, name))
        except AssertionError:
            continue  # A short view may clip cards that are not focused.
    ys = sorted({y for _, y in positions})
    spacious = terminal.screen.columns >= SIDEBAR_MIN_WIDTH and terminal.screen.rows > 24
    edges = spacious and profile != "no-color"
    stride = 4 if edges else 2 + int(spacious)
    assert len(ys) >= 2 and all(b - a == stride for a, b in zip(ys, ys[1:])), (
        "unexpected spacing between card rows: " + repr(positions))
    if not spacious:
        _, heading_y, _, _ = group_header(terminal, "PROXY")
        heading_rows = 2 if terminal.screen.columns < SIDEBAR_MIN_WIDTH else 1
        assert ys[0] == heading_y + heading_rows, "compact group retained a blank row before its first card"
    elif not edges:
        first = min(x for x, _ in positions) - 2
        gap_row = terminal.screen.cells[ys[0] - 1]
        assert not "".join(gap_row[first:]).strip(), "group header touches the first card row"
    cells, styles = terminal.screen.cells, terminal.screen.styles
    xs = sorted({x for x, _ in positions})
    if edges:
        card_width = xs[1] - xs[0] - 1
        assert ys[0] == group_header(terminal, "PROXY")[1] + 3, "first card edge does not follow the header"
    else:
        assert not any(c in ("▄", "▀", "▗", "▝") for row in cells[ys[0] - 1:ys[-1] + 3] for c in row[xs[0] - 2:]), (
            "plain or compact cards contain block edges")
    for x, y in positions:
        assert cells[y + 1][x].strip(), "metadata is missing below the node name"
        if profile != "no-color":
            card = styles[y][x][1]
            assert styles[y + 1][x][1] == card, "metadata and name do not share the card background"
            left = x - 2
            if edges:
                page = styles[y][left - 1][1]
                assert card != page, "card has the same background as its gutter"
                selected = cells[y][left] == "▌"
                for c in range(left + int(selected), left + card_width):
                    assert cells[y - 1][c] == "▄" and styles[y - 1][c][:2] == (card, page), "top edge has a seam"
                    assert cells[y + 2][c] == "▀" and styles[y + 2][c][:2] == (card, page), "bottom half-cell does not mirror the top edge"
                if selected:
                    ink, accent = styles[y][left][:2]
                    assert ink == page and accent != ink, "selected rail fills more than the right half cell"
                    assert cells[y + 1][left] == "▌" and styles[y + 1][left][:2] == (page, accent), "rail changes between the two text rows"
                    for row, cap in ((y - 1, "▗"), (y + 2, "▝")):
                        assert cells[row][left] == cap and styles[row][left][:2] == (accent, page), "rail and face differ in height"
            elif cells[y][left] == "▌":
                assert styles[y][left][1] == card and styles[y][left][0] != card, "compact rail lost its half-cell marker"
    return len(xs)


def enter_reference(terminal, name):
    terminal.settle()
    x, y = candidate_position(terminal, name)
    row = terminal.screen.cells[y + 1]
    assert ENTER_PROXY_GROUP in row[x:], "reference arrow is not visible: " + name + "\n" + terminal.screen.text()
    click_cell(terminal, row.index(ENTER_PROXY_GROUP, x), y + 1)
    terminal.settle()


def fixture_terminal(preview, binary, report, language, profile, width=160, height=45, extra_environment=None):
    environment = {"LAZYCLASH_PROXIES_PTY_REPORT": str(report),
                   "LAZYCLASH_PROXIES_PTY_LANGUAGE": language}
    environment.update(extra_environment or {})
    wrapper = preview.WRAPPER.replace("os.execv(sys.argv[5], sys.argv[5:])",
        "os.environ.update(" + repr(environment) + "); os.execv(sys.argv[5], sys.argv[5:])")
    terminal = preview.SMOKE.Terminal([sys.executable, "-c", wrapper, str(width), str(height), profile,
        language, str(binary.resolve()), "-test.run=^TestProxiesPTYFixture$", "-test.count=1"])
    terminal.screen = preview.StyledScreen(width, height)
    return terminal


def exercise(preview, binary, output, language, profile, args):
    output.mkdir(parents=True, exist_ok=True)
    report = output / "calls.json"
    words = labels(language)
    terminal = fixture_terminal(preview, binary, report, language, profile)
    try:
        terminal.wait("PTY example")
        terminal.key(b"2")
        terminal.wait("PROXY")
        terminal.settle()
        assert_proxy_header(terminal, words)
        first_group_y = assert_compact_proxy_body(terminal, words, "PROXY")
        # The old page refresh shortcuts must neither read state nor fall
        # through to the global service-restart shortcut. Model tests count
        # backend calls; the real terminal must also retain the current view.
        before = terminal.screen.text()
        terminal.key(b"rg\x12")
        terminal.settle()
        assert terminal.screen.text() == before, "removed refresh shortcuts changed the proxy page"
        # Clicking expands candidates without moving the heading.
        assert_group_types(terminal, words, narrow=False, profile=profile)
        preview.capture(terminal, output, "group-type-hover-160x45", args)
        hover_cell(terminal, 0, 0)
        name_x, type_x, summary_x, _, _ = group_fields(terminal, "Hong Kong", "Fallback", "HK 01", False)
        assert type_x - name_x - len("Hong Kong") > 2, "the longest group name crowds the type column"
        assert summary_x - type_x - len("LoadBalance") > 2, "the longest group type crowds the current node"
        preview.capture(terminal, output, "directory-wide-160x45", args)
        terminal.resize(80, 32)
        terminal.settle()
        assert_group_types(terminal, words, narrow=True, profile=profile)
        preview.capture(terminal, output, "group-type-hover-80x32", args)
        hover_cell(terminal, 0, 0)
        name_x, first_y, _, _ = group_header(terminal, "PROXY")
        assert group_header(terminal, "AUTO")[1] == first_y + 3, "tall narrow headers need a row between groups"
        gap_y = first_y + 2
        assert not "".join(terminal.screen.cells[gap_y]).strip(), "narrow group separator contains text"
        click_cell(terminal, name_x, gap_y)
        terminal.settle()
        assert group_header(terminal, "PROXY")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "clicking the gap expanded the previous group"
        assert group_header(terminal, "AUTO")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "clicking the gap expanded the next group"
        preview.capture(terminal, output, "directory-narrow-80x32", args)
        terminal.resize(80, 20)
        terminal.settle()
        group_fields(terminal, "PROXY", "Selector", "HK 02", True)
        assert group_header(terminal, "AUTO")[1] == group_header(terminal, "PROXY")[1] + 2, "short narrow headers need consecutive two-line groups"
        preview.capture(terminal, output, "directory-short-80x20", args)
        terminal.resize(160, 45)
        terminal.settle()
        closed_fields = group_fields(terminal, "PROXY", "Selector", "HK 02", False)
        sort_slot = group_action_position(terminal, "PROXY", SORT_GROUP_ICONS["default"])
        cycle_group_sort(terminal, "AUTO", "default", "name")
        assert group_header(terminal, "AUTO")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "clicking sort expanded the folded group"
        group_action(terminal, "EMPTY", SORT_GROUP_ICONS["default"])
        terminal.settle()
        empty_heading = group_header(terminal, "EMPTY")[3]
        assert SORT_GROUP_ICONS["default"] in empty_heading and empty_heading.rstrip().endswith(DISCLOSURE_COLLAPSED), (
            "disabled sort changed the empty group")
        open_group(terminal, "PROXY")
        terminal.wait("Shadowsocks")
        terminal.wait("Hysteria2")
        terminal.wait("UDP")
        _, group_y, _, heading = group_header(terminal, "PROXY")
        assert group_y == first_group_y and re.search(r"›\s*PROXY\b", heading), "expanding PROXY moved its heading or focus"
        assert candidate_position(terminal, "HK 01")[1] > group_y, "members are not below their heading"
        assert words["proxies.search_group"] % "PROXY" not in terminal.screen.text(), "visible heading has a duplicate group label"
        title, _, _, _ = proxy_header_positions(terminal, words)
        assert words["proxies.collapse_all"] in "".join(terminal.screen.cells[title[1]]), "collapse all is not on the title row"
        assert SORT_GROUP_ICONS["default"] in heading and words["proxies.sort.default"] not in heading, "expanded group does not use an icon-only sort action"
        assert group_action_position(terminal, "PROXY", SORT_GROUP_ICONS["default"]) == sort_slot, "expanding moved the sort icon"
        assert group_fields(terminal, "PROXY", "Selector", "HK 02", False) == closed_fields, "expansion moved the group columns"
        ref_x, ref_y = candidate_position(terminal, "AUTO")
        _, _, ref_right = card_bounds(terminal, "AUTO")
        row = terminal.screen.cells[ref_y + 1]
        link_x = ref_right - CARD_INSET - CARD_ICON_WIDTH
        assert "".join(row[ref_x:link_x]).rstrip() == "URLTest · HK 02", "reference metadata lost its left alignment or target group type"
        assert row[link_x - 1:ref_right] == [" ", ENTER_PROXY_GROUP] + [" "] * (ref_right - link_x - 1), (
            "reference arrow is missing its separator or right inset")
        node_left, node_y, node_right = card_bounds(terminal, "HK 01")
        assert ENTER_PROXY_GROUP not in terminal.screen.cells[node_y + 1][node_left:node_right], "ordinary node has a group arrow"
        if profile != "no-color":
            summary = terminal_color(preview, profile, "a9afbc", 249)
            assert terminal.screen.styles[ref_y + 1][link_x][0] == summary, "idle reference arrow does not use the summary color"
        assert not re.search(r"\d+–\d+ / 8", terminal.screen.text()), "all members fit, but the page shows a visible range"
        assert "0/0" not in terminal.screen.text(), "idle measurement progress is visible"
        preview.capture(terminal, output, "groups-wide", args)

        # Traverse the four-column grid and return to the first row.
        terminal.key(b"\x1b[B")  # AUTO is the first card below the heading.
        terminal.key(b"\x1b[B")  # SG 01, below AUTO.
        terminal.key(b"\x1b[C")  # US 01, to its right.
        terminal.key(b"\x1b[A")  # HK 01, above US 01.
        terminal.settle()
        assert any(re.search(r"›\s*(?:✓\s*)?HK 01", line) for line in terminal.screen.text().splitlines()), "keyboard could not reach the right candidate column"
        # Selection goes through the asynchronous backend and snapshot readback.
        terminal.key(b"\r")
        wait_until(terminal, lambda: chosen(terminal, "HK 01"), "manual choice was not confirmed")
        terminal.settle()
        # Both outer rows select their own card, including the colored edges.
        edge_rows = int(profile != "no-color")
        x, y = candidate_position(terminal, "HK 02")
        click_cell(terminal, x - 2, y - edge_rows)
        wait_until(terminal, lambda: chosen(terminal, "HK 02"), "top edge did not select its card")
        terminal.settle()
        _, y, right = card_bounds(terminal, "HK 01")
        click_cell(terminal, right - 1, y + 1 + edge_rows)
        wait_until(terminal, lambda: chosen(terminal, "HK 01"), "bottom edge did not select its card")
        terminal.settle()
        x, y = candidate_position(terminal, "HK 01")
        rail = x - 2
        bottom = y + 1 + edge_rows
        expected_rail = "▗▌▌▝" if edge_rows else "▌▌"
        assert "".join(terminal.screen.cells[row][rail] for row in range(y - edge_rows, bottom + 1)) == expected_rail, "incorrect selection rail"
        assert terminal.screen.cells[bottom + 1][rail] != "▌", "selection rail extends below the card"
        if profile != "no-color":
            other_x, other_y = candidate_position(terminal, "JP 01")
            assert terminal.screen.styles[y][x][1] == terminal_color(preview, profile, "3d546b", 24), "selected surface lost its blue tint"
            assert terminal.screen.styles[y][rail][1] == terminal_color(preview, profile, "85b3e0", 110), "selection rail lost its accent"
            assert terminal.screen.styles[other_y][other_x][1] == terminal_color(preview, profile, "29323a", 235), "normal node lost its card background"
            assert terminal.screen.styles[y + 1][x][0] == terminal_color(preview, profile, "cfd5df", 188), "selected metadata lost its contrast"
            hover_cell(terminal, other_x, other_y)
            assert terminal.screen.styles[other_y][other_x][1] == terminal_color(preview, profile, "3a424a", 237), "hovered surface did not brighten"
            assert terminal.screen.styles[other_y + 1][other_x][0] == terminal_color(preview, profile, "cfd5df", 188), "hovered metadata lost its contrast"
            hover_cell(terminal, 0, 0)
        preview.capture(terminal, output, "selected", args)
        before = terminal.screen.text()
        terminal.key(b"io")
        terminal.settle()
        assert terminal.screen.text() == before, "an inactive shortcut changed the manually selected node's view"

        # The reference's independent action browses without selecting it.
        terminal.key(b"\x1b[H")
        enter_reference(terminal, "AUTO")
        terminal.wait("URLTest")
        terminal.settle()
        assert not any(re.search(r"(?<!\S)PROXY\s{2,}", line) and GROUP_TRAILING.search(line)
                       for line in terminal.screen.text().splitlines()), "reference view still renders the parent directory"
        auto_row = group_header(terminal, "AUTO")[1]
        jp_x, jp_y = candidate_position(terminal, "JP 01", auto_row + 1)
        click_cell(terminal, jp_x, jp_y)
        terminal.settle()
        assert candidate_position(terminal, "JP 01", auto_row + 1) == (jp_x, jp_y), "automatic member click left its group"
        assert re.search(r"›\s*JP 01", "".join(terminal.screen.cells[jp_y])), "automatic member click did not focus the node"
        assert chosen(terminal, "HK 02"), "automatic member click changed the core's current node"
        footer = "".join(terminal.screen.cells[-1])
        assert not any(hint in footer for hint in ("Enter Details", "i Details", "Enter 详情", "i 详情")), "footer retained a node detail shortcut"
        before = terminal.screen.text()
        terminal.key(b"\r")
        terminal.settle()
        assert terminal.screen.text() == before, "Enter left the automatic group's member list"
        terminal.key(b"i")
        terminal.settle()
        assert terminal.screen.text() == before, "retired detail shortcut changed the automatic group's view"
        preview.capture(terminal, output, "automatic-member-list", args)
        terminal.key(b"\x1b")
        terminal.wait("Hysteria2")
        wait_until(terminal, lambda: chosen(terminal, "HK 01"), "reference return lost parent choice")

        # Browsing a reference returns to the source group's expanded cards.
        browse_group(terminal, words, "ChatGPT")
        terminal.key(b"\x1b[B")
        terminal.wait(words["navigation.proxies.openKey"])
        terminal.key(b"o")
        terminal.wait("Hysteria2")
        terminal.settle()
        x, y, _, _ = group_header(terminal, "PROXY")
        click_cell(terminal, x, y)
        terminal.wait("ChatGPT")
        terminal.settle()
        assert group_header(terminal, "ChatGPT")[3].rstrip().endswith(DISCLOSURE_EXPANDED), "reference return lost the source group's expansion"
        preview.capture(terminal, output, "group-reference-return", args)
        collapse_all(terminal, words)
        terminal.key(b"\x1b[H")
        terminal.key(b"o")
        terminal.wait("Hysteria2")

        # Each input cycles immediately, and measurements keep the resulting order.
        sort_x, sort_y = group_action_position(terminal, "PROXY", SORT_GROUP_ICONS["default"])
        default_tip = words["proxies.sort.tooltip"] % words["proxies.sort.default"]
        locate_tip = words["proxies.locate.tooltip"]
        test_tip = words["proxies.test.tooltip"]
        terminal.key(b"\t")
        terminal.wait(test_tip)
        terminal.key(b"\t")
        terminal.wait(locate_tip)
        terminal.key(b"\t")
        terminal.wait(default_tip)
        assert terminal.screen.cells[sort_y][sort_x - 2] == "›", "Tab did not focus the sort button"
        terminal.key(b"\x1b[Z")
        terminal.wait(locate_tip)
        terminal.key(b"\x1b[Z")
        terminal.wait(test_tip)
        terminal.key(b"\t\t")
        terminal.wait(default_tip)
        preview.capture(terminal, output, "group-sort-focus", args)
        terminal.key(b"\r")
        wait_until(terminal, lambda: group_has_action(terminal, "PROXY", SORT_GROUP_ICONS["name"]), "Enter did not sort by name")
        terminal.settle()
        assert candidate_order(terminal) == sorted(MEMBERS), "name sorting did not reorder the cards"
        assert group_action_position(terminal, "PROXY", SORT_GROUP_ICONS["name"]) == (sort_x - 1, sort_y), (
            "the name-sort label is not centered in its slot")
        terminal.key(b"\x1b[H")
        terminal.key(b"\x1b[B")
        terminal.key(b"s")
        wait_until(terminal, lambda: group_has_action(terminal, "PROXY", SORT_GROUP_ICONS["delay"]), "s did not sort by delay")
        terminal.settle()
        focus_x, focus_y = candidate_position(terminal, "AUTO")
        assert terminal.screen.cells[focus_y][focus_x - 1] == "›", "s moved focus off the member"
        cycle_group_sort(terminal, "PROXY", "delay", "default")
        assert candidate_order(terminal) == list(MEMBERS), "cycling past delay did not restore the core order"
        cycle_group_sort(terminal, "PROXY", "default", "name")
        assert candidate_order(terminal) == sorted(MEMBERS), "click did not sort by name"
        cycle_group_sort(terminal, "PROXY", "name", "delay")
        assert group_action_position(terminal, "PROXY", SORT_GROUP_ICONS["delay"]) == (sort_x, sort_y), "sorting moved the button"
        hover_cell(terminal, sort_x, sort_y)
        terminal.wait(words["proxies.sort.tooltip"] % words["proxies.sort.delay"])
        preview.capture(terminal, output, "group-sort-hover", args)
        terminal.key(b"\x1b[H")
        hover_cell(terminal, 0, 0)
        terminal.settle()
        before = candidate_order(terminal)
        assert before == ["HK 02", "HK 01", "JP 01", "AUTO", "SG 01", "US 01", "DIRECT", "REJECT"], (
            "delay sorting did not reorder the measured nodes: " + repr(before))
        header_row = group_header(terminal, "PROXY")[1]
        first_card = candidate_position(terminal, before[0])
        tip = words["proxies.test.tooltip"]
        _, y, _, line = group_header(terminal, "PROXY")
        bolt_x = cell_offset(terminal.screen.cells[y], line.index(TEST_GROUP_ICON))
        hover_cell(terminal, bolt_x, y)
        terminal.wait(tip)
        preview.capture(terminal, output, "group-test-tooltip", args)
        click_cell(terminal, bolt_x, y)
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7), "missing inline group progress")
        assert tip not in terminal.screen.text(), "starting a group test kept its tooltip open"
        assert group_header(terminal, "PROXY")[1] == header_row and candidate_position(terminal, before[0]) == first_card, "starting a measurement shifted its heading or cards"
        terminal.key(b"T")
        wait_until(terminal, lambda: not group_progress(terminal, words, "PROXY", 7), "measurement did not cancel")
        end = time.monotonic() + 0.25
        while time.monotonic() < end:
            terminal.read(0.05)
        assert not re.search(r"(?<!\S)777(?!\S)", terminal.screen.text()), "canceled result reached current view"
        preview.capture(terminal, output, "measurement-canceled", args)
        terminal.key(b"\x1b[H\x1b[B")  # Focus the first member before starting its group.
        terminal.key(b"T")
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7), "missing inline progress after retry")
        first_frame = wait_delay_spinner(terminal, "HK 01", shared_with=("HK 02", "DIRECT"))
        frame = wait_delay_spinner(terminal, "HK 01", previous=first_frame, shared_with=("HK 02", "DIRECT"))
        if profile != "no-color":
            assert_delay_color(terminal, "HK 01", frame, terminal_color(preview, profile, "b8cfec", 153))
            assert_delay_color(terminal, "HK 02", frame, terminal_color(preview, profile, "b8cfec", 153))
            assert_delay_color(terminal, "DIRECT", frame, terminal_color(preview, profile, "a9afbc", 249))
        preview.capture(terminal, output, "measurement-running", args)
        wait_group_finished(terminal, words, "PROXY")
        wait_delay(terminal, "US 01", "211")
        terminal.wait(words["proxies.timeout"])
        wait_delay(terminal, "DIRECT", "23")
        terminal.settle()
        after = candidate_order(terminal)
        assert after == before, "measurement silently reordered candidates: %r -> %r" % (before, after)
        assert not re.search(r"(?<!\S)777(?!\S)", terminal.screen.text()), "late canceled value leaked into completed result"
        if profile != "no-color":
            soft_red = terminal_color(preview, profile, "f28d92", 210)
            assert_delay_color(terminal, "HK 01", "45", terminal_color(preview, profile, "b8dfb3", 157))
            assert_delay_color(terminal, "US 01", "211", terminal_color(preview, profile, "f9ae58", 215))
            assert_delay_color(terminal, "SG 01", words["proxies.timeout"], soft_red)
            assert_delay_color(terminal, "AUTO", words["proxies.test_failed"], soft_red)
        preview.capture(terminal, output, "measurement-complete", args)
        summary_title, counts = (words["proxies.test.summary"] % ("PROXY", 5, 1, 1)).splitlines()
        assert summary_title not in terminal.screen.text(), "group summary appeared before opening notifications"
        assert words["proxies.test.no_latency"] % "PROXY" not in terminal.screen.text(), "mixed group results produced a failure notice"
        terminal.key(b"\x0e")  # Ctrl+N opens the notification list.
        title = words["notification.listTitle"]
        terminal.wait(title)
        terminal.settle()
        _, y = control_position(terminal, summary_title)
        assert counts in "".join(terminal.screen.cells[y + 1]), "missing counts below the group test title: " + terminal.screen.text()
        preview.capture(terminal, output, "measurement-notifications", args)
        terminal.key(b"\x1b")
        terminal.wait_absent(title)
        assert group_has_action(terminal, "PROXY", TEST_GROUP_ICON) and candidate_order(terminal) == before, "closing notifications lost the tested group or its order"
        if profile != "no-color":
            hover_cell(terminal, *candidate_position(terminal, "SG 01"))
            assert_delay_color(terminal, "SG 01", words["proxies.timeout"], terminal_color(preview, profile, "f8b5b8", 224))
            hover_cell(terminal, 0, 0)
        assert_header_hover(preview, terminal, "PROXY", profile)
        preview.capture(terminal, output, "group-header-hover", args)
        terminal.key(b"\x1b[<35;1;1M")

        # Keep a node focused across terminal geometry changes. Each frame is
        # captured from the PTY after redraw rather than directly from Model.View.
        click_candidate(terminal, "HK 01")
        for width, height, columns in [(160, 45, 4), (150, 48, 4), (200, 40, 4), (240, 40, 4),
                                       (120, 32, 3), (96, 40, 3), (80, 24, 2), (60, 20, 1),
                                       (40, 16, 1), (120, 18, 3)]:
            terminal.resize(width, height)
            terminal.settle()
            terminal.wait("HK 01")
            wait_until(terminal, lambda: re.search(r"\bHK 01 +45\b", terminal.screen.text()),
                       "HK 01 lost its latency after resizing")
            assert_proxy_header(terminal, words)
            observed = assert_card_spacing(terminal, profile)
            assert observed == columns, "%dx%d grid shows %d columns, expected %d" % (width, height, observed, columns)
            if width == 200:
                click_candidate(terminal, "HK 01")
                terminal.key(b"\x1b[C")  # HK 01 -> JP 01 -> AUTO, the fourth slot.
                terminal.key(b"\x1b[C")
                terminal.settle()
                assert any(re.search(r"›\s*AUTO", line) for line in terminal.screen.text().splitlines()), "horizontal navigation missed the fourth card"
                terminal.key(b"\x1b[D")
                terminal.key(b"\x1b[D")
                terminal.settle()
                assert any(re.search(r"›\s*HK 01", line) for line in terminal.screen.text().splitlines()), "horizontal navigation did not return from the fourth card"
            preview.capture(terminal, output, "selected-%dx%d" % (width, height), args)

        # Short groups retain the same slots and card widths as a full grid.
        terminal.resize(240, 40)
        terminal.key(b"\x1b[H")
        terminal.key(b"o")
        terminal.settle()
        slots = assert_four_columns(terminal)
        left, _, right = card_bounds(terminal, "HK 01")
        card_width = right - left
        browse_group(terminal, words, "Hong Kong")
        terminal.wait("Trojan")
        terminal.settle()
        assert sorted(candidate_position(terminal, name)[0] for name in ("HK 01", "HK 02")) == slots[:2], "two-member group stretched its cards"
        assert not re.search(r"1–2 / 2", terminal.screen.text()), "fully visible short group retained a range"
        left, _, right = card_bounds(terminal, "HK 01")
        assert right - left == card_width, "short-group card width changed"
        preview.capture(terminal, output, "two-members-240x40", args)
        collapse_all(terminal, words)
        terminal.key(b"\x1b[H")
        terminal.key(b"o")
        terminal.resize(40, 16)
        terminal.settle()
        terminal.key(b"\x1b[6~")  # Continue scrolling within one group, no page switch.
        terminal.settle()
        range_pattern = re.escape(words["proxies.range.group"]).replace("%s", r"\d+–\d+ / 8")
        assert re.search(range_pattern, terminal.screen.text()), "scrolled group lost its member range"
        preview.capture(terminal, output, "continuous-scroll-range", args)
        terminal.resize(160, 45)
        terminal.settle()

        # Group strategies are not drawn as one manually chosen server.
        browse_group(terminal, words, "BALANCE")
        terminal.wait(words["proxies.distributed"])
        preview.capture(terminal, output, "load-balance", args)
        browse_group(terminal, words, "EMPTY")
        terminal.wait(words["proxies.empty_group"])
        preview.capture(terminal, output, "empty-group", args)
        # Direct hides the list without erasing its expansion, sort or choice.
        # Keep the original three mode writes by checking Direct before Global.
        browse_group(terminal, words, "PROXY")
        terminal.wait("Hysteria2")
        terminal.settle()
        order_before_direct = candidate_order(terminal)
        assert len(order_before_direct) == 8, "Direct restoration fixture lost its initial candidates"
        terminal.click_text(words["dashboard.mode.direct"])
        wait_mode(terminal, words["dashboard.mode.direct"])
        terminal.wait(words["proxies.direct.description"])
        terminal.settle()
        assert_direct_empty(terminal, words)
        terminal.key(b"stTi")
        terminal.settle()
        metrics = assert_direct_empty(terminal, words)
        (output / "direct-mode-centering.json").write_text(json.dumps(metrics, indent=2) + "\n")
        preview.capture(terminal, output, "direct-mode", args)
        terminal.resize(40, 16)
        terminal.settle()
        terminal.wait(words["proxies.direct.description"])
        metrics = assert_direct_empty(terminal, words)
        (output / "direct-mode-40x16-centering.json").write_text(json.dumps(metrics, indent=2) + "\n")
        preview.capture(terminal, output, "direct-mode-40x16", args)
        terminal.resize(160, 45)
        terminal.settle()
        terminal.click_text(words["dashboard.mode.rule"])
        wait_mode(terminal, words["dashboard.mode.rule"])
        terminal.wait("Hysteria2")
        terminal.settle()
        assert group_header(terminal, "PROXY")[3].rstrip().endswith(DISCLOSURE_EXPANDED), "Direct return lost the expanded group"
        assert candidate_order(terminal) == order_before_direct, "Direct return lost the candidate order"
        assert chosen(terminal, "HK 01"), "Direct return lost the selected node"
        assert group_has_action(terminal, "PROXY", SORT_GROUP_ICONS["delay"]), "Direct return lost the delay sort"
        preview.capture(terminal, output, "direct-return-expanded", args)
        collapse_all(terminal, words)
        assert assert_compact_proxy_body(terminal, words, "PROXY") == first_group_y, "returning to Rule moved the first group row"

        # All three nodes finish without a latency. The notice closes on its
        # own, while the ordinary summary remains available in the panel.
        group_action(terminal, "Japan", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "Japan", 3), "Japan group test did not start")
        warning = words["proxies.test.no_latency"] % "Japan"
        terminal.wait(warning)
        terminal.settle()
        _, y = control_position(terminal, warning)
        issues = " · ".join((words["proxies.test.timeouts"] % 2, words["proxies.test.failures"] % 1))
        assert issues in "".join(terminal.screen.cells[y + 1]), "all-failed notice omitted the breakdown"
        assert group_has_action(terminal, "Japan", TEST_GROUP_ICON), "notice displaced the group's retry action"
        preview.capture(terminal, output, "measurement-no-latency", args)
        terminal.wait_absent(warning)
        terminal.key(b"\x0e")
        summary_title, counts = (words["proxies.test.summary"] % ("Japan", 0, 2, 1)).splitlines()
        terminal.wait(summary_title)
        terminal.settle()
        _, y = control_position(terminal, summary_title)
        assert counts in "".join(terminal.screen.cells[y + 1]), "expired notice lost its complete summary"
        preview.capture(terminal, output, "measurement-no-latency-history", args)
        terminal.key(b"\x1b")
        terminal.wait_absent(words["notification.listTitle"])

        # Global exposes GLOBAL and allows following its references.
        terminal.click_text(words["dashboard.mode.global"])
        wait_mode(terminal, words["dashboard.mode.global"])
        terminal.wait("GLOBAL")
        terminal.settle()
        assert_proxy_header(terminal, words)
        assert assert_compact_proxy_body(terminal, words, "GLOBAL") == first_group_y, "Global moved the first group row"
        terminal.click_text("GLOBAL")
        terminal.key(b"\x1b[B")
        terminal.key(b"o")
        terminal.wait("Hysteria2")
        terminal.key(b"\x1b")
        terminal.wait("GLOBAL")
        preview.capture(terminal, output, "global-reference-return", args)
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["selections"] == 3 and calls["selected"]["PROXY"] == "HK 01", calls
        assert calls["modes"] == 3, calls
        assert calls["canceled"] > 0 and calls["tests"] > calls["canceled"], calls
        assert 1 <= calls["max_tests"] <= 4, calls
        raw = bytes(terminal.raw)
        assert not preview.OSC_SET.search(raw), "application changed terminal palette"
        if profile == "no-color":
            assert not any(value not in (b"", b"0") for value in preview.SGR.findall(raw)), "NO_COLOR emitted styled text"
        if profile == "256":
            assert not preview.RGB.search(raw), "ANSI256 emitted RGB text"
        (output / "pty.raw").write_bytes(raw)
        print("PASS %s/%s: plain page header, two-row selection, automatic node click/Enter stay in list, retired shortcuts, references, group navigation, sort, cancel/late results, strategies, centered Direct empty state/restoration, resize/four-column cap" % (language, profile), flush=True)
    except Exception:
        (output / "failed.txt").write_text(terminal.screen.text() + "\n")
        (output / "failed.ansi").write_bytes(terminal.raw)
        if args.png:
            preview.png(terminal.screen, output / "failed.png", args.font, args.cjk_font, args.font_size)
        raise
    finally:
        terminal.cleanup()


def exercise_locate_current(preview, binary, output, language, profile, args):
    output.mkdir(parents=True, exist_ok=True)
    report = output / "calls.json"
    words = labels(language)
    tip = words["proxies.locate.tooltip"]
    terminal = fixture_terminal(preview, binary, report, language, profile)

    def current_card(group, member):
        group_y = group_header(terminal, group)[1]
        x, y = candidate_position(terminal, member, group_y + 1)
        assert terminal.screen.cells[y][x - 2:x] == ["▌", "›"], "locate did not focus the current card: " + member

    try:
        terminal.wait("PTY example")
        terminal.key(b"2")
        terminal.wait("PROXY")
        terminal.settle()
        for group in ("BALANCE", "EMPTY"):
            assert LOCATE_CURRENT_ICON not in group_header(terminal, group)[3], "group without a current member can locate: " + group

        x, y = group_action_position(terminal, "PROXY", LOCATE_CURRENT_ICON)
        hover_cell(terminal, x, y)
        terminal.wait(tip)
        preview.capture(terminal, output, "locate-tooltip-160x45", args)
        click_cell(terminal, x, y)
        terminal.settle()
        assert tip not in terminal.screen.text(), "locating kept its tooltip open"
        _, heading_y, _, heading = group_header(terminal, "PROXY")
        assert heading_y == y and heading.rstrip().endswith(DISCLOSURE_EXPANDED), "locating did not open the group in place"
        test_x, locate_x, sort_x = (group_action_position(terminal, "PROXY", label)[0] for label in
                                    (TEST_GROUP_ICON, LOCATE_CURRENT_ICON, SORT_GROUP_ICONS["default"]))
        assert (locate_x - test_x, sort_x - locate_x) == (5, 5), "group actions are out of order or have uneven spacing"
        current_card("PROXY", "AUTO")

        terminal.resize(120, 25)
        terminal.settle()
        heading_y = group_header(terminal, "PROXY")[1]
        for _ in range(3):
            if "AUTO" not in candidate_order(terminal):
                break
            wheel_body(terminal)
        assert "AUTO" not in candidate_order(terminal) and group_header(terminal, "PROXY")[1] == heading_y, "fixture did not scroll under its pinned heading"
        group_action(terminal, "PROXY", LOCATE_CURRENT_ICON)
        terminal.settle()
        current_card("PROXY", "AUTO")
        preview.capture(terminal, output, "located-from-pinned-heading-120x25", args)

        collapse_all(terminal, words)
        terminal.resize(80, 24)
        terminal.key(b"\x1b[H")
        terminal.settle()
        terminal.key(b"\t")
        terminal.wait(words["proxies.test.tooltip"])
        terminal.key(b"\t")
        terminal.wait(tip)
        preview.capture(terminal, output, "locate-tab-focus-80x24", args)
        terminal.key(b"\r")
        terminal.wait(words["proxies.search_group"] % "PROXY")
        terminal.settle()
        current_card("PROXY", "AUTO")
        terminal.key(b"\x1b")
        terminal.key(b"\x1b[B")
        terminal.key(b"f")
        terminal.wait(words["proxies.search_group"] % "AUTO")
        terminal.settle()
        current_card("AUTO", "HK 02")
        terminal.key(b"\x1b[D")  # Move from HK 02 to HK 01 within the automatic group.
        terminal.settle()
        x, y = candidate_position(terminal, "HK 01", group_header(terminal, "AUTO")[1] + 1)
        assert terminal.screen.cells[y][x - 1] == "›", "fixture did not focus a different member"
        terminal.key(b"f")
        terminal.settle()
        current_card("AUTO", "HK 02")
        assert words["navigation.proxies.locateKey"] in terminal.screen.text().splitlines()[-1], "narrow footer omitted the locate shortcut"
        preview.capture(terminal, output, "located-automatic-member-80x24", args)

        terminal.key(b"\x1b")
        terminal.resize(160, 45)
        terminal.key(b"\x1b[H")
        terminal.key(b"/US 01\r")
        terminal.settle()
        assert LOCATE_CURRENT_ICON not in group_header(terminal, "PROXY")[3], "locate is visible with its current member filtered out"
        assert "US 01" in candidate_order(terminal) and "AUTO" not in candidate_order(terminal), "fixture did not filter the current member"
        terminal.key(b"f")
        terminal.settle()
        assert LOCATE_CURRENT_ICON not in group_header(terminal, "PROXY")[3] and "AUTO" not in candidate_order(terminal), "locate cleared the active search"

        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["selections"] == calls["modes"] == calls["tests"] == 0, calls
        assert calls["selected"]["PROXY"] == "AUTO", calls
        print("PASS %s/%s: locate via mouse, pinned heading, Tab and shortcut; narrow hint, hidden when filtered, zero backend writes" % (language, profile), flush=True)
    except Exception:
        preview.capture(terminal, output, "failed", args)
        raise
    finally:
        terminal.cleanup()


def exercise_mode_positions(preview, binary, output, language, profile, args):
    output.mkdir(parents=True, exist_ok=True)
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile)
    sizes = ((160, 45), (53, 20), (40, 16), (20, 16), (40, 10))
    sequence = ("global", "direct", "rule", "direct", "global", "rule")
    geometry = {}
    try:
        terminal.wait("PTY example")
        terminal.key(b"2")
        terminal.wait("PROXY")
        for width, height in sizes:
            terminal.resize(max(40, width), max(16, height))
            terminal.settle()
            open_group(terminal, "PROXY")
            if width < 50:
                terminal.wait(words["proxies.search_group"] % "PROXY")
            terminal.resize(width, height)
            terminal.settle()
            faces = proxy_mode_faces(terminal, words)
            if width == 20:
                assert len({y for _, y, _ in faces}) > 1, "narrow fixture did not wrap its mode tabs"
            geometry["%dx%d" % (width, height)] = dict(zip(MODES, faces))
            require_bar = height >= 12
            assert_proxy_modes(terminal, words, "rule", profile, require_bar)
            if width in (160, 40):
                preview.capture(terminal, output, "rule-%dx%d" % (width, height), args)
            for i, mode in enumerate(sequence):
                x, y, w = faces[MODES.index(mode)]
                if i == 1 and width in (160, 40):
                    terminal.key(b"\t")
                    terminal.settle()
                    assert terminal.screen.cells[y][x] == "›", "Tab did not focus the adjacent mode"
                    assert_proxy_modes(terminal, words, "global", profile, require_bar)
                    terminal.key(b"\r")
                else:
                    # Use the original left and right edges without locating
                    # the control again or dismissing a notification.
                    indicator_row = i >= 3 and require_bar and profile != "no-color"
                    click_cell(terminal, x if i < 3 else x + w - 1, y + int(indicator_row))
                wait_mode(terminal, words["dashboard.mode." + mode])
                terminal.settle()
                observed = proxy_mode_faces(terminal, words)
                assert observed == faces, "mode controls moved at %dx%d after %s: %r -> %r" % (
                    width, height, mode, faces, observed)
                assert terminal.screen.cells[y][x] == ("+" if profile == "no-color" else "›"), (
                    "activated mode lost keyboard focus: " + mode)
                assert_proxy_modes(terminal, words, mode, profile, require_bar)
                if width in (160, 40, 20) and i in (0, 1):
                    preview.capture(terminal, output, "%s-%dx%d" % (mode, width, height), args)
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["mode_writes"] == list(sequence) * len(sizes), calls
        assert calls["selections"] == calls["tests"] == 0, calls
        (output / "faces.json").write_text(json.dumps(geometry, indent=2) + "\n")
        print("PASS %s/%s: %d mode writes using mouse or keyboard, with stable targets and wrapped tabs" %
              (language, profile, len(calls["mode_writes"])), flush=True)
    except Exception:
        (output / "failed.txt").write_text(terminal.screen.text() + "\n")
        (output / "failed.ansi").write_bytes(terminal.raw)
        raise
    finally:
        terminal.cleanup()


def exercise_groups(preview, binary, output, args):
    output.mkdir(parents=True, exist_ok=True)
    language, profile = "zh-Hans", "truecolor"
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile, 200, 50)
    try:
        terminal.wait("PTY example")
        terminal.key(b"2")
        terminal.wait("PROXY")
        terminal.resize(120, 25)
        terminal.settle()
        first_y = group_header(terminal, "PROXY")[1]
        terminal.key(b"\r")
        terminal.settle()
        _, open_y, icon_x, heading = group_header(terminal, "PROXY")
        assert open_y == first_y and heading.rstrip().endswith(DISCLOSURE_EXPANDED), "Enter moved the heading or did not expand it"
        terminal.key(b"o")
        terminal.settle()
        assert group_header(terminal, "PROXY")[3] == heading, "o changed the expanded heading or focus"
        terminal.key(b"\x1b")
        terminal.settle()
        _, closed_y, closed_icon_x, closed_heading = group_header(terminal, "PROXY")
        assert (closed_y, closed_icon_x) == (open_y, icon_x) and closed_heading.rstrip().endswith(DISCLOSURE_COLLAPSED), "Esc did not collapse the root group in place"
        terminal.key(b"o")
        terminal.settle()
        assert group_header(terminal, "PROXY")[3].rstrip().endswith(DISCLOSURE_EXPANDED), "o did not open the root group"
        group_label = words["proxies.search_group"] % "PROXY"
        assert group_label not in terminal.screen.text(), "keyboard expansion displayed a duplicate group label"
        preview.capture(terminal, output, "expanded-in-place-120x25", args)

        wheel_body(terminal)
        _, sticky_y, sticky_icon_x, sticky_heading = group_header(terminal, "PROXY")
        assert (sticky_y, sticky_icon_x) == (open_y, icon_x), "scrolling moved the pinned header"
        assert sticky_heading.endswith(heading[heading.index("PROXY"):]), "the pinned header lost group fields or actions"
        assert candidate_position(terminal, "US 01")[1] > sticky_y, "group members did not scroll below their header"
        assert group_label not in terminal.screen.text(), "the pinned header has a duplicate text label"
        preview.capture(terminal, output, "sticky-scrolled-120x25", args)
        cycle_group_sort(terminal, "PROXY", "default", "name")
        assert group_header(terminal, "PROXY")[1] == sticky_y, "cycling from the pinned sort button moved its heading"
        wheel_body(terminal, down=False)
        assert group_header(terminal, "PROXY")[1] == first_y, "scrolling back did not restore the heading"
        assert group_label not in terminal.screen.text(), "sticky group label remained when the heading returned"

        # The directory still scrolls after this expanded group has passed.
        terminal.key(b"\x1b[F")
        terminal.settle()
        assert group_header(terminal, "EMPTY")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "fixture did not scroll to later groups"
        assert not candidate_order(terminal), "fixture still contains nodes from the first group"
        assert not group_has_action(terminal, "PROXY", DISCLOSURE_EXPANDED), "pinned header remained after the last node"
        collapse_all(terminal, words)
        assert group_header(terminal, "PROXY")[1] == first_y, "collapse all did not restore the original directory row"

        terminal.resize(80, 24)
        terminal.settle()
        group_action(terminal, "PROXY", TEST_GROUP_ICON)
        terminal.wait(group_label)
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7) and "HK 02" in candidate_order(terminal),
                   "starting the group test did not reveal its members and progress")
        assert proxy_header_positions(terminal, words)[3] < group_header(terminal, "PROXY")[1], "narrow group heading is missing from the member view"
        assert words["proxies.collapse_all"] not in terminal.screen.text(), "narrow member view has a collapse-all action"
        preview.capture(terminal, output, "test-opens-members-80x24", args)
        terminal.key(b"\x1b")
        terminal.settle()
        assert group_label not in terminal.screen.text() and group_header(terminal, "PROXY")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "leaving the member view kept its group label or expansion"
        wait_group_finished(terminal, words, "PROXY")
        preview.capture(terminal, output, "test-complete-80x24", args)

        terminal.resize(40, 16)
        terminal.settle()
        open_group(terminal, "PROXY")
        terminal.wait(group_label)
        locate_position = group_action_position(terminal, "PROXY", LOCATE_CURRENT_ICON)
        group_action(terminal, "PROXY", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7),
                   "narrow group did not show its measurement progress")
        assert group_action_position(terminal, "PROXY", LOCATE_CURRENT_ICON) == locate_position, (
            "narrow group measurement moved the locate action")
        preview.capture(terminal, output, "test-keeps-locate-position-40x16", args)
        wait_group_finished(terminal, words, "PROXY")
        terminal.key(b"\x1b")
        terminal.wait_absent(group_label)

        terminal.resize(200, 50)
        terminal.settle()
        open_group(terminal, "PROXY")
        _, auto_y, _, _ = group_header(terminal, "AUTO")
        open_group(terminal, "AUTO")
        assert group_header(terminal, "AUTO")[1] == auto_y, "opening a second group moved its heading"
        assert all(group_header(terminal, name)[3].rstrip().endswith(DISCLOSURE_EXPANDED) for name in ("PROXY", "AUTO")), "opening a second group collapsed the first"
        assert not any(words["proxies.search_group"] % name in terminal.screen.text() for name in ("PROXY", "AUTO")), "visible groups retained a sticky label"
        terminal.resize(120, 13)
        terminal.settle()
        prefix, suffix = (words["proxies.range.expanded"] % (2, "@")).split("@")
        assert re.search(re.escape(prefix) + r"\d+–\d+ / 12" + re.escape(suffix), terminal.screen.text()), "combined range omits its two groups"
        preview.capture(terminal, output, "two-group-member-range", args)
        terminal.resize(200, 50)
        terminal.settle()
        cycle_group_sort(terminal, "AUTO", "default", "name")
        terminal.key(b"\x1b[H")
        terminal.settle()
        cycle_group_sort(terminal, "PROXY", "name", "delay")
        assert group_has_action(terminal, "AUTO", SORT_GROUP_ICONS["name"]), "sorting PROXY changed the order of AUTO"
        hover_cell(terminal, *group_action_position(terminal, "AUTO", SORT_GROUP_ICONS["name"]))
        terminal.wait(words["proxies.sort.tooltip"] % words["proxies.sort.name"])
        preview.capture(terminal, output, "group-sort-name", args)
        hover_cell(terminal, 0, 0)
        preview.capture(terminal, output, "multiple-expanded-independent-sort", args)

        group_action(terminal, "PROXY", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7), "PROXY test did not start")
        group_action(terminal, "AUTO", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "AUTO", 4) and not group_progress(terminal, words, "PROXY", 7), "cross-group testing did not transfer the active round")
        preview.capture(terminal, output, "cross-group-testing", args)
        wait_group_finished(terminal, words, "AUTO")
        terminal.settle()
        assert not re.search(r"(?<!\S)777(?!\S)", terminal.screen.text()), "old group test generation published a late result"

        collapse_all(terminal, words)
        heading_y = group_header(terminal, "PROXY")[1]
        group_action(terminal, "PROXY", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "PROXY", 7) and "US 01" in candidate_order(terminal),
                   "testing the folded group did not reveal its nodes and progress")
        _, test_y, _, test_heading = group_header(terminal, "PROXY")
        assert test_y == heading_y and test_heading.rstrip().endswith(DISCLOSURE_EXPANDED), "testing did not expand the group in place"
        preview.capture(terminal, output, "test-expands-in-place-200x50", args)
        collapse_all(terminal, words)
        assert all(group_header(terminal, name)[3].rstrip().endswith(DISCLOSURE_COLLAPSED) for name in ("PROXY", "AUTO")), "collapse all left a group open"
        wait_group_finished(terminal, words, "PROXY")
        terminal.settle()
        assert not re.search(r"(?<!\S)777(?!\S)", terminal.screen.text()), "collapse all admitted an old generation's result"
        preview.capture(terminal, output, "all-collapsed-testing-complete", args)
        group_action(terminal, "AUTO", TEST_GROUP_ICON)
        wait_until(terminal, lambda: group_progress(terminal, words, "AUTO", 4), "collapsed group's test button did not start a round")
        x, y, _, heading = group_header(terminal, "AUTO")
        assert heading.rstrip().endswith(DISCLOSURE_EXPANDED), "starting the test left the group collapsed"
        click_cell(terminal, x, y)
        wait_until(terminal, lambda: group_has_action(terminal, "AUTO", DISCLOSURE_COLLAPSED) and group_progress(terminal, words, "AUTO", 4),
                   "manually folding the group lost its running test")
        group_action(terminal, "AUTO", words["proxies.cancel_test"])
        canceled = words["proxies.test.canceled"].split("%d", 1)[0]
        wait_until(terminal, lambda: group_has_action(terminal, "AUTO", canceled), "could not cancel from the collapsed header")
        assert group_header(terminal, "AUTO")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "canceling expanded the group"
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["selections"] == 0 and calls["modes"] == 0, calls
        # Canceled fixture calls deliberately return 80 ms late, so callbacks
        # from two generations can overlap. The six isolated runs retain the
        # four-request assertion for a single generation.
        assert calls["tests"] >= 14 and calls["canceled"] > 0 and calls["max_tests"] <= 8, calls
        assert calls["selected"]["PROXY"] == "AUTO", calls
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS independent multi-group fixture: interactive pinned header, narrow group context, sort, cross-group cancellation/stale isolation, collapse-all preserves testing; " + json.dumps(calls, ensure_ascii=False), flush=True)
    except Exception:
        (output / "failed.txt").write_text(terminal.screen.text() + "\n")
        (output / "failed.ansi").write_bytes(terminal.raw)
        if args.png:
            preview.png(terminal.screen, output / "failed.png", args.font, args.cjk_font, args.font_size)
        raise
    finally:
        terminal.cleanup()


def exercise_node_delay(preview, binary, output, args):
    output.mkdir(parents=True, exist_ok=True)
    language, profile = "zh-Hans", "truecolor"
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile,
        extra_environment={"LAZYCLASH_PROXIES_PTY_RETEST": "1"})
    try:
        terminal.wait("PTY example")
        terminal.key(b"2")
        terminal.wait("PROXY")
        open_group(terminal, "PROXY")
        terminal.wait("Hysteria2")
        terminal.settle()
        untested = TEST_GROUP_ICON
        failed = words["proxies.test_failed"]
        values = {"AUTO": untested, "HK 01": "42", "HK 02": "36", "JP 01": "81",
                  "SG 01": untested, "US 01": untested, "DIRECT": untested, "REJECT": "—"}
        for name, label in values.items():
            delay_position(terminal, name, label)
        idle = terminal_color(preview, profile, "a9afbc", 249)
        hovered = terminal_color(preview, profile, "85b3e0", 110)
        assert_delay_color(terminal, "SG 01", untested, idle)
        assert_delay_color(terminal, "AUTO", untested, idle)
        bolt_x, bolt_y = group_action_position(terminal, "PROXY", TEST_GROUP_ICON)
        assert terminal.screen.styles[bolt_y][bolt_x][0] == idle, "idle group test icon does not match the summary color"
        preview.capture(terminal, output, "edge-aligned-initial-values-statuses", args)

        x, y, _ = delay_position(terminal, "AUTO", untested)
        assert terminal.screen.cells[y + 1][x] == ENTER_PROXY_GROUP, "reference arrow and node bolt start in different columns"
        name_x, _ = candidate_position(terminal, "AUTO")
        arrow_y = y + 1
        terminal.key(b"\x1b[H\x1b[B")
        terminal.settle()
        marker = terminal_color(preview, profile, "f9ae58", 215)
        assert terminal.screen.cells[y][name_x - 1] == "›" and terminal.screen.styles[y][name_x - 1][0] == marker, (
            "the keyboard marker did not stay orange")
        for point, bolt_color, arrow_color, capture in (
            ((0, 0), idle, idle, "node-icons-keyboard-focus"),
            ((x, y), hovered, idle, "node-lightning-hover"),
            ((x, arrow_y), idle, hovered, "node-arrow-hover"),
            ((x - 1, y), idle, idle, None),
            ((x + 1, arrow_y), idle, idle, None),
        ):
            hover_cell(terminal, *point)
            assert_delay_color(terminal, "AUTO", untested, bolt_color)
            assert terminal.screen.styles[arrow_y][x][0] == arrow_color, "reference arrow has the wrong color under hover"
            if capture:
                preview.capture(terminal, output, capture, args)
        hover_cell(terminal, 0, 0)

        # Blank cells beside actions belong to the selected card.
        click_cell(terminal, x - 1, y)
        terminal.settle()
        delay_position(terminal, "AUTO", untested)
        click_cell(terminal, x - 1, y + 1)
        terminal.settle()
        click_cell(terminal, x + 1, y + 1)
        terminal.settle()
        assert group_header(terminal, "AUTO")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "click beside the arrow entered its group"

        # The group header advertises group testing. The member shortcut uses
        # keyboard focus, even though the core still selects AUTO.
        terminal.key(b"\x1b[H")
        terminal.settle()
        footer = terminal.screen.text().splitlines()[-1]
        assert words["navigation.proxies.testKey"] in footer, "group footer omitted the group test shortcut"
        assert words["navigation.proxies.testNodeKey"] not in footer, "group footer advertised the node test shortcut"
        terminal.key(b"t")
        terminal.key(b"\x1b[B\x1b[C")  # AUTO, then HK 01.
        terminal.settle()
        focus_x, focus_y = candidate_position(terminal, "HK 01")
        assert terminal.screen.cells[focus_y][focus_x - 1] == "›", "keyboard did not focus the node to test"
        footer = terminal.screen.text().splitlines()[-1]
        assert words["navigation.proxies.testNodeKey"] in footer, "node footer omitted the node test shortcut"
        assert words["navigation.proxies.testKey"] in footer, "node footer omitted the group test shortcut"
        preview.capture(terminal, output, "node-test-shortcuts-160x45", args)

        # Keyboard and mouse share the same independent, repeatable action.
        for expected in ("45", "46"):
            if expected == "45":
                terminal.key(b"t")
            else:
                click_delay(terminal, "HK 01", values["HK 01"])
            first_frame = wait_delay_spinner(terminal, "HK 01")
            spinner_x, _, _ = delay_position(terminal, "HK 01", first_frame)
            if expected == "45":
                frame = wait_delay_spinner(terminal, "HK 01", previous=first_frame)
                assert_delay_color(terminal, "HK 01", frame, terminal_color(preview, profile, "b8cfec", 153))
                delay_position(terminal, "AUTO", untested)
                preview.capture(terminal, output, "individual-test-spinner", args)
            wait_delay(terminal, "HK 01", expected)
            _, _, right = delay_position(terminal, "HK 01", expected)
            assert right - 1 == spinner_x, "completed latency shifted right of the spinner"
            values["HK 01"] = expected
        click_delay(terminal, "US 01", untested)
        wait_delay_spinner(terminal, "US 01")
        wait_delay(terminal, "US 01", "211")
        values["US 01"] = "211"

        # A reference's delay retries failures without browsing or selecting it.
        for _ in range(2):
            click_delay(terminal, "AUTO", values["AUTO"])
            frame = wait_delay_spinner(terminal, "AUTO")
            spinner_x, row, _ = delay_position(terminal, "AUTO", frame)
            assert_delay_color(terminal, "AUTO", frame, terminal_color(preview, profile, "b8cfec", 153))
            assert spinner_x == x and terminal.screen.cells[row + 1][x] == ENTER_PROXY_GROUP, (
                "reference arrow and spinner start in different columns")
            wait_delay(terminal, "AUTO", failed)
            values["AUTO"] = failed
        click_delay(terminal, "DIRECT", untested)
        wait_delay_spinner(terminal, "DIRECT")
        wait_delay(terminal, "DIRECT", "23")
        values["DIRECT"] = "23"
        click_delay(terminal, "REJECT", values["REJECT"])
        terminal.settle()
        assert chosen(terminal, "AUTO"), "delay click changed the selected proxy"
        assert group_header(terminal, "AUTO")[3].rstrip().endswith(DISCLOSURE_COLLAPSED), "reference delay click entered its group"
        assert group_header(terminal, "PROXY")[3].rstrip().endswith(DISCLOSURE_EXPANDED), "delay click left its parent group"
        for name, label in values.items():
            delay_position(terminal, name, label)
        preview.capture(terminal, output, "edge-aligned-retested-values-failed-reference", args)

        # Four individual requests run concurrently. The selected reference and
        # the ordinary DIRECT card wait behind them on different surfaces.
        for name in ("HK 01", "HK 02", "JP 01", "US 01", "AUTO", "DIRECT"):
            x, y, right = delay_position(terminal, name, values[name])
            click_cell(terminal, (x + right) // 2, y)
        hover_cell(terminal, 0, 0)
        frame = wait_delay_spinner(terminal, "DIRECT", shared_with=("AUTO", "HK 01"))
        assert_delay_color(terminal, "HK 01", frame, terminal_color(preview, profile, "b8cfec", 153))
        assert_delay_color(terminal, "AUTO", frame, terminal_color(preview, profile, "cfd5df", 188))
        assert_delay_color(terminal, "DIRECT", frame, terminal_color(preview, profile, "a9afbc", 249))
        preview.capture(terminal, output, "individual-tests-queued", args)
        wait_delay(terminal, "DIRECT", "24")
        wait_delay(terminal, "AUTO", failed)
        assert_delay_color(terminal, "AUTO", failed, terminal_color(preview, profile, "f8b5b8", 224))
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["requests"] == {"PROXY/HK 01": 3, "PROXY/HK 02": 1, "PROXY/JP 01": 1, "PROXY/US 01": 2, "PROXY/AUTO": 3, "PROXY/DIRECT": 2}, calls
        assert calls["tests"] == 12 and calls["canceled"] == 0 and calls["max_tests"] == 4, calls
        assert calls["selections"] == 0 and calls["modes"] == 0 and calls["selected"]["PROXY"] == "AUTO", calls
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS independent node-delay fixture: edge-aligned values/statuses, lightning and animated spinner, repeat test, failed actions, reference isolation, testable DIRECT and inert REJECT; " + json.dumps(calls, ensure_ascii=False), flush=True)
    except Exception:
        (output / "failed.txt").write_text(terminal.screen.text() + "\n")
        (output / "failed.ansi").write_bytes(terminal.raw)
        if args.png:
            preview.png(terminal.screen, output / "failed.png", args.font, args.cjk_font, args.font_size)
        raise
    finally:
        terminal.cleanup()


def exercise_node_name_tooltip(preview, binary, output, args, *, wrapped=False):
    output.mkdir(parents=True, exist_ok=True)
    lines = ("香港电讯 全天候优选线路 Alpha 01",)
    if wrapped:
        lines += ("WrappedLineB" * 4, "WrappedLineC" * 4)
    name = " ".join(lines)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, "zh-Hans", "truecolor",
        extra_environment={"LAZYCLASH_PROXIES_PTY_LONG_NODE": name})
    try:
        terminal.wait("PTY example")
        terminal.key(b"2")
        terminal.wait("PROXY")
        open_group(terminal, "PROXY")

        sizes = ((160, 45, 1),) if wrapped else ((160, 45, -1), (80, 24, 1))
        for width, height, offset in sizes:
            if (terminal.screen.columns, terminal.screen.rows) != (width, height):
                terminal.resize(width, height)
                terminal.settle()
            x, y = candidate_position(terminal, "香港电讯")
            assert "…" in "".join(terminal.screen.cells[y][x:]), "long node name was not truncated"
            assert lines[-1] not in terminal.screen.text(), "full node name was exposed before hover"
            previous_row = terminal.screen.cells[y - 1].copy()
            hover_cell(terminal, x, y)
            terminal.wait(lines[-1])
            for i, line in enumerate(lines):
                assert "".join(terminal.screen.cells[y + offset + i][x:]).startswith(line), (
                    f"tooltip at {width}x{height} must align with the card name at row offset {offset}")
            if offset > 0:
                assert terminal.screen.cells[y - 1] == previous_row, "tooltip covered the previous card row"
            assert "".join(terminal.screen.cells[y][x:]).startswith("香港电讯"), "tooltip covered the card name"
            preview.capture(terminal, output, f"truncated-node-name-tooltip-{width}x{height}", args)
            hover_cell(terminal, 0, 0)
            terminal.wait_absent(lines[-1])

        if not wrapped:
            terminal.resize(240, 40)
            terminal.settle()
            hover_cell(terminal, *candidate_position(terminal, name))
            deadline = time.monotonic() + 0.5
            while time.monotonic() < deadline:
                terminal.read(0.05)
            assert terminal.screen.text().count(name) == 1, "hover duplicated a node name that already fit"
            preview.capture(terminal, output, "complete-node-name-240x40", args)

        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["selections"] == calls["modes"] == calls["tests"] == 0, calls
        (output / "pty.raw").write_bytes(terminal.raw)
        if wrapped:
            print("PASS three-line tooltip opens below the name at 160x45", flush=True)
        else:
            print("PASS tooltip above the name at 160x45, below at 80x24; full name at 240x40", flush=True)
    except Exception:
        (output / "failed.txt").write_text(terminal.screen.text() + "\n")
        (output / "failed.ansi").write_bytes(terminal.raw)
        if args.png:
            preview.png(terminal.screen, output / "failed.png", args.font, args.cjk_font, args.font_size)
        raise
    finally:
        terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, help="Use an existing TUI test binary (default: build a temporary one)")
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append")
    parser.add_argument("--profile", choices=["truecolor", "256", "no-color"], action="append")
    sys.dont_write_bytecode = True
    spec = importlib.util.spec_from_file_location("proxies_pty_preview", Path(__file__).with_name("onboarding-pty.py"))
    preview = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(preview)
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    preview.configure_fonts(parser, args)
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor", "256", "no-color"):
            output = args.output.resolve() / language / profile
            exercise_locate_current(preview, args.binary, output / "locate-current", language, profile, args)
            exercise(preview, args.binary, output, language, profile, args)
            exercise_mode_positions(preview, args.binary, output / "mode-switches", language, profile, args)
    exercise_groups(preview, args.binary, args.output.resolve() / "multi-group", args)
    exercise_node_delay(preview, args.binary, args.output.resolve() / "node-delay", args)
    tooltip_output = args.output.resolve() / "node-name-tooltip"
    exercise_node_name_tooltip(preview, args.binary, tooltip_output, args)
    exercise_node_name_tooltip(preview, args.binary, tooltip_output / "wrapped", args, wrapped=True)


if __name__ == "__main__":
    main()
