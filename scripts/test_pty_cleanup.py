"""Check that failed evidence writes cannot leave PTY children running."""
import importlib.util
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch


def load(name):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(name + ".py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


theme = load("theme-pty")
logo = load("logo-intro-pty")


class CleanupTests(unittest.TestCase):
    def terminal(self):
        return SimpleNamespace(raw=b"captured output", screen=SimpleNamespace(columns=120, rows=40),
                               wait=Mock(side_effect=RuntimeError("startup failed")), cleanup=Mock())

    def test_theme_cleans_up_when_transcript_write_fails(self):
        terminal = self.terminal()
        with tempfile.TemporaryDirectory() as directory, patch.object(theme.SMOKE, "Terminal", return_value=terminal):
            with patch.object(Path, "write_bytes", side_effect=OSError("transcript unavailable")):
                with self.assertRaisesRegex(OSError, "transcript unavailable"):
                    theme.exercise(Path("unused"), Path(directory), "truecolor", False, True, None)
        terminal.cleanup.assert_called_once_with()

    def test_logo_cleans_up_when_observations_write_fails(self):
        for compact in (False, True):
            with self.subTest(compact=compact):
                terminal = self.terminal()
                with tempfile.TemporaryDirectory() as directory, patch.object(logo, "spawn", return_value=terminal):
                    with patch.object(logo, "ready", side_effect=RuntimeError("startup failed")):
                        with patch.object(Path, "write_text", side_effect=OSError("observations unavailable")):
                            with self.assertRaisesRegex(OSError, "observations unavailable"):
                                if compact:
                                    logo.verify_compact_start(Path("unused"), Path(directory) / "output", [], "no-color")
                                else:
                                    logo.verify(Path("unused"), Path(directory) / "output", (160, 45), "no-color", False)
                terminal.cleanup.assert_called_once_with()


if __name__ == "__main__":
    unittest.main()
