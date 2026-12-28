"""Run against freshly built binaries in PATH. No external account access."""
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.request


def start():
    proc = subprocess.Popen(["fizz-server", "--simulate", "--listen", address])
    try:
        for _ in range(100):
            if proc.poll() is not None:
                raise RuntimeError("server exited")
            try:
                with urllib.request.urlopen(url + "/healthz", timeout=1):
                    return proc
            except OSError:
                time.sleep(.05)
        raise RuntimeError("server did not start")
    except BaseException:
        stop(proc)
        raise


def stop(proc):
    if proc.poll() is None:
        proc.terminate()
    proc.wait(timeout=5)


def call(user, command, ok=True, invite=None):
    args = ["fizz", *command.split(), "--json"]
    env = dict(os.environ, FIZZ_URL=url, FIZZ_HOME=str(Path.cwd() / user))
    r = subprocess.run(args, env=env, input=invite, capture_output=True, timeout=5)
    assert (r.returncode == 0) == ok, (user, command, r.stderr)
    if invite:
        assert invite.strip() not in r.stdout + r.stderr
    if ok and r.stdout:
        return json.loads(r.stdout)


def admin(cmd, ok=True):
    return call("admin", cmd, ok)


def member(cmd, ok=True):
    return call("member", cmd, ok)


def status():
    return admin("status")["Status"][0]


def walk():
    global server
    for user in ("admin", "member"):
        invite = Path(user + ".key").read_bytes()
        call(user, "login", invite=invite)
        call(user, "login", False, invite)
        for cmd in ("connect x", "connect immich", "config sync --source likes --enabled",
                    "config sync --source bookmarks --enabled",
                    "config album --album Artwork --enabled --confirm", "sync", "sync"):
            call(user, cmd)
    assert len(admin("list")["Items"]) == 5
    assert len(admin("show 101")["Items"][0]["Sources"]) == 2
    assert status()["Inferences"] == 3
    member("list --user admin", False)
    admin("list --user member", False)
    member("config delegate --enabled")
    assert len(admin("list --user all")["Items"]) == 10
    admin("config cleanup --enabled --confirm --user member", False)
    admin("approve 101 --user member")
    assert member("status")["Status"][0]["Removals"] == 0
    member("config delegate --disabled")
    admin("show 101 --user member", False)
    admin("approve --all --dry-run", False)
    assert len(admin("approve --all --user me --dry-run")["Items"]) == 3
    assert status()["Uploads"] == 0
    admin("config cleanup --enabled --confirm")
    admin("approve 101")
    admin("approve 102")
    assert status()["Assets"] == 1 and status()["Removals"] == 3
    assert admin("show 101")["Items"][0]["Files"][0]["Asset"] != member("show 101")["Items"][0]["Files"][0]["Asset"]
    admin("simulate tag")
    admin("approve 103", False)
    files = admin("show 103")["Items"][0]["Files"]
    assert files[0]["Verified"] and not files[1]["Verified"] and files[1]["Label"] == "NSFW"
    assert status()["Removals"] == 3
    uploads = status()["Uploads"]
    stop(server)
    shutil.copy2("fizz.db", "snapshot.db")
    Path("fizz.db").rename("original.db")
    shutil.copy2("snapshot.db", "fizz.db")
    server = start()
    admin("pause")
    admin("retry 103", False)
    admin("resume")
    admin("simulate album")
    admin("retry 103", False)
    admin("simulate cleanup")
    admin("retry 103", False)
    assert admin("show 103")["Items"][0]["State"] == "cleanup-pending"
    admin("retry 103")
    assert status()["Uploads"] == uploads and status()["Inferences"] == 3
    assert status()["Removals"] == 4
    admin("approve 104", False)
    admin("label 104 SFW --file 1")
    admin("config cleanup --disabled")
    admin("approve 104")
    admin("approve 105", False)
    admin("dismiss 105")
    assert status()["Removals"] == 4
    admin("simulate private 101")
    assert status()["Assets"] == 3
    admin("simulate deleted 102")
    admin("simulate edited 103")
    assert status()["Assets"] == 1
    assert member("status")["Status"][0]["Assets"] == 1
    member("config cleanup --enabled --confirm")
    member("simulate cleanup")
    member("approve 102", False)
    member("config cleanup --disabled")
    member("config cleanup --enabled --confirm")
    member("retry 102", False)
    assert member("status")["Status"][0]["Removals"] == 0
    member("disconnect x")
    member("sync", False)
    member("disconnect immich")
    admin("disconnect immich")
    admin("disconnect x")
    for cmd in ("status", "list", "show 104"):
        subprocess.run(["fizz", *cmd.split()], check=True,
                       env=dict(os.environ, FIZZ_URL=url, FIZZ_HOME=str(Path.cwd() / "admin")))
    print("PASS two users, grants, overlap, labels, dedup, retry, restart, opt-out, reconciliation")


with tempfile.TemporaryDirectory() as workspace:
    previous = Path.cwd()
    os.chdir(workspace)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        address = "127.0.0.1:" + str(sock.getsockname()[1])
    url = "http://" + address
    for account in ("admin", "member"):
        subprocess.run(["fizz-server", "--invite", account, "--out", account + ".key"], check=True)
    server = start()
    try:
        walk()
    finally:
        stop(server)
        os.chdir(previous)
