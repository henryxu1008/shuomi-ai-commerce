"""Ephemeral loopback dependencies for CI. Never read a connection from the host."""

import os
import secrets
import socket
import subprocess
import tempfile
import time
import urllib.request
from contextlib import ExitStack, contextmanager
from pathlib import Path


def clean_env():
    keys = {
        "CI",
        "HOME",
        "PATH",
        "TMP",
        "TEMP",
        "TMPDIR",
        "USERPROFILE",
        "SYSTEMROOT",
        "SystemRoot",
        "ComSpec",
        "LOCALAPPDATA",
        "APPDATA",
        "WINDIR",
        "PATHEXT",
        "COMSPEC",
        "NUMBER_OF_PROCESSORS",
        "HOMEDRIVE",
        "HOMEPATH",
        "GOCACHE",
        "GOMODCACHE",
        "GOROOT",
        "GOPATH",
        "GORACE",
        "GOMAXPROCS",
        "GOEXPERIMENT",
        "CGO_ENABLED",
        "RUNNER_TEMP",
        "DISPLAY",
        "XAUTHORITY",
        "PNPM_HOME",
        "A1688_BROWSER",
        "BATCHCAPTURE_BROWSER",
        "BATCHCAPTURE_EXTENSION_DIST",
        "PLAYWRIGHT_BROWSERS_PATH",
        "MINIO_TEST_SERVER_IMAGE",
        "MINIO_TEST_CLIENT_IMAGE",
    }
    return {key: value for key, value in os.environ.items() if key in keys}


def docker(*args):
    return subprocess.check_output(["docker", *args], text=True).strip()


@contextmanager
def container(port, image, *command, variables=None, ready=None):
    args = ["run", "--rm", "-d", "-p", f"127.0.0.1::{port}"]
    for name, value in (variables or {}).items():
        args.extend(["-e", f"{name}={value}"])
    ident = docker(*args, image, *command)
    try:
        address = docker("port", ident, f"{port}/tcp")
        if not address.startswith("127.0.0.1:") or not address.split(":")[1].isdigit():
            raise RuntimeError("fixture is not on loopback")
        for _ in range(120):
            if ready:
                ok = (
                    subprocess.run(
                        ["docker", "exec", ident, *ready],
                        capture_output=True,
                        check=False,
                    ).returncode
                    == 0
                )
            else:
                try:
                    with urllib.request.build_opener(
                        urllib.request.ProxyHandler({})
                    ).open(
                        "http://"
                        + address
                        + ("/minio/health/ready" if port == 9000 else "/version"),
                        timeout=2,
                    ):
                        ok = True
                except OSError:
                    ok = False
            if ok:
                yield ident, address
                return
            time.sleep(0.5)
        raise RuntimeError(f"{image} failed to become ready")
    finally:
        docker("rm", "-f", ident)


def postgres(stack, env, path, content):
    owner, db, password = "issue398_owner", "issue688_tests", secrets.token_hex(16)
    if path == "internal/app/localtrial":
        owner, db, password = "postgres", "postgres", "issue36_test_only"
    if "LK1103_ISOLATED_PG" in content:
        owner, db, password = "capacity_fixture", "knowledge", "fixture-db-password"
    cid, addr = stack.enter_context(
        container(
            5432,
            "postgres:17-alpine",
            "-c",
            "max_connections=220",
            variables={
                "POSTGRES_USER": owner,
                "POSTGRES_DB": db,
                "POSTGRES_PASSWORD": password,
            },
            ready=["pg_isready", "-h", "127.0.0.1", "-U", owner, "-d", db],
        )
    )

    def sql(stmt):
        docker(
            "exec",
            cid,
            "psql",
            "-X",
            "-v",
            "ON_ERROR_STOP=1",
            "-U",
            owner,
            "-d",
            db,
            "-c",
            stmt,
        )

    def dsn(name=db, user=owner):
        return f"host=127.0.0.1 port={addr.split(':')[1]} user={user} password={password} dbname={name} sslmode=disable"

    if "LK1103_ISOLATED_PG" in content:
        env["LK1103_ISOLATED_PG"] = addr
    for name in [
        "ISSUE398",
        "ISSUE382",
        "ISSUE376",
        "ISSUE378",
        "ISSUE333",
        "ISSUE339",
        "ISSUE487",
        "TASK_PROCESSOR_TEST_POSTGRES",
        "ISSUE36_TRIAL",
        "ISSUE688_RUNTIME",
    ]:
        key = name + ("_DSN" if name.endswith("POSTGRES") else "_TEST_DSN")
        if key in content:
            env[key] = dsn()
    if "ISSUE487_TEST_DSN" in env:
        env["ISSUE487_EXCLUSIVE_POSTGRES"] = "ISOLATED_TRIAL_ONLY"
    for name in ["ISSUE573", "ISSUE611", "ISSUE688", "ISSUE830", "TOOLMARKET"]:
        key = name + "_TEST_DSN"
        if key in content:
            env[key] = f"postgres://{owner}:{password}@{addr}/{db}?sslmode=disable"
    if "ISSUE399_TEST_DSN" in content:
        sql(f"CREATE ROLE issue399_owner LOGIN SUPERUSER PASSWORD '{password}'")
        env["ISSUE399_TEST_DSN"] = dsn(db, "issue399_owner")
    for key, name in [
        ("POD_PREP_TEST_DSN", "pod_prep_fixture"),
        ("ISSUE132_TEST_DSN", "issue132_rehearsal"),
        ("CHAIN1_ACCEPTANCE_DSN", "chain1_fixture"),
    ]:
        if key in content:
            sql("CREATE DATABASE " + name)
            env[key] = dsn(name)
    if "POD_FORMAL_DSN" in content:
        sql(f"CREATE ROLE pod_formal_owner LOGIN PASSWORD '{password}'")
        sql("CREATE DATABASE pod_formal_fixture OWNER pod_formal_owner")
        env["POD_FORMAL_DSN"] = dsn("pod_formal_fixture", "pod_formal_owner")


def objects(stack, env, source):
    if "ISSUE487_MINIO_ENDPOINT" in source:
        user, secret = "issue487_local", "issue487_local_secret"
    elif "POD_RENDER_TEST_MINIO_ENDPOINT" in source:
        user, secret = "pod-render-fixture", secrets.token_hex(18)
    else:
        user, secret = "fixture-root", "fixture-minio-root-password"
    _, addr = stack.enter_context(
        container(
            9000,
            env["MINIO_TEST_SERVER_IMAGE"],
            "server",
            "/data",
            variables={"MINIO_ROOT_USER": user, "MINIO_ROOT_PASSWORD": secret},
        )
    )
    if "LK1103_ISOLATED_S3" in source:
        env["LK1103_ISOLATED_S3"] = addr
    if "ISSUE487_MINIO_ENDPOINT" in source:
        env.update(
            ISSUE487_MINIO_ENDPOINT="http://" + addr,
            ISSUE487_MINIO_EXCLUSIVE="ISOLATED_TRIAL_ONLY",
        )
    if "POD_RENDER_TEST_MINIO_ENDPOINT" in source:
        env.update(
            POD_RENDER_TEST_MINIO_ENDPOINT="http://" + addr,
            POD_RENDER_TEST_MINIO_USER=user,
            POD_RENDER_TEST_MINIO_SECRET=secret,
        )


@contextmanager
def services(path):
    source = "\n".join(
        p.read_text(encoding="utf8") for p in Path(path).glob("*_test.go")
    )
    with ExitStack() as stack:
        env = clean_env()
        work = Path(stack.enter_context(tempfile.TemporaryDirectory()))
        owned = {
            "internal/app/schema/productagentruntime",
            "internal/imageagent/store",
            "internal/app/runtime/imageagentschemainit",
            "internal/integration/persistence/routeconfig",
        }
        if path in owned:
            env["ISSUE1089_OWNED_POSTGRES"] = "1"
        elif "_DSN" in source or "LK1103_ISOLATED_PG" in source:
            postgres(stack, env, path, source)
        for key in [
            "ISSUE1075_OWNED_POSTGRES",
            "SHUOMI_PROVIDER_PRESETS_TEST_POSTGRES",
            "ISSUE1244_TEMPORAL_TEST",
            "GRSAI_SLOW_TEMPORAL_TEST",
            "CHAT_SHOPIFY_TEMPORAL_TEST",
            "CHAT_SHOPIFY_BROWSER_TEST",
            "ISSUE688_FRONTEND_TEST",
            "LISTINGKIT_SETUP_RECOVERY_DOCKER_TEST",
            "SHUOMI_CI_OWNED_FX",
        ]:
            if key in source:
                env[key] = "1"
        if "OWN_INTAKE_RECOVERY_BINARY" in source:
            binary = str(work / "recovery")
            subprocess.run(
                ["go", "build", "-o", binary, "./cmd/model-invocation-recovery"],
                check=True,
            )
            env["OWN_INTAKE_RECOVERY_BINARY"] = binary
        if "POD_SELECTED_PNG" in source:
            image = work / "synthetic.png"
            subprocess.run(
                [
                    "node",
                    "--input-type=module",
                    "-e",
                    (
                        "import {makeSyntheticPODImage} from './web/listingkit-ui/e2e/pod-offline/synthetic-png.mjs';"
                        "import fs from 'node:fs';fs.writeFileSync(process.argv[1],makeSyntheticPODImage());"
                    ),
                    str(image),
                ],
                check=True,
            )
            env.update(
                POD_SELECTED_PNG=str(image),
                POD_FORMAL_MODE="complete",
                POD_E2E_SYNTHETIC_IMAGE="true",
            )
        if "CHAIN1_ACCEPTANCE_DSN" in source:
            # Publishing ":0" lets Docker reassign the host port on a restart.
            # The persistence test reconnects to the original address.
            with socket.socket() as listener:
                listener.bind(("127.0.0.1", 0))
                temporal_port = str(listener.getsockname()[1])
            env.update(
                CHAIN1_COMPOSE_FILE=str(
                    Path("tests/acceptance/chain1/docker-compose.yml").resolve()
                ),
                CHAIN1_COMPOSE_PROJECT="ci-chain1-" + secrets.token_hex(10),
                CHAIN1_DB_PASSWORD=secrets.token_hex(18),
                CHAIN1_TEMPORAL_PORT=temporal_port,
                CHAIN1_TEMPORAL_UI_PORT="0",
            )
            compose = [
                "docker",
                "compose",
                "-p",
                env["CHAIN1_COMPOSE_PROJECT"],
                "-f",
                env["CHAIN1_COMPOSE_FILE"],
            ]
            stack.callback(
                subprocess.run, [*compose, "down", "-v"], env=env, check=True
            )
            subprocess.run(
                [*compose, "up", "-d", "chain1-temporal"], env=env, check=True
            )
            addr = subprocess.check_output(
                [*compose, "port", "chain1-temporal", "7233"], text=True, env=env
            ).strip()
            if addr != "127.0.0.1:" + temporal_port:
                raise RuntimeError("unexpected Temporal endpoint")
            for _ in range(60):
                if (
                    subprocess.run(
                        [
                            *compose,
                            "exec",
                            "-T",
                            "chain1-temporal",
                            "temporal",
                            "operator",
                            "cluster",
                            "health",
                        ],
                        env=env,
                        check=False,
                        capture_output=True,
                        timeout=10,
                    ).returncode
                    == 0
                ):
                    break
                time.sleep(1)
            else:
                raise RuntimeError("Temporal fixture did not become ready")
            env.update(CHAIN1_TEMPORAL_ADDRESS=addr, ISSUE487_TEMPORAL_ADDRESS=addr)
        elif "ISSUE487_TEMPORAL_ADDRESS" in source:
            image = "temporalio/temporal@sha256:cf86707827fac99e4d1c4a47dc11b105382d796199c7bd41fb3213fb0471628e"
            _, addr = stack.enter_context(
                container(
                    7233,
                    image,
                    "server",
                    "start-dev",
                    "--headless",
                    "--ip",
                    "0.0.0.0",
                    ready=["temporal", "operator", "cluster", "health"],
                )
            )
            env.update(CHAIN1_TEMPORAL_ADDRESS=addr, ISSUE487_TEMPORAL_ADDRESS=addr)
        if any(
            key in source
            for key in [
                "LK1103_ISOLATED_S3",
                "POD_RENDER_TEST_MINIO_ENDPOINT",
                "ISSUE487_MINIO_ENDPOINT",
            ]
        ):
            objects(stack, env, source)
        if "KNOWLEDGE_TIKA_TEST_URL" in source:
            image = "apache/tika@sha256:a8b442501f601fb15015de974f9afe13dd242b0f14e49a2b144fadcb214a555b"
            _, addr = stack.enter_context(container(9998, image))
            env["KNOWLEDGE_TIKA_TEST_URL"] = "http://" + addr
        yield env
