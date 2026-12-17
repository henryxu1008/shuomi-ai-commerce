"""Probe against the current workbench with synthetic inputs and a private DB only."""

import argparse
from contextlib import contextmanager, ExitStack
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess as sp
import tempfile
import time

import wiring

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
PROJECT = ROOT / "web/listingkit-ui"
TEST = "TestUnifiedSavedProductContentHTTPMemorySpike"
# Exact, locally cached postgres:17.2-alpine. No downloads or image builds.
PG_IMAGE = "sha256:7e5df973a74872482e320dcbdeb055e178d6f42de0558b083892c50cda833c96"


def overlay(temp):
    """Compile virtual files; never modify production source or suppress other tests."""
    replacements = {}

    def add(path, text):
        dst = temp / path
        dst.parent.mkdir(parents=True, exist_ok=True)
        dst.write_text(text, encoding="utf-8")
        replacements[str(ROOT / path)] = str(dst)

    fixture = wiring.HTTP + "ai_workbench_content_integration_test.go"
    at = "\n\tif isAcquisitionTitleRetirementFixture(t) {"
    text = (ROOT / fixture).read_text(encoding="utf-8")
    if text.count(at) != 1:
        raise RuntimeError("Review the existing workbench fixture before reusing it.")
    add(fixture, text.replace(at, '''
    if t.Name() == "TestUnifiedSavedProductContentHTTPMemorySpike" {
        exerciseStoreMemory(t, actor, f, db, app, server, selected, calls, planningCalls)
        return
    }
''' + at))
    for name, edited in wiring.connect(ROOT).items():
        add(name, edited)
    for path, prefix in [("", wiring.HTTP), ("domain", wiring.DOMAIN), ("persistence", wiring.PG)]:
        for file in sorted((HERE / path).glob("*.go.in")):
            add(prefix + file.stem, file.read_text(encoding="utf-8"))
    mapping = temp / "overlay.json"
    mapping.write_text(json.dumps({"Replace": replacements}), encoding="utf-8")
    return str(mapping)


@contextmanager
def ephemeral_pg(secret, env):
    """Own one labelled network and one disposable, loopback-only PostgreSQL."""
    def docker(*args, check=True):
        cmd = ["docker", "--context", "desktop-linux", *args]
        res = sp.run(cmd, encoding="utf-8", capture_output=True, timeout=40,
                     env=dict(env, POSTGRES_PASSWORD=secret))
        if check and res.returncode:
            raise RuntimeError(res.stderr.replace(secret, "[ephemeral]")[:450])
        return res

    if docker("image", "inspect", PG_IMAGE, "--format", "{{.Id}}").stdout.strip() != PG_IMAGE:
        raise RuntimeError("Missing the verified local disposable PostgreSQL image.")
    name = "sm4-" + secrets.token_hex(10)
    # The default Docker address pool may be full. Docker rejects an overlap;
    # there is intentionally no fallback to a shared network or live database.
    subnet = f"10.{secrets.randbelow(120)+80}.{secrets.randbelow(253)+1}.0/28"
    network = docker(
        "network", "create", "--driver", "bridge", "--subnet", subnet,
        "--opt", "com.docker.network.bridge.enable_ip_masquerade=false",
        "--opt", "com.docker.network.bridge.enable_icc=false",
        "--label", "sm4=" + name, name,
    ).stdout.strip()
    cid = ""
    try:
        cid = docker(
            "run", "-d", "--rm", "--pull=never", "--name", name,
            "--network", network, "--label", "sm4=" + name, "--cpus=1", "--memory=512m",
            "--tmpfs", "/var/lib/postgresql/data:rw,size=256m",
            "-p", "127.0.0.1::5432", "-e", "POSTGRES_USER=issue398_owner",
            "-e", "POSTGRES_PASSWORD", PG_IMAGE, "-c", "shared_buffers=24MB",
        ).stdout.strip()
        address = docker("port", cid, "5432/tcp").stdout.strip()
        host, sep, port = address.partition(":")
        if host != "127.0.0.1" or not sep or not port.isdigit():
            raise RuntimeError("Expected a random loopback port.")
        for _ in range(75):
            result = docker("exec", cid, "pg_isready", "-h", host, "-U", "issue398_owner",
                            "-d", "postgres", check=False)
            if result.returncode == 0:
                with socket.create_connection((host, int(port)), timeout=3):
                    pass
                yield int(port)
                return
            time.sleep(0.3)
        raise RuntimeError("Temporary database was not ready.")
    finally:
        if cid:
            docker("stop", "-t", "5", cid)
        docker("network", "rm", network)


def check_ui(ui_dir, env, screenshots):
    shutil.copytree(HERE / "ui", ui_dir, dirs_exist_ok=True)
    config = json.loads((PROJECT / "tsconfig.json").read_text(encoding="utf-8"))
    config["compilerOptions"].update(paths={"@/*": ["../src/*"]}, incremental=False)
    config["include"] = ["next-env.d.ts", "app/**/*.ts", "app/**/*.tsx",
                         ".next/types/**/*.ts", ".next/dev/types/**/*.ts"]
    (ui_dir / "tsconfig.json").write_text(json.dumps(config), encoding="utf-8")
    (ui_dir / "next-env.d.ts").write_text('/// <reference types="next" />\n', encoding="utf-8")
    print("Checking isolated Next/React against existing UI contracts...", flush=True)
    sp.run(["node", PROJECT / "node_modules/typescript/bin/tsc", "-p", ui_dir, "--noEmit"],
           cwd=ui_dir, env=env, check=True)
    env["SM4_UI"] = str(ui_dir)
    if screenshots:
        env["SM4_EVIDENCE"] = tempfile.mkdtemp(prefix="sm4-evidence-")
        print("Private synthetic screenshots:", env["SM4_EVIDENCE"], flush=True)


def run(temp, ui_dir, screenshots):
    if shutil.disk_usage(temp).free < 6 * 2**30:
        raise RuntimeError("Insufficient space for an isolated build.")
    env = {k: v for k, v in os.environ.items() if k in {
        "PATH", "HOME", "TMPDIR", "GOPATH", "GOCACHE", "GOMODCACHE", "GOMEMLIMIT", "GOGC",
        "LD_LIBRARY_PATH", "LANG", "LC_ALL", "SYSTEMROOT", "PATHEXT", "USERPROFILE",
        "LOCALAPPDATA", "WINDIR", "TEMP", "TMP", "APPDATA", "COMSPEC", "PROGRAMFILES",
        "PROGRAMFILES(X86)", "SYSTEMDRIVE",
    }}
    env.update(GOTOOLCHAIN="local", GOPROXY="off", GOENV="off", GOWORK="off",
               GOMAXPROCS="1", GOTELEMETRY="off", GIN_MODE="release",
               NO_PROXY="127.0.0.1,localhost", HTTP_PROXY="http://127.0.0.1:1",
               HTTPS_PROXY="http://127.0.0.1:1")
    if ui_dir:
        check_ui(ui_dir, env, screenshots)
    binary = temp / ("sm4.test.exe" if os.name == "nt" else "sm4.test")
    common = ["go", "test", "-mod=readonly", "-p", "1", "-overlay", overlay(temp)]
    print("Checking the existing workbench domain...", flush=True)
    sp.run(common + ["-count=1", "./internal/aiworkbench"], cwd=ROOT, env=env, check=True)
    print("Compiling the full HTTP test package with isolated wiring...", flush=True)
    sp.run(common + ["-c", "-o", str(binary), "-ldflags", "-s -w", "./internal/app/httpapi"],
           cwd=ROOT, env=env, check=True)
    print("Starting private PostgreSQL...", flush=True)
    secret = secrets.token_hex(24)
    with ephemeral_pg(secret, env) as port:
        env["ISSUE398_TEST_DSN"] = (f"host=127.0.0.1 port={port} user=issue398_owner "
                                    f"dbname=postgres password={secret} sslmode=disable")
        cmd = [binary, "-test.v", "-test.run", "^" + TEST + "$", "-test.timeout", "5m"]
        result = sp.run(cmd, env=env, cwd=ROOT / wiring.HTTP, stdout=sp.PIPE, stderr=sp.STDOUT,
                        encoding="utf-8", errors="replace")
        print(result.stdout.replace(secret, "[ephemeral]"), flush=True)
        if result.returncode or f"--- PASS: {TEST} " not in result.stdout or "--- SKIP" in result.stdout:
            raise SystemExit(1)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--browser", action="store_true")
    parser.add_argument("--screenshots", action="store_true")
    args = parser.parse_args()
    if args.screenshots and not args.browser:
        parser.error("--screenshots requires --browser")
    with ExitStack() as scope:
        scratch = scope.enter_context(tempfile.TemporaryDirectory(prefix="shuomi-memory-"))
        ui = None
        if args.browser:
            ui = Path(scope.enter_context(tempfile.TemporaryDirectory(prefix="sm4-private-", dir=PROJECT)))
        run(Path(scratch), ui, args.screenshots)
