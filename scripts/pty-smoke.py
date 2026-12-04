#!/usr/bin/env python3
"""Exercise Bubble Tea through an actual controlling PTY, using stdlib only.

Run empty mode before installing, installed mode while the dedicated test service
is running. This is separate from Go model tests and never uses a real user home.
"""
import argparse
import codecs
import errno
import fcntl
import json
import os
from pathlib import Path
import pty
import re
import select
import signal
import struct
import subprocess
import sys
import termios
import time
import unicodedata


ANSI = re.compile(r"\x1b\][^\x07]*(?:\x07|\x1b\\)|\x1b\[[0-?]*[ -/]*[@-~]|\x1b[@-_]")


PROFILE_UPDATE_ICON = "↻"


def char_width(char):
    if unicodedata.combining(char) or char in "\ufe0e\ufe0f\u200d":
        return 0
    return 2 if unicodedata.east_asian_width(char) in ("W", "F") else 1


def cell_width(text):
    return sum(char_width(char) for char in text)


class Screen:
    """Small VT screen for the cursor/erase operations used by Bubble Tea.

    Assertions read the current screen, so a cell renderer's changed characters
    are never mistaken for complete appended lines. This uses no host packages.
    """
    def __init__(self, columns, rows):
        self.columns, self.rows = columns, rows
        self.cells = [[" "] * columns for _ in range(rows)]
        self.x = self.y = 0
        self.top, self.bottom = 0, rows - 1
        self.saved = (0, 0)
        self.insert_mode = False
        self.synchronized = False
        self.state, self.sequence = "text", ""
        self.decoder = codecs.getincrementaldecoder("utf-8")("replace")

    def resize(self, columns, rows):
        self.cells = [(line[:columns] + [" "] * columns)[:columns] for line in self.cells[:rows]]
        self.cells.extend([[" "] * columns for _ in range(rows - len(self.cells))])
        self.columns, self.rows = columns, rows
        self.x, self.y = min(self.x, columns - 1), min(self.y, rows - 1)
        self.top, self.bottom = 0, rows - 1

    def setting_control(self, heading, label):
        """Find a setting's control on its heading row or its compact continuation."""
        for y, row in enumerate(self.cells):
            if heading not in "".join(row):
                continue
            start = next(x for x, cell in enumerate(row) if cell and "".join(row[x:]).startswith(heading))
            end = next((x for x in range(start, self.columns) if row[x] == "│"), self.columns)
            for line in range(y, min(self.rows, y + 3)):
                cells = self.cells[line]
                if line > y and (cells[start] != " " or not "".join(cells[start:end]).strip()):
                    break
                for x in range(start, end):
                    if cells[x] and "".join(cells[x:]).startswith(label):
                        return x, line
        return None

    def scroll(self, top, bottom, count):
        count = max(-(bottom - top + 1), min(count, bottom - top + 1))
        region = self.cells[top:bottom + 1]
        blank = [[" "] * self.columns for _ in range(abs(count))]
        self.cells[top:bottom + 1] = (region[count:] + blank) if count >= 0 else (blank + region[:count])

    def newline(self):
        if self.y == self.bottom:
            self.scroll(self.top, self.bottom, 1)
        else:
            self.y = min(self.rows - 1, self.y + 1)

    def feed(self, chunk):
        for char in self.decoder.decode(chunk):
            if self.state == "osc":
                if char == "\x07":
                    self.state = "text"
                elif char == "\x1b":
                    self.state = "osc-end"
                continue
            if self.state == "osc-end":
                self.state = "text" if char == "\\" else "osc"
                continue
            if self.state == "charset":
                self.state = "text"
                continue
            if self.state == "escape":
                self.state = "text"
                if char == "[":
                    self.state, self.sequence = "csi", ""
                elif char == "]":
                    self.state = "osc"
                elif char in "()":
                    self.state = "charset"
                elif char == "7":
                    self.saved = self.x, self.y
                elif char == "8":
                    self.x, self.y = self.saved
                elif char == "D":
                    self.newline()
                elif char == "M":
                    if self.y == self.top:
                        self.scroll(self.top, self.bottom, -1)
                    else:
                        self.y = max(0, self.y - 1)
                elif char == "E":
                    self.x = 0
                    self.newline()
                continue
            if self.state == "csi":
                if "@" <= char <= "~":
                    self.csi(char, self.sequence)
                    self.state = "text"
                else:
                    self.sequence += char
                continue
            if char == "\x1b":
                self.state = "escape"
            elif char == "\r":
                self.x = 0
            elif char == "\n":
                self.newline()
            elif char == "\b":
                self.x = max(0, self.x - 1)
            elif char == "\t":
                self.x = min(self.columns - 1, (self.x // 8 + 1) * 8)
            elif ord(char) >= 32 and char != "\x7f":
                width = char_width(char)
                if width == 0:
                    if self.x > 0:
                        pos = min(self.x - 1, self.columns - 1)
                        if pos > 0 and self.cells[self.y][pos] == "":
                            pos -= 1
                        self.cells[self.y][pos] += char
                    continue
                if self.x + width > self.columns:
                    self.x = 0
                    self.newline()
                if self.insert_mode:
                    # ICH shifts both cells and their attributes in styled screens.
                    self.csi("@", str(width))
                self.cells[self.y][self.x] = char
                if width == 2:
                    self.cells[self.y][self.x + 1] = ""
                self.x += width

    def csi(self, final, sequence):
        if sequence.startswith(("?", ">", "<", "=")):
            if sequence == "?2026":
                self.synchronized = final == "h"
            if final == "h" and sequence in ("?1049", "?1047"):
                self.cells = [[" "] * self.columns for _ in range(self.rows)]
                self.x = self.y = 0
                self.top, self.bottom = 0, self.rows - 1
            return
        values = sequence.split(";")
        numbers = [int(value) if value.isdigit() else 0 for value in values]
        n = numbers[0] or 1
        if final in ("h", "l") and 4 in numbers:
            self.insert_mode = final == "h"
        elif final in ("H", "f"):
            self.y = min(self.rows - 1, max(0, numbers[0] - 1))
            self.x = min(self.columns - 1, max(0, (numbers[1] if len(numbers) > 1 else 1) - 1))
        elif final == "A": self.y = max(0, self.y - n)
        elif final in ("B", "e"): self.y = min(self.rows - 1, self.y + n)
        elif final in ("C", "a"): self.x = min(self.columns - 1, self.x + n)
        elif final == "D": self.x = max(0, self.x - n)
        elif final == "E": self.y, self.x = min(self.rows - 1, self.y + n), 0
        elif final == "F": self.y, self.x = max(0, self.y - n), 0
        elif final in ("G", "`"): self.x = min(self.columns - 1, n - 1)
        elif final == "d": self.y = min(self.rows - 1, n - 1)
        elif final == "Z": self.x = max(0, ((min(self.x, self.columns - 1) - 1) // 8 - (n - 1)) * 8)
        elif final == "J":
            mode = numbers[0]
            if mode in (2, 3):
                self.cells = [[" "] * self.columns for _ in range(self.rows)]
            elif mode == 0:
                self.cells[self.y][self.x:] = [" "] * (self.columns - self.x)
                for row in range(self.y + 1, self.rows): self.cells[row] = [" "] * self.columns
            elif mode == 1:
                for row in range(self.y): self.cells[row] = [" "] * self.columns
                self.cells[self.y][:self.x + 1] = [" "] * (self.x + 1)
        elif final == "K":
            mode = numbers[0]
            start, end = (0, self.columns) if mode == 2 else ((0, self.x + 1) if mode == 1 else (self.x, self.columns))
            self.cells[self.y][start:end] = [" "] * (end - start)
        elif final == "X":
            end = min(self.columns, self.x + n)
            self.cells[self.y][self.x:end] = [" "] * (end - self.x)
        elif final == "P":
            self.cells[self.y] = (self.cells[self.y][:self.x] + self.cells[self.y][self.x + n:] + [" "] * n)[:self.columns]
        elif final == "@":
            self.cells[self.y] = (self.cells[self.y][:self.x] + [" "] * n + self.cells[self.y][self.x:])[:self.columns]
        elif final in ("L", "M"):
            if self.top <= self.y <= self.bottom:
                self.scroll(self.y, self.bottom, -n if final == "L" else n)
        elif final in ("S", "T"):
            self.scroll(self.top, self.bottom, n if final == "S" else -n)
        elif final == "r":
            top = (numbers[0] or 1) - 1
            bottom = (numbers[1] if len(numbers) > 1 and numbers[1] else self.rows) - 1
            if 0 <= top < bottom < self.rows:
                self.top, self.bottom = top, bottom
                self.x = self.y = 0
        elif final == "s": self.saved = self.x, self.y
        elif final == "u": self.x, self.y = self.saved

    def text(self):
        return "\n".join("".join(line).rstrip() for line in self.cells)


class Terminal:
    def __init__(self, command):
        self.raw = bytearray()
        self.screen = Screen(120, 40)
        self.closed = False
        self.status = None
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 120, 0, 0))
            env = os.environ.copy()
            env.update(TERM="xterm-256color", NO_COLOR="1", LAZYCLASH_LANG="en")
            os.execvpe(command[0], command, env)
        os.set_blocking(self.fd, False)

    def read(self, timeout=0.1):
        if self.closed or not select.select([self.fd], [], [], timeout)[0]:
            return
        try:
            chunk = os.read(self.fd, 65536)
        except OSError as exc:
            if exc.errno == errno.EIO:
                self.closed = True
                return
            raise
        if not chunk:
            self.closed = True
            return
        self.raw.extend(chunk)
        self.screen.feed(chunk)
        # Answer the terminal queries which can be issued during startup.
        if b"\x1b[6n" in chunk:
            self.send(b"\x1b[1;1R")
        if b"\x1b]11;?" in chunk:
            self.send(b"\x1b]11;rgb:0000/0000/0000\x07")

    def text(self):
        return ANSI.sub("", self.raw.decode("utf-8", errors="replace"))

    def send(self, data):
        os.write(self.fd, data)

    def wait(self, needle, timeout=20, after=0):
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            if not self.screen.synchronized and needle in self.screen.text() and (not after or len(self.text()) > after):
                return
            self.read()
            if self.closed:
                break
        raise AssertionError("PTY did not render expected text: " + repr(needle) + "\nCurrent terminal screen:\n" + self.screen.text())

    def wait_absent(self, needle, timeout=10):
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            if not self.screen.synchronized and needle not in self.screen.text():
                return
            self.read()
        raise AssertionError("PTY did not close expected screen: " + repr(needle) + "\n" + self.screen.text())

    def wait_selected_proxy(self, name, timeout=20):
        selected = re.compile(r"▌[ \t]*(?:›[ \t]*)?" + re.escape(name) + r"(?=[ \t]{2,}|$)")
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            if not self.screen.synchronized and any(selected.search(line) for line in self.screen.text().splitlines()):
                return
            self.read()
            if self.closed:
                break
        raise AssertionError("PTY did not confirm selected proxy: " + repr(name) + "\n" + self.screen.text())

    def resize(self, columns, rows):
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, columns, 0, 0))
        self.screen.resize(columns, rows)
        os.kill(self.pid, signal.SIGWINCH)

    def key(self, data):
        self.send(data)
        self.read(0.08)

    def settle(self, timeout=4):
        """Drain complete frames before inspecting an input/focus change."""
        deadline, quiet = time.monotonic() + timeout, 0
        while time.monotonic() < deadline:
            before = len(self.raw)
            self.read(0.03)
            complete = not self.screen.synchronized and self.screen.state == "text"
            quiet = quiet + 1 if len(self.raw) == before and complete else 0
            if quiet == 2:
                return
        raise AssertionError("PTY did not finish a frame\n" + self.screen.text())

    def header_icon(self, icon, *, click=False):
        """Find a fixed page action even when a scrolling card uses the same icon."""
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            if not self.screen.synchronized:
                header = self.screen.cells[:3]
                for y, row in enumerate(header):
                    line = "".join(row)
                    offset = line.find(icon)
                    if offset >= 0:
                        if click:
                            x = cell_width(line[:offset])
                            self.key(f"\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m".encode())
                        return y
                if any("×" in row for row in header):
                    self.click_text("×")  # A notification can cover the action.
            self.read()
            if self.closed:
                break
        raise AssertionError("Missing page header icon: " + icon + "\n" + self.screen.text())

    def click_text(self, label):
        self.wait(label)
        for y, row in enumerate(self.screen.cells):
            for x, cell in enumerate(row):
                if cell and "".join(row[x:]).startswith(label):
                    self.key(("\x1b[<0;%d;%dM\x1b[<0;%d;%dm" % (x + 1, y + 1, x + 1, y + 1)).encode())
                    return
        raise AssertionError("Current PTY screen has no clickable text: " + label)

    def replace_default_acceleration_url(self, address):
        default = "https://gh-proxy.org/"
        self.wait(default)
        self.key(b"\t")  # Move from the selected method to its address.
        self.key(b"\x05x")  # Appending confirms the URL is an editable value.
        self.wait(default + "x")
        self.key(b"\x15" + address.encode("ascii"))
        self.wait(address)

    def local_ready(self, source):
        # The initial footer may paint before the asynchronous state read ends.
        # Wait for the ready preparation view before sending its local shortcut.
        self.wait("Download and install")
        self.key(b"1")  # Explicitly enter Overview content from navigation.
        self.key(b"b")
        self.wait("Absolute path")
        self.key(os.fsencode(source))
        # Typing a long path produces multiple incremental frames. Waiting for
        # its visible suffix and draining them prevents later Tab checks from
        # inspecting old input frames, especially with notifications present.
        self.wait(os.fsdecode(source)[-16:])
        self.settle()
        # The local source shortcut opens the inline options. Follow real Tab
        # navigation so the viewport reveals the focused installation action.
        for _ in range(16):
            self.key(b"\t")
            self.settle()
            if re.search(r"›\s*(?:\[\s*)?Install local core(?:\s*\])?(?=\s{2,}|$)", self.screen.text(), re.MULTILINE):
                return
        raise AssertionError("Local installation action is not keyboard accessible\n" + self.screen.text())

    def exit(self, key=b"q"):
        self.send(key)
        self.wait_exit()

    def wait_exit(self, expected=0):
        end = time.monotonic() + 15
        while time.monotonic() < end:
            self.read()
            got, status = os.waitpid(self.pid, os.WNOHANG)
            if got:
                self.status = status
                code = os.waitstatus_to_exitcode(status)
                if code != expected:
                    raise AssertionError(f"TUI exited with {code}, expected {expected}")
                return
        raise AssertionError("TUI failed to exit and clean up within 15 seconds")

    def cleanup(self):
        # The PTY child created its own session. Also reap any of its children
        # after an abrupt parent exit so a failed cancellation test cannot leak.
        try:
            os.killpg(self.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        if self.status is None:
            try:
                os.waitpid(self.pid, 0)
            except ChildProcessError:
                pass
        os.close(self.fd)


def start_with_port_conflict(terminal, instance, occupied_port, manual_port):
    def status():
        return json.loads(subprocess.check_output(instance.product("status", "--json"), timeout=15))

    terminal.click_text("Start core")
    terminal.wait("Start port conflict")
    terminal.wait(str(occupied_port))
    terminal.wait("Use this port and start")
    terminal.settle()
    if not re.search(r"›\s*(?:\[\s*)?Cancel\b", terminal.screen.text()):
        raise AssertionError("Start conflict did not focus Cancel\n" + terminal.screen.text())
    terminal.key(b"\r")
    terminal.wait_absent("Start port conflict")
    observed = status()
    if observed["MixedPort"] != occupied_port or observed["Service"]["Active"]:
        raise AssertionError("Cancel changed the stored port or started the service")

    # The CLI remains non-interactive while the operator has made no choice.
    blocked = subprocess.run(instance.product("start"), capture_output=True, timeout=30)
    if not blocked.returncode or str(occupied_port).encode() not in blocked.stderr:
        raise AssertionError("CLI start did not report the occupied port")

    terminal.click_text("Start core")
    terminal.wait("Use this port and start")
    if manual_port:
        terminal.click_text("Edit manually")
        terminal.wait("Save and start")
        terminal.key(b"\x05\x15" + str(manual_port).encode("ascii"))
        terminal.wait(str(manual_port))
        expected = manual_port
        terminal.click_text("Save and start")
    else:
        screen = terminal.screen.text()
        match = re.search(r"Available port:[ \t]*(\d+)", screen)
        if not match:
            raise AssertionError("Missing port recommendation\n" + screen)
        expected = int(match.group(1))
        terminal.click_text("Use this port and start")
    terminal.wait("Running", timeout=30)
    observed = status()
    if (not observed["Service"]["Active"] or observed["Service"]["PID"] <= 0
            or observed["MixedPort"] != expected or expected == occupied_port):
        raise AssertionError("Started service or stored port did not match the selected port")


def main():
    from e2e_instance import UserInstance

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True)
    parser.add_argument("--home", required=True)
    parser.add_argument("--service-name", required=True)
    parser.add_argument("--mode", choices=["empty", "download-network", "installed", "install-local", "install-local-start", "no-profile", "runtime", "rules", "logs", "runtime-settings"], required=True)
    parser.add_argument("--download-method", choices=["direct", "environment"], default="direct",
                        help="Explicit real download route for download-network mode; never retries another route")
    parser.add_argument("--mihomo-bin")
    parser.add_argument("--fixture-port", type=int, help="Dedicated loopback HTTP fixture port for live log events")
    parser.add_argument("--connection-id", help="Dedicated active fixture connection UUID for runtime mode")
    parser.add_argument("--mixed-port", type=int, help="Dedicated free proxy port for manual start or runtime settings")
    parser.add_argument("--controller-port", type=int, help="Dedicated free replacement API port for runtime-settings mode")
    parser.add_argument("--conflict-port", type=int, help="Occupied fixture port for installation or runtime-settings checks")
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    home = Path(args.home)
    if not home.is_absolute():
        parser.error("--home must be an absolute, dedicated temporary path")
    instance = UserInstance(args.binary, home, args.service_name)
    command = instance.product()
    terminal = Terminal(command)
    terminals = [terminal]
    try:
        terminal.wait("Overview")
        terminal.wait_absent("Loading state")
        terminal.wait("q Quit")
        if args.mode == "empty":
            terminal.wait("Download and install")
            terminal.key(b"3")
            terminal.wait("Go to installation")
            for columns, rows in [(80, 24), (120, 32)]:
                terminal.resize(columns, rows)
                terminal.wait("Go to installation")
                terminal.settle()
                if "Subscription URL or local file path" in terminal.screen.text():
                    raise AssertionError("uninstalled profile page exposed a source input")
            terminal.click_text("Go to installation")
            terminal.wait("Download and install")
            terminal.key(b"a")
            terminal.settle()
            if "Subscription URL or local YAML path" in terminal.screen.text():
                raise AssertionError("overview shortcut opened import without a core")
            if (home / "configuration" / "library.json").exists() or (home / "installation").exists():
                raise AssertionError("installation navigation created a subscription or installed Mihomo")

            # Download method is one choice. The acceleration prefix is visible
            # and does not permit embedded credentials; Esc discards the draft.
            terminal.key(b"n")
            terminal.wait("Download method")
            for label in ("Direct", "GitHub acceleration", "Custom proxy"):
                terminal.wait(label)
            terminal.key(b"\x1b[C")  # Direct -> GitHub acceleration
            terminal.wait("Acceleration URL")
            terminal.replace_default_acceleration_url("https://accelerator.example.invalid/")
            terminal.key(b"\x1b")
            terminal.wait_absent("Acceleration URL")

            terminal.key(b"i")
            terminal.resize(24, 8)
            terminal.wait("[Overview ▾]")
            terminal.resize(80, 24)
            terminal.wait("Download and install")
            terminal.key(b"\x1b")
            terminal.wait("q Quit")
            terminal.resize(120, 40)

            # First two version checks pass (preflight and recheck), while the
            # staged executable's third -v blocks inside the real install job.
            slow = home.parent / ("slow-" + args.service_name)
            counter = home.parent / ("counter-" + args.service_name)
            slow.write_text("#!/usr/bin/python3\nfrom pathlib import Path\nimport sys,time\np=Path(" + repr(str(counter)) + ")\nif '-v' in sys.argv:\n n=int(p.read_text())+1 if p.exists() else 1\n p.write_text(str(n))\n if n>=3: time.sleep(60)\n print('Mihomo Meta v1.19.33 linux arm64')\n")
            slow.chmod(0o700)
            terminal.local_ready(slow)
            mark = len(terminal.text())
            terminal.key(b"\r")  # preflight and install, without another page
            terminal.wait("Verify Mihomo", after=mark)
            terminal.key(b"\x1b")
            terminal.wait("Installation canceled", after=mark)
            if (home / "installation").exists():
                raise AssertionError("canceled install left a half installation")
            terminal.exit(b"\x03")
            # SIGTERM must propagate through the application's cancellation
            # context and let rollback finish before Bubble Tea tears down.
            signal_terminal = Terminal(command)
            terminals.append(signal_terminal)
            signal_terminal.wait("Overview")
            signal_terminal.wait_absent("Loading state")
            signal_terminal.wait("q Quit")
            counter.unlink()
            signal_terminal.local_ready(slow)
            signal_terminal.key(b"\r")
            signal_terminal.wait("Verify Mihomo")
            os.kill(signal_terminal.pid, signal.SIGTERM)
            signal_terminal.wait_exit(expected=143)
            if (home / "installation").exists() or list(home.glob(".install-*")) or list(home.glob(".core-stage-*")):
                raise AssertionError("SIGTERM left a half installation or staging directory")
            slow.unlink()
            counter.unlink()
        elif args.mode == "download-network":
            terminal.wait("Download and install")
            terminal.key(b"n")  # Cancel the automatic lookup and open its draft.
            terminal.wait("Download method")
            terminal.wait("Direct")
            if args.download_method == "environment":
                terminal.click_text("Environment proxy")
            terminal.click_text("Test connection")
            terminal.wait("Both connection tests passed", timeout=90)
            terminal.click_text("Both connection tests passed")
            terminal.wait("Version information")
            terminal.wait("Package connection")
            terminal.wait("Passed")
            terminal.settle()
            if "Package connection: Failed" in terminal.screen.text():
                raise AssertionError("Real remote package connection failed")
            # Testing a draft may query version.txt and probe an official file,
            # but cannot deploy files, install a unit or start the core.
            if (home / "installation").exists() or list(home.glob(".install-*")) or list(home.glob(".core-stage-*")):
                raise AssertionError("Connection testing created installation files")
            terminal.key(b"\x1b")
            terminal.wait_absent("Package connection")
            terminal.exit()
        elif args.mode in ("install-local", "install-local-start"):
            if not args.mihomo_bin:
                parser.error("--mihomo-bin is required for a local installation")
            if args.mode == "install-local-start" and not (args.conflict_port or args.mixed_port):
                parser.error("install-local-start requires --conflict-port or --mixed-port")
            if args.mixed_port is not None and not 1024 <= args.mixed_port <= 65535:
                parser.error("--mixed-port must be a dedicated port between 1024 and 65535")
            terminal.local_ready(args.mihomo_bin)
            mark = len(terminal.text())
            terminal.key(b"\r")
            terminal.wait("is installed and verified", after=mark)
            terminal.wait("View overview")
            terminal.wait("Import subscription")
            terminal.wait("Start core")
            if args.conflict_port:
                for unexpected in (f"127.0.0.1:{args.conflict_port} is unavailable", "Start port conflict", "Change port"):
                    if unexpected in terminal.text():
                        raise AssertionError("Installation reported a port issue before explicit Start: " + unexpected)
            terminal.key(b"3")
            terminal.wait_absent("View overview")
            terminal.key(b"1")
            if args.mode == "install-local-start" and args.conflict_port:
                start_with_port_conflict(terminal, instance, args.conflict_port, args.mixed_port)
            elif args.mode == "install-local-start":
                subprocess.run(instance.fixture("settings", "ports", "--mixed-port", str(args.mixed_port)), check=True,
                               capture_output=True, timeout=30)

                def service_status():
                    result = subprocess.run(instance.product("status", "--json"), check=True, capture_output=True, timeout=15)
                    return json.loads(result.stdout)["Service"]

                if service_status()["Active"]:
                    raise AssertionError("Installation started the service before the explicit Start core action")
                terminal.click_text("Start core")
                terminal.wait("Running", timeout=30)
                active = service_status()
                if not active["Active"] or active["PID"] <= 0:
                    raise AssertionError("Start core did not start the dedicated service")
            else:
                terminal.click_text("View overview")
                terminal.wait("Stopped")
            terminal.wait_absent("View overview")
            terminal.exit()
        elif args.mode == "no-profile":
            terminal.wait("Running")
            terminal.key(b"2")
            terminal.wait("No subscription selected")
            terminal.exit()
        elif args.mode == "runtime-settings":
            if not all(value and 1024 <= value <= 65535 for value in
                       (args.mixed_port, args.controller_port, args.conflict_port, args.fixture_port)):
                parser.error("runtime-settings requires explicit unprivileged test/fixture ports")

            def cli(*arguments):
                completed = subprocess.run(instance.command(*arguments), stdout=subprocess.PIPE,
                                           stderr=subprocess.PIPE, timeout=60)
                if completed.returncode:
                    raise AssertionError("Dedicated settings test invocation failed: " + " ".join(arguments[:2]))
                return completed.stdout

            initial = json.loads(cli("settings", "show"))
            initial_status = json.loads(cli("status", "--json"))
            initial_pointer = os.readlink(home / "installation" / "current")

            def open_editor(row, title, first_field, value):
                terminal.click_text(row)
                terminal.wait(title)
                terminal.wait(first_field)
                terminal.click_text(str(value))
                terminal.settle()

            def replace_input(value):
                terminal.key(b"\x05\x15" + str(value).encode("ascii"))

            def review_then_apply(before, restart):
                action = "Apply & restart" if restart else "Apply settings"
                impact = "active connections will be interrupted" if restart else "connections may continue."
                terminal.key(b"\r")
                terminal.wait(action)
                terminal.wait(impact)
                if json.loads(cli("settings", "show")) != before:
                    raise AssertionError("Review applied the draft before confirmation")
                terminal.click_text(action)
                terminal.wait("Runtime settings applied")
                if not restart:
                    terminal.wait("The running core applied the new settings.")
                terminal.click_text("Back to Settings")
                terminal.wait_absent("Back to Settings")

            terminal.resize(160, 45)
            terminal.key(b"7")
            terminal.wait("Proxy ports")
            terminal.settle()
            open_editor("Proxy ports", "Edit proxy ports", "Mixed port", initial["mixed_port"])
            replace_input("123q7")
            terminal.wait("123q7")
            terminal.key(b"\x1b")
            terminal.wait_absent("Edit proxy ports")
            if json.loads(cli("settings", "show")) != initial or os.readlink(home / "installation" / "current") != initial_pointer:
                raise AssertionError("Canceling a proxy draft changed the installation")

            open_editor("Proxy ports", "Edit proxy ports", "Mixed port", initial["mixed_port"])
            replace_input(args.conflict_port)
            terminal.key(b"\r")
            terminal.wait("unavailable")
            if json.loads(cli("status", "--json"))["Service"]["PID"] != initial_status["Service"]["PID"]:
                raise AssertionError("Checking an occupied port stopped the running core")
            if json.loads(cli("settings", "show")) != initial:
                raise AssertionError("Checking an occupied port changed the configuration")
            replace_input(args.mixed_port)
            terminal.wait(str(args.mixed_port))
            terminal.wait_absent("unavailable")
            for columns, rows in ((120, 32), (80, 24), (60, 20), (120, 18), (120, 40)):
                terminal.resize(columns, rows)
                terminal.wait("Mixed port")
                terminal.wait(str(args.mixed_port))
            review_then_apply(initial, restart=False)
            proxy_applied = dict(initial, mixed_port=args.mixed_port)
            if json.loads(cli("settings", "show")) != proxy_applied:
                raise AssertionError("Applying proxy ports also changed the controller")
            if json.loads(cli("status", "--json"))["Service"]["PID"] != initial_status["Service"]["PID"]:
                raise AssertionError("The proxy-port-only edit replaced Mihomo")

            http_value = f"127.0.0.1:{initial['controller_port']}" if initial["controller_port"] else "Disabled"
            open_editor("External control", "Edit external control", "HTTP listen address", http_value)
            terminal.wait("Copy saved API secret")
            if "Local control socket" in terminal.screen.text() or "control.sock" in terminal.screen.text():
                raise AssertionError("External control exposed the private management socket")
            replace_input("127.0.0.1:%d" % args.controller_port)
            review_then_apply(proxy_applied, restart=True)
            expected = dict(proxy_applied, controller_port=args.controller_port)
            if json.loads(cli("settings", "show")) != expected:
                raise AssertionError("External control did not commit the reviewed address")
            if json.loads(cli("status", "--json"))["Service"]["PID"] == initial_status["Service"]["PID"]:
                raise AssertionError("The external controller change did not restart Mihomo")

            # The managed endpoint stays fixed when the optional HTTP listener moves.
            if json.loads(cli("status", "--json"))["ControlSocket"] != initial_status["ControlSocket"]:
                raise AssertionError("Changing optional HTTP moved the managed control socket")
            terminal.key(b"2")
            terminal.wait("Proxy providers")
            terminal.wait("PROXY")
            terminal.key(b"5")
            terminal.wait("All remaining traffic")
            terminal.key(b"6")
            terminal.wait("Search logs")
            from http.client import HTTPConnection
            for _ in range(10):
                connection = HTTPConnection("127.0.0.1", args.mixed_port, timeout=5)
                try:
                    connection.request("GET", "http://127.0.0.1:%d/runtime-settings" % args.fixture_port)
                    response = connection.getresponse()
                    if response.status != 200:
                        raise AssertionError("New TUI proxy port could not reach its dedicated fixture")
                    response.read()
                finally:
                    connection.close()
                terminal.read(.15)
                if "[TCP]" in terminal.screen.text():
                    break
            terminal.wait("[TCP]")
            terminal.key(b"1")
            # The traffic readings follow the core, profile and network cards.
            terminal.resize(160, 60)
            terminal.wait("Live Traffic")
            terminal.wait("↑ Upload")
            terminal.wait("Session upload")
            terminal.wait("● Running")
            terminal.exit()
        elif args.mode == "rules":
            def cli(*arguments, success=True):
                completed = subprocess.run(instance.command(*arguments), stdout=subprocess.PIPE,
                                           stderr=subprocess.PIPE, timeout=20)
                if (completed.returncode == 0) != success:
                    raise AssertionError("Dedicated rule test invocation returned unexpected status: " + " ".join(arguments[:2]))
                return completed.stdout

            terminal.key(b"5")
            terminal.wait("needle.example.invalid")
            terminal.wait("All remaining traffic")
            terminal.key(b"/")
            terminal.key(b"needle")
            terminal.key(b"\r")  # Commit the filter and focus its first match.
            terminal.wait("1 / 3")
            terminal.wait("REJECT")
            terminal.wait_absent("All remaining traffic")
            # The current viewer expands a truncated value in its own row.
            terminal.resize(24, 25)
            terminal.wait("needle.exampl…")
            terminal.key(b"\r")
            terminal.wait(".invalid")
            terminal.key(b"\x1b")
            terminal.wait_absent(".invalid")
            terminal.resize(60, 20)
            terminal.wait("needle.example.invalid")
            terminal.wait("REJECT")
            terminal.resize(120, 40)
            terminal.key(b"g")
            terminal.wait("1 / 3")

            # Clear the query before checking that unavailable data is hidden.
            terminal.key(b"/")
            terminal.key(b"\x05\x15")
            terminal.key(b"\r")
            terminal.wait("All remaining traffic")
            cli("stop")
            cli("rules", success=False)
            terminal.key(b"g")
            terminal.wait("Rules are available when the core is running")
            terminal.wait_absent("needle.example.invalid")
            cli("start")
            terminal.key(b"g")
            terminal.wait("needle.example.invalid")
            terminal.wait("All remaining traffic")
            terminal.exit()
        elif args.mode == "logs":
            if not args.fixture_port or not 1024 <= args.fixture_port <= 65535:
                parser.error("--fixture-port must be the dedicated loopback fixture's unprivileged port")

            def cli(*arguments, success=True):
                completed = subprocess.run(instance.command(*arguments), stdout=subprocess.PIPE,
                                           stderr=subprocess.PIPE, timeout=20)
                if (completed.returncode == 0) != success:
                    raise AssertionError("Dedicated log test invocation returned unexpected status: " + " ".join(arguments[:2]))
                return completed.stdout

            def log_event():
                # Explicit HTTP proxy traffic to our own fixture emits a real
                # Mihomo TCP event; no external DNS or private URL is involved.
                from http.client import HTTPConnection
                connection = HTTPConnection("127.0.0.1", 7897, timeout=5)
                try:
                    connection.connect()
                    source_port = connection.sock.getsockname()[1]
                    connection.request("GET", "http://127.0.0.1:%d/log-event" % args.fixture_port)
                    response = connection.getresponse()
                    if response.status != 200:
                        raise AssertionError("Dedicated log traffic fixture returned an unexpected status")
                    response.read()
                    return source_port
                finally:
                    connection.close()

            terminal.key(b"6")
            terminal.wait("Search logs")
            terminal.wait("[Pause]")
            # Establishment is asynchronous; repeat only our local fixture event
            # until it has actually been observed through the API log stream.
            for _ in range(10):
                log_event()
                terminal.read(0.15)
                if "[TCP]" in terminal.screen.text():
                    break
            terminal.wait("[TCP]")
            # Numeric page navigation already enters the page content.
            terminal.key(b"f")
            terminal.wait("Resume")
            paused_source = log_event()
            terminal.read(0.2)
            if "127.0.0.1:%s" % paused_source in terminal.screen.text():
                raise AssertionError("Paused display showed a newly collected log")
            mark = len(terminal.text())
            terminal.resize(60, 20)
            terminal.wait("Search logs", after=mark)
            mark = len(terminal.text())
            terminal.resize(120, 40)
            terminal.wait("Resume", after=mark)

            terminal.key(b"/")
            terminal.wait("Search logs")
            terminal.key(b"123?q7")
            terminal.wait("123?q7")
            terminal.key(b"\x05\x15")
            terminal.key(b"\r")
            terminal.wait("Search logs")
            terminal.wait("[TCP]")
            terminal.key(b"?")
            terminal.wait_absent("q Quit")
            terminal.wait("[TCP]")
            terminal.key(b"?")
            terminal.wait("q Quit")
            terminal.key(b"\x1b[F")  # End: reveal cached entries without reconnecting.
            terminal.wait("Capturing live events")
            terminal.wait("127.0.0.1:%s" % paused_source)
            if re.search(r"\bGAP\b", terminal.screen.text()):
                raise AssertionError("Display resume invented a GAP log entry")

            cli("stop")
            cli("logs", "--lines", "1", "--duration", "1s", success=False)
            terminal.wait("Capture ended")
            stopped = json.loads(cli("status", "--json"))["Service"]
            if stopped["Active"] or stopped["State"] != "inactive":
                raise AssertionError("Log capture ended without the dedicated service stopping")
            cli("start")
            started = json.loads(cli("status", "--json"))["Service"]
            if not started["Active"] or started["State"] != "active":
                raise AssertionError("Dedicated log-test service did not restart")
            recovered_source = None
            for _ in range(20):
                recovered_source = log_event()
                terminal.read(0.3)
                if "127.0.0.1:%s" % recovered_source in terminal.screen.text():
                    break
            terminal.wait("Capturing live events")
            terminal.wait("127.0.0.1:%s" % recovered_source)
            if re.search(r"\bGAP\b", terminal.screen.text()):
                raise AssertionError("Automatic recovery invented a GAP log entry")
            terminal.exit()
        elif args.mode == "runtime":
            if not args.connection_id:
                parser.error("--connection-id is required for runtime mode")

            def cli(*arguments):
                completed = subprocess.run(instance.command(*arguments), stdout=subprocess.PIPE,
                                           stderr=subprocess.PIPE, timeout=20)
                if completed.returncode:
                    raise AssertionError("Dedicated test invocation failed: " + " ".join(arguments[:2]))
                return completed.stdout

            terminal.resize(160, 60)
            terminal.wait("Live Traffic")
            terminal.wait("↑ Upload")
            terminal.wait("Session upload")
            terminal.key(b"4")
            terminal.wait("Close all")
            terminal.key(b"/")
            terminal.key(args.connection_id.encode("ascii"))
            terminal.key(b"\r")  # finish search and focus its exact match
            terminal.key(b"x")
            terminal.wait("Connection details")
            terminal.wait(args.connection_id)
            terminal.resize(60, 20)
            terminal.wait("Connection details")
            terminal.resize(120, 40)
            terminal.settle()
            terminal.click_text("Close this connection")
            terminal.wait_absent("Close this connection")
            deadline = time.monotonic() + 8
            while any(item["id"] == args.connection_id for item in (json.loads(cli("connections"))["connections"] or [])):
                if time.monotonic() >= deadline:
                    raise AssertionError("The reviewed connection is still present after clicking Close")
                terminal.read(0.1)
            # Closing the final fixture connection must retain already counted
            # bytes; the active list is not a substitute for cumulative totals.
            closed = json.loads(cli("stats"))
            if closed["Connections"]["uploadTotal"] <= 0 or closed["Connections"]["downloadTotal"] <= 0:
                raise AssertionError("Closing connections lost their cumulative bytes")

            terminal.key(b"\x1b")
            terminal.wait_absent("Connection details")
            terminal.key(b"1")
            terminal.resize(160, 60)
            terminal.wait("Live Traffic")
            cli("stop")
            terminal.wait("Stopped")
            stopped = json.loads(cli("stats"))
            if stopped["State"] != "stopped" or stopped["Traffic"] is not None:
                raise AssertionError("Stopped core retained live telemetry")
            cli("start")
            terminal.wait("● Running")
            terminal.wait("↑ Upload")
            terminal.wait("Session upload")
            terminal.exit()
        else:
            def cli(*arguments):
                result = subprocess.run(instance.command(*arguments), check=True,
                                        capture_output=True, timeout=20)
                return json.loads(result.stdout)

            def check_proxy_selection(expected):
                groups = cli("nodes")
                selected = next(group for group in groups if group["name"] == "PROXY")
                if selected["now"] != expected:
                    raise AssertionError("TUI selection was not confirmed by the real API")

            terminal.wait("Running")
            # Locate the sidebar entry so mouse coverage follows its spacing.
            terminal.wait("Settings")
            proxies_row = next(row for row, line in enumerate(terminal.screen.text().splitlines(), 1)
                               if re.match(r"^[ ›]*Proxies\b", line))
            terminal.key(f"\x1b[<0;5;{proxies_row}M\x1b[<0;5;{proxies_row}m".encode("ascii"))
            terminal.wait("Proxy providers")
            terminal.wait("PROXY")
            # Enter the page from the sidebar, then open the focused group
            # and move from its heading to the first member.
            terminal.wait("Enter Content")
            terminal.key(b"\r")
            terminal.wait("Enter / o Expand group")
            terminal.key(b"o")
            terminal.key(b"\x1b[B")
            terminal.wait_selected_proxy("DIRECT")
            terminal.wait("REJECT")
            # Leave the freshly opened group untouched across the one-second
            # runtime observations and their follow-up core status refresh.
            deadline = time.monotonic() + 2
            while time.monotonic() < deadline:
                terminal.read()
                if terminal.closed:
                    raise AssertionError("The TUI exited with the proxy group open")
                if terminal.screen.synchronized or terminal.screen.state != "text":
                    continue
                if any("PROXY" in line and line.endswith("⌄") for line in terminal.screen.text().splitlines()):
                    raise AssertionError("Startup refresh collapsed the open proxy group\n" + terminal.screen.text())
            for name, delay in (("DIRECT", r"⚡[\ufe0e\ufe0f]?"), ("REJECT", "—")):
                label = re.compile(r"(?<!\w)" + name + r"[ \t]+" + delay + r"(?:[ \t]|$)")
                if not any(label.search(line) for line in terminal.screen.text().splitlines()):
                    raise AssertionError("Missing delay label for " + name + "\n" + terminal.screen.text())
            terminal.key(b"\x1b[C")  # REJECT in the second column
            terminal.wait("Enter Switch node")
            terminal.key(b"\r")
            terminal.wait_selected_proxy("REJECT")
            if "Node selected" in terminal.screen.text():
                raise AssertionError("Confirmed node selection displayed a redundant notification")
            check_proxy_selection("REJECT")

            # Exercise a real candidate click as well as the sidebar click.
            terminal.click_text("DIRECT")
            terminal.wait_selected_proxy("DIRECT")
            check_proxy_selection("DIRECT")
            terminal.key(b"\x1b[C")
            terminal.wait("Enter Switch node")
            terminal.key(b"\r")
            terminal.wait_selected_proxy("REJECT")
            check_proxy_selection("REJECT")

            # On this page r refreshes observations; it must not restart Mihomo.
            pid = cli("status", "--json")["Service"]["PID"]
            terminal.key(b"r")
            terminal.wait_absent("Refreshing")
            terminal.wait_selected_proxy("REJECT")
            if cli("status", "--json")["Service"]["PID"] != pid:
                raise AssertionError("Proxies refresh restarted the running core")
            terminal.key(b"3")
            terminal.wait("Subscription URL or local file path")
            terminal.resize(20, 5)
            time.sleep(0.1)
            terminal.resize(120, 40)
            terminal.key(b"1")
            terminal.wait("Running")
            terminal.exit()
        print("Real PTY scenarios passed: " + args.mode)
    finally:
        Path(args.output).parent.mkdir(parents=True, exist_ok=True)
        # The exercised screens contain only application diagnostics and our
        # credential-free fixture names; no raw config, manifests or journal.
        Path(args.output).write_text("\n--- next PTY session ---\n".join(t.text() for t in terminals))
        for item in terminals:
            item.cleanup()


if __name__ == "__main__":
    try:
        main()
    except (AssertionError, OSError) as exc:
        print(str(exc), file=sys.stderr)
        sys.exit(1)
