"""Shared locale loading and terminal color-protocol checks for PTY suites."""
import json
from pathlib import Path
import re


LOCALES = Path(__file__).resolve().parents[1] / "internal" / "i18n" / "locales"
SGR = re.compile(rb"\x1b\[([0-9;:]*)m")
RGB = re.compile(rb"\x1b\[[0-9;:]*[34]8[;:]2[;:]")
INDEXED = re.compile(rb"\x1b\[[0-9;:]*[34]8[;:]5[;:]")
OSC_SET = re.compile(rb"\x1b\](?:10|11);(?!\?)")


def load_labels(language):
    labels = {}
    for path in LOCALES.glob(language + ".*.json"):
        labels.update(json.loads(path.read_text()))
    return labels


def check_color_profile(raw, profile, *, require_rgb=False, require_indexed=False, check_palette=True, allow_combined_resets=False):
    if check_palette:
        assert not OSC_SET.search(raw), "application changed the terminal palette"
    if profile in ("256", "ansi256"):
        assert not RGB.search(raw), "ANSI256 emitted RGB styling"
    if profile == "no-color":
        values = SGR.findall(raw)
        if allow_combined_resets:
            values = [part for value in values for part in value.split(b";")]
        styled = [value for value in values if value not in (b"", b"0")]
        assert not styled, "NO_COLOR emitted styling: " + repr(styled[:4])
    if require_rgb:
        assert RGB.search(raw), "True Color profile emitted no RGB styling"
    if require_indexed:
        assert INDEXED.search(raw), "ANSI256 emitted no indexed styling"


def palette(index):
    base = ["#000000", "#800000", "#008000", "#808000", "#000080", "#800080", "#008080", "#c0c0c0",
            "#808080", "#ff0000", "#00ff00", "#ffff00", "#0000ff", "#ff00ff", "#00ffff", "#ffffff"]
    if index < 16:
        return base[index]
    if index >= 232:
        return (8 + (index - 232) * 10,) * 3
    index -= 16
    cube = [0, 95, 135, 175, 215, 255]
    return cube[index // 36], cube[index // 6 % 6], cube[index % 6]
