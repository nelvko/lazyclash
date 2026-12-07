#!/usr/bin/env python3
"""Real Linux TUI + isolated systemd/Mihomo terminal-proxy acceptance.

Requires an existing local Mihomo binary. Uses random service name, temporary
HOME/config/cache/data, and removes only its own temporary systemd link.
"""
import argparse
import fcntl
import importlib.util
import json
import os
from pathlib import Path
import re
import shlex
import signal
import socket
import shutil
import struct
import subprocess
import tempfile
import termios
import threading
import time
from http.server import BaseHTTPRequestHandler, HTTPServer

from e2e_instance import UserInstance

import pty_driver as VT


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(filename))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


HOOKS = load('shell_hooks', 'shell-integration-pty.py')


class Terminal(HOOKS.Shell):
    def __init__(self, name, env, output):
        self.output = output
        self.screen = VT.Screen(160, 60)
        super().__init__(name, env)
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack('HHHH', 60, 160, 0, 0))
        os.kill(self.pid, signal.SIGWINCH)

    def read_for(self, duration):
        data = super().read_for(duration)
        self.screen.feed(data)
        return data

    def wait(self, text, timeout=20):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            self.read_for(.05)
            if text in self.screen.text():
                return
        raise AssertionError('missing '+text+'\n'+self.screen.text())

    def toggle(self, command, label, initial_state=None):
        os.write(self.fd, (command+'\n').encode())
        state = initial_state or ('● On' if label == 'Disable' else '○ Off')
        column, row = self.wait_terminal_state(state)
        (self.output/('network-'+label.lower()+'.txt')).write_text(self.screen.text())
        os.write(self.fd, f'\x1b[<0;{column+1};{row+1}M\x1b[<0;{column+1};{row+1}m'.encode())
        saved = '○ Off' if label == 'Disable' else '● On'
        self.wait_terminal_state('◌ Activation needed' if initial_state else saved)
        os.write(self.fd, b'q')
        self.read_for(.7)

    def wait_terminal_state(self, state):
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            self.read_for(.05)
            if self.screen.synchronized:
                continue
            # This terminal uses columns. A long state starts to the left of its heading.
            for x, y in self.screen.text_positions('Terminal proxy'):
                center = 2*x + VT.cell_width('Terminal proxy')
                for col, row in self.screen.text_positions(state, first_row=y+1, last_row=y+2):
                    if abs(2*col + VT.cell_width(state) - center) <= 1:
                        return col, row
        raise AssertionError('Terminal proxy did not show '+state+'\n'+self.screen.text())


def check_authenticated_client(term, port):
    class Origin(BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b'proxied')

        def log_message(self, *args):
            pass

    with HTTPServer(('127.0.0.1', 0), Origin) as origin:
        thread = threading.Thread(target=origin.serve_forever)
        thread.start()
        try:
            url = f'http://127.0.0.1:{origin.server_port}/'
            curl = shlex.join(['curl', '-qfsS', '--max-time', '5', '--noproxy', '', '-w', ' %{remote_port}', url])
            # curl uses http_proxy for the first request and ALL_PROXY for the second.
            # The peer port proves that both authenticated requests traversed Mihomo.
            for command in [curl, 'env -u http_proxy -u HTTP_PROXY '+curl]:
                term.command(f'test "$({command})" = "proxied {port}"')
        finally:
            origin.shutdown()
            thread.join()


def check_new_terminal_default(shell, env, command, run, argv, port, instance):
    def click(term, point):
        x, y = point
        os.write(term.fd, f'\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m'.encode())
        term.read_for(.2)

    def default(term, old, new):
        os.write(term.fd, (command+'\n').encode())
        term.wait('● Running')
        click(term, term.screen.setting_control('Network Settings', 'Edit'))
        term.wait('Enter Terminal proxy settings')
        os.write(term.fd, b'\r')
        label = ' Enable in new terminals'
        term.wait(old+label)
        click(term, term.screen.require_text(old+label))
        term.wait(new+label)
        click(term, term.screen.require_text('Save'))
        term.wait('Enter Terminal proxy settings')
        os.write(term.fd, b'\x1b')
        term.read_for(.2)
        os.write(term.fd, b'q')
        term.read_for(.5)

    def fresh():
        term = Terminal('bash', env, shell.output)
        # Read the installed .bashrc through the normal interactive startup path.
        os.write(term.fd, b'exec bash --noprofile -i\n')
        term.read_for(.6)
        return term

    def off(term, status):
        os.write(term.fd, (command+'\n').encode())
        term.wait(status)
        click(term, term.screen.require_text(status))
        term.wait_terminal_state('○ Off')
        os.write(term.fd, b'q')
        term.read_for(.5)

    default(shell, '[ ]', '[x]')
    shell.command('test "$HTTPS_PROXY" = corporate')
    auth_command = instance.fixture('settings', 'proxy-auth')
    def change_password():
        run(auth_command, input=json.dumps({'fixture@user': os.urandom(12).hex()+" /:@%'"}))

    change_password()
    authenticated = fresh()
    try:
        check_authenticated_client(authenticated, port)
        authenticated.toggle(command, 'Disable')
        authenticated.command('test "$HTTPS_PROXY" = corporate')
        authenticated.toggle(command, 'Enable')
        check_authenticated_client(authenticated, port)
        change_password()
        authenticated.command(':')
        check_authenticated_client(authenticated, port)
        print('PASS default and explicit authenticated HTTP/SOCKS, same-port password rotation and restoration')
    finally:
        authenticated.close()
    run(auth_command, input='{}')
    run(argv+['stop'])
    waiting = fresh()
    cancelled = fresh()
    try:
        for term in (waiting, cancelled):
            term.command('test "$HTTPS_PROXY" = corporate && test "${all_proxy+x}" != x')
        # Two command round trips include the intervening prompt hook. A busy
        # manager used to hold that prompt for the entire one-second deadline.
        with (instance.home / '.lock').open('rb') as manager_lock:
            fcntl.flock(manager_lock, fcntl.LOCK_EX)
            time.sleep(1.05)  # The first waiting prompt is eligible to probe again.
            start = time.monotonic()
            for _ in range(3):
                waiting.command('test "$HTTPS_PROXY" = corporate')
            elapsed = time.monotonic() - start
            assert elapsed < .8, f'busy manager blocked terminal prompts for {elapsed:.3f}s'
            print(f'PASS three prompts while manager is locked: {elapsed:.3f}s')
        off(cancelled, 'Waiting for proxy')
        run(argv+['start'])
        waiting.command(':')  # The first prompt after the listener becomes ready.
        waiting.command(f'test "$HTTPS_PROXY" = http://127.0.0.1:{port}')
        cancelled.command(':')
        cancelled.command('test "$HTTPS_PROXY" = corporate')
        active = fresh()
        try:
            active.command(f'test "$HTTPS_PROXY" = http://127.0.0.1:{port}')
        finally:
            active.close()
        default(shell, '[x]', '[ ]')
        waiting.command(f'test "$HTTPS_PROXY" = http://127.0.0.1:{port}')
        disabled = fresh()
        try:
            disabled.command('test "$HTTPS_PROXY" = corporate')
        finally:
            disabled.close()
        waiting.command('export NO_PROXY=edited; unset all_proxy')
        off(waiting, 'Customized variables')
        waiting.command('test "$HTTPS_PROXY" = corporate && test "$NO_PROXY" = edited && test "${all_proxy+x}" != x')
    finally:
        waiting.close()
        cancelled.close()


def port():
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        return sock.getsockname()[1]


def main():
    import test_artifacts

    parser = argparse.ArgumentParser()
    parser.add_argument('--binary', required=True)
    parser.add_argument('--mihomo', required=True)
    parser.add_argument('--new-terminal-default', action='store_true', help='Exercise default-on startup, override, delayed listener and restoration')
    parser.add_argument('--missing-reference', action='store_true', help='Start with a valid Bash hook and a missing .bashrc loading block')
    test_artifacts.run_pty(parser, run_suite)


def run_suite(args, parser):
    binary = str(Path(args.binary).resolve())
    output = Path(args.output).resolve()
    output.mkdir(parents=True, exist_ok=True)
    result = {}
    with tempfile.TemporaryDirectory(prefix='lazyclash-shell-tui-') as root:
        root = Path(root)
        env = HOOKS.env_for(root, binary)
        actual_config = Path(os.environ.get('XDG_CONFIG_HOME', str(Path.home()/'.config')))
        integration_dir = actual_config/'lazyclash/shell'
        assert not integration_dir.exists(), 'use a VM without an existing Shell Integration installation'
        # systemd reads the actual user unit search path. Shell startup files
        # remain in temporary HOME; only our own new integration subdir is used.
        env['XDG_CONFIG_HOME'] = str(actual_config)
        env.update(LANG='C.UTF-8', LC_ALL='C.UTF-8', TERM='xterm-256color',
                   XDG_DATA_HOME=str(root/'data'))
        name = 'lazyclash-mihomo'
        home = root/'data'/'lazyclash'
        instance = UserInstance(binary, home, name)
        argv = [str(binary), '--lang', 'en']
        unit = Path(env['XDG_CONFIG_HOME'])/'systemd/user'/(name+'.service')
        actual_config = Path(os.environ.get('XDG_CONFIG_HOME', str(Path.home()/'.config')))
        link = actual_config/'systemd/user'/(name+'.service')
        assert not unit.exists() and not unit.is_symlink(), 'use a VM without an existing lazyclash unit'
        shell = None
        def run(parts, **kw):
            completed = subprocess.run(parts, env=env, capture_output=True, text=True, timeout=60, **kw)
            if completed.returncode:
                raise AssertionError(str(parts)+'\n'+completed.stdout+completed.stderr)
            return completed.stdout
        try:
            run(argv+['install', '--bin', str(Path(args.mihomo).resolve())])
            run(['systemctl', '--user', 'daemon-reload'])
            mixed = port()
            run(instance.fixture('settings', 'ports', '--mixed-port', str(mixed)))
            run(argv+['start'])
            if args.new_terminal_default:
                env['HTTPS_PROXY'] = 'corporate'
                shell = Terminal('bash', env, output)
                check_new_terminal_default(shell, env, shlex.join(argv), run, argv, mixed, instance)
                print('PASS new terminal default, delayed endpoint, session override, restoration and independent sessions')
                return
            shell = Terminal('bash', env, output)
            shell.command("export http_proxy='original-lower' HTTP_PROXY='original-upper'; unset https_proxy HTTPS_PROXY all_proxy ALL_PROXY no_proxy NO_PROXY")
            command = shlex.join(argv)
            if args.missing_reference:
                rc, profile = root/'.bashrc', root/'.profile'
                rc.write_text('# user bashrc\n')
                profile.write_text('# user profile\n')
                shell.command(shlex.quote(binary)+' __shell install')
                profile_before = profile.read_bytes()
                rc.write_text('# user replaced bashrc\n')
            start = len(shell.transcript)
            shell.toggle(command, 'Enable', '○ Needs repair' if args.missing_reference else '○ Not set up')
            if args.missing_reference:
                assert rc.read_text().startswith('# user replaced bashrc\n') and rc.read_text().count('# >>> lazyclash') == 1
                assert profile.read_bytes() == profile_before
                result['missing_reference_repaired'] = True
            first_exit = bytes(shell.transcript[start:])
            assert b'Run once in this terminal:' in first_exit, first_exit[-3000:]
            assert first_exit.rfind(b'Run once in this terminal:') > first_exit.rfind(b'\x1b[?1049l'), 'notice printed before alternate screen restored'
            script = Path(env['XDG_CONFIG_HOME'])/'lazyclash/shell/bash.sh'
            shell.command('source '+shlex.quote(str(script))+f'; test "$http_proxy" = http://127.0.0.1:{mixed} && test "$HTTP_PROXY" = "$http_proxy" && test "$all_proxy" = socks5h://127.0.0.1:{mixed}')
            status = shell.command(shlex.quote(binary)+' __shell status --json')
            assert '"state":"on"' in status and '"pending":false' in status, status
            result['first_source_immediate'] = True
            curl = shell.command("curl -v -I --max-time 30 https://github.com", timeout=40)
            (output/'curl.txt').write_text(curl)
            assert 'CONNECT github.com:443' in curl and re.search(r'HTTP/[12](?:\.\d)? 200', curl), curl
            result['curl_github_via_mihomo'] = True
            newer = port()
            shell.command(shlex.join(instance.fixture('settings','ports','--mixed-port',str(newer),'--restart')),timeout=40)
            shell.command(f'test "$http_proxy" = http://127.0.0.1:{newer}')
            result['committed_port_sync'] = True
            shell.toggle(command, 'Disable')
            shell.command('test "$http_proxy" = original-lower && test "$HTTP_PROXY" = original-upper && test "${https_proxy+x}" != x && test "${all_proxy+x}" != x')
            result['tui_disable_restores_original'] = True
            # A SIGKILL during a later TUI leaves the already applied shell state intact.
            shell.toggle(command, 'Enable')
            child_text = shell.command('printf "LC_OWNER:%s\\n" "$$"')
            tui_before = len(shell.transcript)
            os.write(shell.fd,(command+'\n').encode()); shell.wait('Terminal proxy'); shell.read_for(.3)
            children = Path(f'/proc/{shell.pid}/task/{shell.pid}/children').read_text().split()
            tui_pid = next(int(pid) for pid in children if Path(f'/proc/{pid}/exe').resolve()==Path(binary))
            os.kill(tui_pid,signal.SIGKILL)
            # SIGKILL cannot restore terminal modes. This is an acceptance driver reset.
            shell.read_for(.2); os.write(shell.fd,b'stty sane\n'); shell.read_for(.2)
            shell.command(f'test "$http_proxy" = http://127.0.0.1:{newer}')
            result['tui_sigkill_retains_applied_proxy'] = True
            assert bytes(shell.transcript[start:]).count(b'Run once in this terminal:') == 1, 'first activation notice repeated'
            # Uninstall must return, allowing the shell prompt to restore before cleanup.
            shell.command(shlex.quote(binary)+' __shell uninstall')
            shell.read_for(.7)
            shell.command('test "$http_proxy" = original-lower && test "$HTTP_PROXY" = original-upper')
            deadline=time.monotonic()+5
            while script.exists() and time.monotonic()<deadline:
                time.sleep(.1)
            assert not script.exists(), 'uninstall worker did not complete'
            result['uninstall_restores_before_cleanup'] = True
        finally:
            if shell:
                (output/'terminal.ansi').write_bytes(shell.transcript)
                (output/'terminal.txt').write_text(shell.screen.text())
                shell.close()
            subprocess.run(argv+['stop'],env=env,capture_output=True,timeout=30)
            # The random unit is ours even if the app's verification reports a
            # test failure; ensure no test process survives cleanup.
            subprocess.run(['systemctl','--user','stop',name+'.service'],capture_output=True,timeout=30)
            subprocess.run(argv+['uninstall'],env=env,capture_output=True,timeout=30)
            if link.is_symlink() and link.resolve()==unit.resolve():
                link.unlink()
            subprocess.run(['systemctl','--user','daemon-reload'],capture_output=True,timeout=30)
            if unit.exists(): unit.unlink()
            subprocess.run(['systemctl','--user','daemon-reload'],capture_output=True,timeout=30)
            if integration_dir.exists(): shutil.rmtree(integration_dir)
        (output/'result.json').write_text(json.dumps(result,indent=2)+'\n')
        print(json.dumps(result))


if __name__=='__main__':
    main()
