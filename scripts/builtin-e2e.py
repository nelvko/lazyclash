#!/usr/bin/env python3
"""Run the packaged core manager in an otherwise unused, non-systemd Alpine VM.

As root, pass the directory containing lazyclash, lazyclash-fixture and mihomo.
Optionally include mihomo-old for a real version update. SSH stays on loopback
and uses a one-time account and key. The host TUN checks use local HTTP and DNS
servers and snapshot just the reserved resources and the unrelated test rule.
"""
import argparse
from contextlib import ExitStack
import hashlib
import http.client
import importlib.util
import json
import os
from pathlib import Path
import pwd
import shlex
import shutil
import signal
import socket
import socketserver
import subprocess
import tempfile
import threading
import time
import uuid

from pty_driver import Terminal


def module(filename):
    path = Path(__file__).with_name(filename + ".py")
    spec = importlib.util.spec_from_file_location(filename.replace("-", "_"), path)
    imported = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(imported)
    return imported


scopes = module("service-scopes-e2e")
core_switch = module("core-toggle-e2e").core_switch
run, wait = scopes.run, scopes.wait


def report(message):
    print(message, flush=True)


class SSH:
    """One real login per command, using an account owned by this run only."""

    def __init__(self, temp, stack):
        self.user = "lcz" + uuid.uuid4().hex[:10]
        self.home = temp / "user"
        run(["adduser", "-D", "-h", self.home, self.user])
        stack.callback(run, ["deluser", self.user])
        # A new Alpine account has a locked password. Only a public key can
        # authenticate to this loopback-only sshd. Set a random, undisclosed hash.
        result = subprocess.run(["chpasswd"], input=(self.user+":"+uuid.uuid4().hex+"\n").encode(),
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        result.check_returncode()
        private = temp / "keys"
        private.mkdir(mode=0o700)
        for key in ("host", "client"):
            run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", private / key])
        keyfile = self.home / ".ssh" / "authorized_keys"
        keyfile.parent.mkdir(mode=0o700)
        shutil.copyfile(private / "client.pub", keyfile)
        uid, gid = pwd.getpwnam(self.user).pw_uid, pwd.getpwnam(self.user).pw_gid
        for path in (keyfile.parent, keyfile):
            os.chown(path, uid, gid)
        keyfile.chmod(0o600)
        port = scopes.available_port()
        conf = private / "sshd_config"
        conf.write_text(f"ListenAddress 127.0.0.1\nPort {port}\nHostKey {private}/host\n"
                        f"PidFile {private}/pid\nAllowUsers {self.user}\nAuthorizedKeysFile .ssh/authorized_keys\n"
                        "AuthenticationMethods publickey\nPasswordAuthentication no\n"
                        "KbdInteractiveAuthentication no\nPermitRootLogin no\nUsePAM no\n"
                        "AllowTcpForwarding no\nX11Forwarding no\n")
        proc = subprocess.Popen([shutil.which("sshd"), "-D", "-e", "-f", conf],
                                stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        def stop():
            proc.terminate()
            proc.wait(timeout=5)
            proc.stderr.close()
        stack.callback(stop)
        host_key = (private / "host.pub").read_text().split()
        known = private / "known_hosts"
        known.write_text(f"[127.0.0.1]:{port} {host_key[0]} {host_key[1]}\n")
        self.ssh = ["ssh", "-F", "/dev/null", "-i", str(private / "client"), "-p", str(port),
                    "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "LogLevel=ERROR",
                    "-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile=" + str(known),
                    "-o", "ConnectTimeout=2"]
        self.host = self.user + "@127.0.0.1"
        def connected():
            if proc.poll() is not None:
                raise RuntimeError(proc.stderr.read().decode())
            return run(self.command(["true"]), success=None).returncode == 0
        wait(connected, timeout=10)

    def command(self, argv, tty=False):
        return self.ssh + (["-tt"] if tty else []) + [self.host, shlex.join(map(str, argv))]


class Instance:
    def __init__(self, bindir, name, home, ssh=None):
        self.name, self.home, self.ssh = name, home, ssh
        self.product = bindir / "lazyclash"
        self.fixture = bindir / "lazyclash-fixture"
        self.data = self.home / "installation"

    def command(self, *args, fixture=False, tty=False):
        if fixture:
            argv = [self.fixture, "--home", self.home, "--service-name", self.name, "--product-paths", *args]
        else:
            argv = [self.product, "--lang", "en", *args]
        return self.ssh.command(argv, tty) if self.ssh else list(map(str, argv))

    def cli(self, *args, success=True):
        return run(self.command(*args), success=success)

    def use(self, *args, success=True):
        return run(self.command(*args, fixture=True), success=success)

    def status(self):
        return json.loads(self.cli("status", "--json").stdout)

    def ready(self):
        status = self.status()
        return status if status["Service"]["Active"] and not status["ServiceError"] and not status["APIError"] else None

    def assert_identity(self, tun=False):
        s = self.ready()
        assert s, "Expected a ready managed Mihomo instance"
        svc = s["Service"]
        pid, watch = svc["PID"], svc["supervisor_pid"]
        assert pid > 1 and watch > 1 and pid != watch
        assert Path(f"/proc/{watch}/comm").read_text().strip() == "lazyclash-watch"
        assert Path(f"/proc/{pid}/exe").resolve() == (self.data / "mihomo").resolve()
        values = dict(line.split(":", 1) for line in Path(f"/proc/{pid}/status").read_text().splitlines() if ":" in line)
        assert int(values["PPid"]) == watch
        uid = int(values["Uid"].split()[0])
        assert uid > 0 and (not self.ssh or uid == pwd.getpwnam(self.ssh.user).pw_uid)
        assert int(values["CapEff"], 16) == ((1 << 12) | (1 << 13) if tun else 0)
        assert s["Capabilities"]["backend"] == "builtin"
        assert not s["Capabilities"]["autostart"]["supported"]
        assert (s["Capabilities"]["scope"], s["Capabilities"]["tun"]["supported"]) == (("user", False) if self.ssh else ("system", True))
        return pid, watch

    def cleanup(self):
        if not self.data.exists():
            return
        self.cli("stop")
        self.cli("uninstall")
        assert not self.data.exists()
        shutil.rmtree(self.home)


def install(instance, binaries, old=None):
    assert not instance.home.exists(), "Refusing to replace an existing instance"
    initial = old or binaries / "mihomo"
    preview = instance.cli("install", "--bin", initial, "--dry-run")
    assert json.loads(preview.stdout)["Backend"] == "builtin" and b"Built-in supervisor" in preview.stderr
    instance.cli("install", "--bin", initial)
    assert not instance.status()["Service"]["Active"]
    mixed = scopes.available_port()
    instance.use("settings", "ports", "--mixed-port", str(mixed))
    return mixed


def serve(stack, cls, handler):
    server = cls(("0.0.0.0", 0), handler)
    server.daemon_threads = True
    stack.callback(server.server_close)
    stack.callback(server.shutdown)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server


def apply_profile(instance, path):
    instance.use("profile", "add", path, "--name", "e2e")
    profiles = json.loads(instance.use("profile", "list").stdout)
    pid = next(p["id"] for p in profiles if p["name"] == "e2e")
    instance.use("profile", "apply", pid)


def request(host, port, target):
    conn = http.client.HTTPConnection(host, port, timeout=5)
    try:
        conn.request("GET", target)
        assert conn.getresponse().read() == b"lazyclash-scope-fixture\n"
    finally:
        conn.close()


def check_tun_http_dns(fixture, dns):
    request("203.0.113.77", 80, "/through-tun")
    assert "203.0.113.77:80" in fixture.connects
    packet = bytes.fromhex("123401000001000000000000") + b"\x05probe\x07invalid\x00\x00\x01\x00\x01"
    with socket.socket(type=socket.SOCK_DGRAM) as conn:
        conn.settimeout(8)
        conn.sendto(packet, ("203.0.113.53", 53))
        reply, _ = conn.recvfrom(4096)
        assert reply[:2] == packet[:2] and socket.inet_aton("203.0.113.77") in reply
    assert dns.queries > 0


def check_rejected_candidate(instance, binaries, port, target):
    # The official candidate answers -v normally. Inject an invalid document
    # only into its -t invocation, without touching the running configuration.
    candidate = binaries / "reject-config"
    candidate.write_text("#!/bin/sh\n"
                         "if [ \"$1\" = -t ]; then export CLASH_CONFIG_STRING='invalid: ['; fi\n"
                         f"exec {shlex.quote(str(binaries / 'mihomo'))} \"$@\"\n")
    candidate.chmod(0o755)
    pids = instance.assert_identity()
    before = instance.ready()
    generation = (instance.data / "current").readlink()
    digest = hashlib.sha256((instance.data / "mihomo").read_bytes()).digest()
    result = instance.cli("install", "--bin", candidate, "--reinstall", success=False)
    assert b"configuration validation failed" in result.stderr
    after = instance.ready()
    assert after["Version"] == before["Version"] and after["RunningVersion"] == before["RunningVersion"]
    assert instance.assert_identity() == pids and generation == (instance.data / "current").readlink()
    assert digest == hashlib.sha256((instance.data / "mihomo").read_bytes()).digest()
    request("127.0.0.1", port, target)
    report("Rejected real candidate config validation left the installed binary, generation, live PIDs, controller and proxy intact")


def owned_processes(instance):
    uid = pwd.getpwnam(instance.ssh.user).pw_uid
    core_path = instance.data / "mihomo"
    cores, supervisors = set(), set()
    for proc in Path("/proc").glob("[0-9]*"):
        try:
            if proc.stat().st_uid != uid:
                continue
            if (proc / "exe").readlink() == core_path:
                cores.add(int(proc.name))
            if ((proc / "comm").read_text().strip() == "lazyclash-watch"
                    and os.fsencode(instance.home) in (proc / "cmdline").read_bytes().split(b"\x00")):
                supervisors.add(int(proc.name))
        except (FileNotFoundError, ProcessLookupError):
            continue
    return cores, supervisors


def check_failed_upgrade(instance, binaries, port, target):
    old = instance.ready()
    assert old["Version"] == old["RunningVersion"]
    old_generation = (instance.data / "current").readlink()
    bin_path = instance.data / "mihomo"
    old_digest = hashlib.sha256(bin_path.read_bytes()).digest()
    journal = instance.home / "core-pending.json"
    candidate = binaries / "upgrade-candidate"
    launched = instance.home / "test-candidate-ran"
    next_version = binaries / "mihomo"
    for interrupt in (False, True):
        # -v and -t invoke the official binary. The startup-only failure or
        # pause occurs after publication, alongside a real pending journal.
        startup = "exec sleep 30" if interrupt else "exit 23"
        candidate.write_text("#!/bin/sh\ncase \"$1\" in\n"
                             f"  -v|-t) exec {shlex.quote(str(next_version))} \"$@\" ;;\n"
                             f"esac\n: > {shlex.quote(str(launched))}\n{startup}\n")
        candidate.chmod(0o755)
        command = instance.command("upgrade-local", candidate, fixture=True)
        with subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as upgrading:
            wait(launched.exists, timeout=20)
            assert journal.is_file() and (instance.data / "current").readlink() != old_generation
            assert hashlib.sha256(bin_path.read_bytes()).digest() == hashlib.sha256(candidate.read_bytes()).digest()
            if interrupt:
                # Identify the fixture driving this one upgrade, then kill
                # through its pidfd. Leave the core and supervisor untouched.
                managers = []
                for proc in Path("/proc").glob("[0-9]*"):
                    try:
                        if ((proc / "exe").readlink() == instance.fixture
                                and (proc / "cmdline").read_bytes().split(b"\x00")[-3:-1] == [b"upgrade-local", os.fsencode(candidate)]):
                            managers.append(int(proc.name))
                    except (FileNotFoundError, ProcessLookupError):
                        continue
                assert len(managers) == 1
                with os.fdopen(os.pidfd_open(managers[0]), "rb", buffering=0) as pidfd:
                    signal.pidfd_send_signal(pidfd.fileno(), signal.SIGKILL)
            _, stderr = upgrading.communicate(timeout=45)
            assert upgrading.returncode != 0
            if interrupt:
                assert journal.exists()
                # Explicit Stop must win over the interrupted upgrade's
                # recorded restart intent. The restored core can start later.
                instance.cli("stop")
                assert owned_processes(instance) == (set(), set())
                assert not instance.status()["Service"]["Active"]
                instance.cli("start")
            else:
                assert b"attempting rollback" in stderr
        restored = instance.ready()
        assert restored and restored["Version"] == restored["RunningVersion"] == old["Version"]
        pid, watch = instance.assert_identity()
        assert owned_processes(instance) == ({pid}, {watch})
        assert (instance.data / "current").readlink() == old_generation
        assert hashlib.sha256(bin_path.read_bytes()).digest() == old_digest
        assert not journal.exists() and not list(instance.data.glob("core-backup-*"))
        request("127.0.0.1", port, target)
        launched.unlink()
    report("Post-publication startup failure restored the previous binary, generation, running API and HTTP proxy; interrupted upgrade honored Stop, cleared its journal and restarted exactly one core and supervisor")


def resources_released(instance):
    digest = hashlib.sha256(instance.name.encode()).digest()
    interface = "lc" + digest[:6].hex()
    table = 100000 + int.from_bytes(digest[:4], "big") % 1000000
    first_rule = 10000 + (int.from_bytes(digest[4:8], "big") % 1000) * 11
    if any(link["ifname"] == interface for link in json.loads(run(["ip", "-j", "link", "show"]).stdout)):
        return False
    for family in ("-4", "-6"):
        rules = json.loads(run(["ip", "-j", family, "rule", "show"]).stdout)
        routes = json.loads(run(["ip", "-j", family, "route", "show", "table", "all"]).stdout)
        if any(first_rule <= int(rule.get("priority", -1)) <= first_rule + 10 for rule in rules):
            return False
        if any(str(route.get("table", "")) == str(table) for route in routes):
            return False
    claims = Path("/run/lazyclash").glob("netns-*.json")
    for path in claims:
        try:
            if json.loads(path.read_text()).get("Service") == instance.name:
                return False
        except FileNotFoundError:
            # The cleanup hook can unlink the claim while scanning.
            continue
    return True


def kill_before_ready(instance):
    """Catch the real core after exec and before the supervisor declares readiness."""
    state_path = instance.home / "builtin-service/state.json"
    product = (instance.data / "mihomo").resolve()
    proc = subprocess.Popen(instance.command("start"), stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    try:
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            record = json.loads(state_path.read_text())
            core = record["core"].get("pid", 0)
            if record["state"] == "activating" and core and Path(f"/proc/{core}/exe").resolve() == product:
                # Hold this exact process while checking that TUN has not reached ready.
                with os.fdopen(os.pidfd_open(core), "rb", buffering=0) as pidfd:
                    signal.pidfd_send_signal(pidfd.fileno(), signal.SIGSTOP)
                    try:
                        claims = [json.loads(p.read_text()) for p in Path("/run/lazyclash").glob("netns-*.json")]
                        assert any(c["Service"] == instance.name and not c["Ready"] for c in claims)
                        signal.pidfd_send_signal(pidfd.fileno(), signal.SIGKILL)
                    finally:
                        try:
                            signal.pidfd_send_signal(pidfd.fileno(), signal.SIGCONT)
                        except ProcessLookupError:
                            pass
                break
            time.sleep(0.001)
        else:
            raise AssertionError("Did not observe a pre-ready core")
        wait(lambda: resources_released(instance))
        wait(instance.ready, timeout=30)
    finally:
        proc.communicate(timeout=40)


def exercise(args, temp, stack):
    binpath = temp / "bin"
    binpath.mkdir(mode=0o755)
    for binary in ("lazyclash", "lazyclash-fixture", "mihomo", "mihomo-old"):
        source = args.binaries / binary
        if binary == "mihomo-old" and not source.exists():
            continue
        shutil.copy(source, binpath / binary)
        (binpath / binary).chmod(0o755)
    token = uuid.uuid4().hex[:10]
    ssh = SSH(temp, stack)
    user = Instance(binpath, "lazyclash-mihomo", ssh.home / ".local/share/lazyclash", ssh)
    root = Instance(binpath, "lazyclash-mihomo", Path("/var/lib/lazyclash/lazyclash-mihomo"))
    assert not root.home.exists(), "Dedicated system instance path is already in use"
    root_identity = "lc-" + hashlib.sha256(root.name.encode()).hexdigest()[:12]
    try:
        pwd.getpwnam(root_identity)
    except KeyError:
        def remove_identity():
            try:
                pwd.getpwnam(root_identity)
            except KeyError:
                return
            run(["deluser", root_identity])
        stack.callback(remove_identity)
    else:
        raise RuntimeError("Dedicated system identity already exists")
    stack.callback(user.cleanup)
    stack.callback(root.cleanup)
    fixture = serve(stack, socketserver.ThreadingTCPServer, scopes.HTTPFixture)
    dns = serve(stack, socketserver.ThreadingUDPServer, scopes.DNSFixture)
    fixture.connects, dns.queries = [], 0
    default = json.loads(run(["ip", "-j", "-4", "route", "get", "203.0.113.77"]).stdout)[0]
    addr = default["prefsrc"]
    profile = temp / "fixture.yaml"
    profile.write_text(f"dns:\n  enable: true\n  enhanced-mode: redir-host\n  nameserver: [udp://{addr}:{dns.server_address[1]}]\n"
                       f"proxies:\n  - name: fixture\n    type: http\n    server: {addr}\n    port: {fixture.server_address[1]}\n"
                       'proxy-groups:\n  - name: PROXY\n    type: select\n    proxies: [fixture, DIRECT]\nrules: ["MATCH,PROXY"]\n')
    old = binpath / "mihomo-old"
    user_port = install(user, binpath, old if old.exists() else None)
    root_port = install(root, binpath)
    apply_profile(user, profile)
    apply_profile(root, profile)
    terminal = Terminal(user.command(tty=True))
    try:
        terminal.wait("○ Stopped")
        terminal.resize(160, 45)
        terminal.wait("○ Stopped")
        terminal.settle()
        x, y = core_switch(terminal, "○ Stopped")
        terminal.key(f"\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m".encode())
        terminal.wait("● Running")
        terminal.wait("Built-in supervisor (user)")
        assert "systemd" not in terminal.text().lower() and "linger" not in terminal.text().lower()
        if args.evidence:
            (args.evidence / "overview-started-160x45.txt").write_text(terminal.screen.text())
        terminal.exit()
    finally:
        terminal.cleanup()
    root.cli("start")
    user_pids = user.assert_identity()
    root.assert_identity()
    alternate_xdg = ssh.home / "another-xdg"
    changed = run(ssh.command(["env", f"XDG_DATA_HOME={alternate_xdg}", user.product,
                               "install", "--bin", binpath / "mihomo"]), success=False)
    assert b"restore the XDG_DATA_HOME" in changed.stderr and not alternate_xdg.exists()
    assert user.assert_identity() == user_pids
    user.use("tun", "on", "--scope", "host", "--confirm-host", success=False)
    for value in ("enable", "disable"):
        user.use("autostart", value, success=False)
    assert not any(b"linger" in instance.cli("doctor").stdout.lower() for instance in (user, root))
    for port in (user_port, root_port):
        request("127.0.0.1", port, f"http://{addr}:{fixture.server_address[1]}/scope")
    user.use("select", "PROXY", "DIRECT")
    assert next(g for g in user.status()["Groups"] if g["name"] == "PROXY")["now"] == "DIRECT"
    terminal = Terminal(user.command(tty=True))
    try:
        terminal.wait("Built-in supervisor (user)")
        terminal.resize(160, 45)
        terminal.settle()
        terminal.key(b"7")
        terminal.wait("Autostart")
        terminal.wait("Unsupported")
        assert "loginctl" not in terminal.screen.text()
        if args.evidence:
            (args.evidence / "settings-user-160x45.txt").write_text(terminal.screen.text())
        terminal.key(b"1")
        terminal.resize(80, 24)
        terminal.wait("Built-in supervisor (user)")
        if args.evidence:
            (args.evidence / "overview-user-80x24.txt").write_text(terminal.screen.text())
        terminal.exit()
    finally:
        terminal.cleanup()
    assert user.assert_identity() == user_pids, "SSH logout changed process identity"
    report("User and root proxies, real SSH logout/reconnect, PTY settings, node changes, permissions and control API passed")
    os.kill(user_pids[0], signal.SIGKILL)
    wait(lambda: user.ready() and user.status()["Service"]["PID"] != user_pids[0], timeout=30)
    core, watch = user.assert_identity()
    assert core != user_pids[0] and watch == user_pids[1]
    request("127.0.0.1", user_port, f"http://{addr}:{fixture.server_address[1]}/user-restart")
    report("User supervisor restarted the core after SIGKILL and restored private control API and proxy traffic")
    check_rejected_candidate(user, binpath, user_port, f"http://{addr}:{fixture.server_address[1]}/unpublished")
    if old.exists():
        check_failed_upgrade(user, binpath, user_port, f"http://{addr}:{fixture.server_address[1]}/rollback")
        before = user.ready()["RunningVersion"]
        user.cli("install", "--bin", binpath / "mihomo")
        staged = user.ready()
        assert staged["Version"] != before and staged["RunningVersion"] == before
        user.cli("restart")
        assert user.ready()["RunningVersion"] == staged["Version"]
        report(f"User core replacement and restart verified: {before} -> {staged['Version']}")
    # This rule is outside the service's reserved priorities. Verify that each
    # fault path preserves it and delete only the exact rule installed here.
    priority = 48000 + int(token[:4], 16) % 1000
    args_rule = ["priority", str(priority), "from", "192.0.2.127/32", "lookup", "49000"]
    rules = lambda: json.loads(run(["ip", "-j", "-4", "rule", "show"]).stdout)
    assert all(row["priority"] != priority for row in rules())
    run(["ip", "-4", "rule", "add", *args_rule])
    stack.callback(run, ["ip", "-4", "rule", "del", *args_rule])
    witness = next(row for row in rules() if row["priority"] == priority)
    root.use("tun", "on", "--scope", "host", "--confirm-host")
    assert root.ready()["TUNActual"]
    core, watch = root.assert_identity(tun=True)
    check_tun_http_dns(fixture, dns)
    os.kill(core, signal.SIGKILL)
    wait(lambda: resources_released(root))
    ready = wait(lambda: root.ready(), timeout=30)
    assert ready["TUNActual"] and ready["Service"]["PID"] != core and ready["Service"]["supervisor_pid"] == watch
    check_tun_http_dns(fixture, dns)
    assert witness in rules()
    report("Real host TUN HTTP/DNS and SIGKILL of Mihomo: reserved IPv4/IPv6 resources released before restart, unrelated rule retained")
    for both in (False, True):
        core, watch = root.assert_identity(tun=True)
        if both:
            # Freeze the supervisor first so it cannot record or repair the
            # core's death between the two signals.
            os.kill(watch, signal.SIGSTOP)
            os.kill(core, signal.SIGKILL)
        os.kill(watch, signal.SIGKILL)
        root.cli("stop")
        wait(lambda: resources_released(root))
        stopped = root.status()["Service"]
        assert not stopped["Active"] and stopped["PID"] == 0 and not stopped.get("supervisor_pid")
        assert witness in rules()
        root.cli("start")
        root.assert_identity(tun=True)
    # Stop requested during the two-second crash restart delay must suppress respawn.
    core, _ = root.assert_identity(tun=True)
    os.kill(core, signal.SIGKILL)
    root.cli("stop")
    time.sleep(2.2)
    assert resources_released(root) and witness in rules()
    assert not root.status()["Service"]["Active"]
    kill_before_ready(root)
    assert root.ready()["TUNActual"] and witness in rules()
    root.cli("stop")
    assert resources_released(root)
    user.assert_identity()
    report("Supervisor and simultaneous process loss, stop during respawn delay, pre-ready core death, external rule preservation and isolation passed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binaries", type=Path)
    parser.add_argument("--evidence", type=Path)
    args = parser.parse_args()
    if os.geteuid() != 0 or Path("/run/systemd/system").exists() or not Path("/etc/alpine-release").is_file():
        raise SystemExit("Run as root in a dedicated non-systemd Alpine test VM")
    if args.evidence:
        args.evidence.mkdir(mode=0o700, parents=True, exist_ok=True)
    initial_links = json.loads(run(["ip", "-j", "-d", "link", "show"]).stdout)
    assert not any(link.get("linkinfo", {}).get("info_kind") == "tun" for link in initial_links), "Existing TUN interface"
    with tempfile.TemporaryDirectory(prefix="lc-e2e-", dir="/tmp") as path, ExitStack() as stack:
        temp = Path(path)
        temp.chmod(0o755)
        exercise(args, temp, stack)


if __name__ == "__main__":
    main()
