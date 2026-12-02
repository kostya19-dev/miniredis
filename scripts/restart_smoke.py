import argparse
import base64
import json
from pathlib import Path
import re
import selectors
import signal
import socket
import subprocess
import tempfile
import time

parser = argparse.ArgumentParser(description="Check persistence across server restarts")
parser.add_argument("--binary", type=Path, default=Path("miniredis"))
binary = str(parser.parse_args().binary.resolve())

def start(path, interval):
    process = subprocess.Popen([binary, "-addr", "127.0.0.1:0", "-data", str(path), "-save-every", interval],
                               stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True)
    try:
        with selectors.DefaultSelector() as selector:
            selector.register(process.stderr, selectors.EVENT_READ)
            if not selector.select(5):
                raise RuntimeError("server did not become ready")
            line = process.stderr.readline()
        match = re.search(r"listening on 127[.]0[.]0[.]1:(\d+)", line)
        if not match:
            raise RuntimeError(line)
        return process, match.group(1)
    except BaseException:
        process.kill()
        process.wait(timeout=5)
        raise

def command(port, *args):
    result = subprocess.run(["redis-cli", "-2", "-h", "127.0.0.1", "-p", port, "--raw", *args],
                            capture_output=True, text=True, timeout=3, check=True)
    return result.stdout.rstrip("\n")

def stop(process):
    process.send_signal(signal.SIGTERM)
    _, errors = process.communicate(timeout=5)
    assert process.returncode == 0, errors


def wait_for_snapshot(path, key, value):
    deadline = time.monotonic() + 5
    while True:
        try:
            snap = json.loads(path.read_text())
            values = {base64.b64decode(e["key"]): base64.b64decode(e["value"]) for e in snap["entries"]}
            if values.get(key) == value:
                return
        except FileNotFoundError:
            pass
        if time.monotonic() > deadline:
            raise AssertionError(f"autosave did not persist {key!r}")
        time.sleep(.02)


with tempfile.TemporaryDirectory() as directory:
    path = Path(directory) / "snapshot.json"
    process = None
    try:
        process, port = start(path, "0")
        with socket.create_connection(("127.0.0.1", int(port)), timeout=3) as client:
            client.sendall(b'SET quoted "hello world\\x00"\r\n')
            with client.makefile("rb") as response:
                assert response.readline() == b"+OK\r\n"
        assert command(port, "MSET", "name", "Kostya", "visits", "10") == "OK"
        assert command(port, "SET", "short", "temporary", "PX", "100") == "OK"
        assert command(port, "SET", "session", "token", "EX", "60") == "OK"
        assert command(port, "SAVE") == "OK"
        assert command(port, "INCR", "visits") == "11"
        stop(process)
        process = None
        time.sleep(.15)
        process, port = start(path, "50ms")
        assert command(port, "GET", "quoted") == "hello world\x00"
        assert command(port, "MGET", "name", "visits") == "Kostya\n11"
        assert command(port, "EXISTS", "short") == "0"
        assert 0 < int(command(port, "PTTL", "session")) < 60000
        assert command(port, "SET", "autosaved", "yes") == "OK"
        wait_for_snapshot(path, b"autosaved", b"yes")
        path.unlink()
        wait_for_snapshot(path, b"autosaved", b"yes")
        process.kill()
        process.wait(timeout=5)
        process = None
        process, port = start(path, "0")
        assert command(port, "GET", "autosaved") == "yes"
        assert command(port, "GET", "quoted") == "hello world\x00"
        stop(process)
        process = None
        print("PASS: quoted inline commands, redis-cli MSET/MGET, SAVE, graceful restart, "
              "TTL across downtime, autosave, missing snapshot recovery, recovery after SIGKILL")
    finally:
        if process is not None and process.poll() is None:
            process.kill()
            process.wait(timeout=5)
