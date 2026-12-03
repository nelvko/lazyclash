"""Check that proxy-group action lookups ignore labels inside names."""
from pathlib import Path
import runpy
from types import SimpleNamespace
import unittest

from pty_driver import Screen


class ProxyActionLookupTests(unittest.TestCase):
    def test_action_position_ignores_group_and_node_text(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        for width in (40, 80, 115, 160):
            with self.subTest(width=width):
                screen = Screen(width, 4)
                terminal = SimpleNamespace(screen=screen, settle=lambda: None)
                # Both names include text that also appears on sort buttons.
                line = "  A-Z  台北 Amsterdam ms"
                if width < 115:
                    screen.feed((line + "  7  ⌄\r\n  Selector   ⚡︎   ⌖   ≡").encode())
                    action_y = 1
                else:
                    screen.feed((line + "  Selector    ⚡︎   ⌖   ≡   7  ⌄").encode())
                    action_y = 0
                for label in ("ms", "A-Z"):
                    self.assertFalse(helpers["group_has_action"](terminal, "A-Z", label))
                for label in ("⌖", "≡"):
                    self.assertEqual(helpers["group_action_position"](terminal, "A-Z", label),
                                     (screen.cells[action_y].index(label), action_y))
