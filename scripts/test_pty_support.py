"""Regression checks for shared PTY captures, color profiles and locale loading."""
from contextlib import redirect_stderr
from io import StringIO
import json
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import pty_capture
import pty_checks


class CaptureTests(unittest.TestCase):
    def terminal(self):
        return SimpleNamespace(raw=bytearray(b"\x1b[31mraw\xe4\xb8"),
                               screen=SimpleNamespace(text=lambda: "current screen"), settle=Mock())

    def test_checkpoint_waits_and_keeps_transcript_only_at_session_end(self):
        terminal = self.terminal()
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            args = SimpleNamespace(png=False)
            pty_capture.capture(terminal, output, "initial", args)
            self.assertEqual((output / "initial.txt").read_text(), "current screen\n")
            self.assertFalse((output / "initial.ansi").exists())
            pty_capture.capture(terminal, output, "final", args)
            self.assertEqual((output / "final.ansi").read_bytes(), terminal.raw)
            self.assertEqual(terminal.settle.call_count, 2)
            terminal.settle.assert_called_with(description="PTY did not settle")

    def test_text_only_snapshot_keeps_no_newline_without_reading(self):
        terminal = self.terminal()
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            pty_capture.save_snapshot(terminal, output, "i18n", newline=False)
            self.assertEqual((output / "i18n.txt").read_text(), "current screen")
            terminal.settle.assert_not_called()

    def test_png_failure_retains_original_error_and_raw_evidence_without_settling(self):
        terminal = self.terminal()
        args = SimpleNamespace(png=True, font=None, cjk_font=None, font_size=18)
        with tempfile.TemporaryDirectory() as directory, patch.object(pty_capture, "png", side_effect=OSError("font failed")):
            output = Path(directory)
            errors = StringIO()
            with redirect_stderr(errors), self.assertRaisesRegex(RuntimeError, "original failure"):
                try:
                    raise RuntimeError("original failure")
                except RuntimeError:
                    pty_capture.capture_failure(terminal, output, args, name="case-failed")
                    raise
            self.assertEqual((output / "case-failed.ansi").read_bytes(), terminal.raw)
            self.assertEqual((output / "case-failed.txt").read_text(), "current screen\n")
            self.assertIn("font failed", errors.getvalue())
            terminal.settle.assert_not_called()

    def test_failed_transcript_write_does_not_skip_text_or_png(self):
        terminal = self.terminal()
        args = SimpleNamespace(png=True, font=None, cjk_font=None, font_size=18)
        def render(screen, path, *fonts):
            path.write_bytes(b"image")
        with tempfile.TemporaryDirectory() as directory, patch.object(pty_capture, "png", side_effect=render):
            output = Path(directory)
            (output / "failed.ansi").mkdir()
            errors = StringIO()
            with redirect_stderr(errors):
                pty_capture.capture_failure(terminal, output, args)
            self.assertEqual((output / "failed.txt").read_text(), "current screen\n")
            self.assertEqual((output / "failed.png").read_bytes(), b"image")
            self.assertIn("failed.ansi", errors.getvalue())
            terminal.settle.assert_not_called()

    def test_screen_failure_still_saves_transcript(self):
        terminal = self.terminal()
        terminal.screen.text = Mock(side_effect=RuntimeError("broken screen"))
        with tempfile.TemporaryDirectory() as directory, redirect_stderr(StringIO()):
            output = Path(directory)
            pty_capture.capture_failure(terminal, output)
            self.assertEqual((output / "failed.ansi").read_bytes(), terminal.raw)


class ColorTests(unittest.TestCase):
    def test_queries_resets_and_supported_color_forms(self):
        for raw, profile, options in [
            (b"\x1b]11;?\x07\x1b[m\x1b[0m", "no-color", {}),
            (b"\x1b[38;5;110m", "256", {"require_indexed": True}),
            (b"\x1b[48:5:110m", "ansi256", {"require_indexed": True}),
            (b"\x1b[38;2;1;2;3m", "truecolor", {"require_rgb": True}),
            (b"\x1b[48:2::1:2:3m", "termius", {"require_rgb": True}),
            (b"\x1b[0;0m", "no-color", {"allow_combined_resets": True}),
            (b"\x1b]10;#ffffff\x07", "truecolor", {"check_palette": False}),
        ]:
            with self.subTest(raw=raw, profile=profile):
                pty_checks.check_color_profile(raw, profile, **options)

    def test_missing_required_colors_and_unsupported_styling_fail(self):
        for raw, profile, options in [
            (b"\x1b]11;#000000\x07", "truecolor", {}),
            (b"\x1b[1m", "no-color", {}),
            (b"\x1b[0;0m", "no-color", {}),
            (b"\x1b[38:2::1:2:3m", "256", {}),
            (b"plain text", "truecolor", {"require_rgb": True}),
            (b"plain text", "256", {"require_indexed": True}),
        ]:
            with self.subTest(raw=raw, profile=profile), self.assertRaises(AssertionError):
                pty_checks.check_color_profile(raw, profile, **options)


class LabelTests(unittest.TestCase):
    def test_language_load_merges_catalogs_and_excludes_other_languages(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name, values in [("en.first.json", {"first": "First"}),
                                 ("en.second.json", {"second": "Second"}),
                                 ("zh-Hans.first.json", {"first": "第一"})]:
                (root / name).write_text(json.dumps(values))
            with patch.object(pty_checks, "LOCALES", root):
                self.assertEqual(pty_checks.load_labels("en"), {"first": "First", "second": "Second"})
                self.assertEqual(pty_checks.load_labels("zh-Hans"), {"first": "第一"})
                self.assertEqual(pty_checks.load_labels("absent"), {})


if __name__ == "__main__":
    unittest.main()
