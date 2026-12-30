// Standalone, loopback-only acceptance fixture. Never imported by application code.
import { spawn } from "node:child_process";
import { createHash, randomBytes, randomUUID } from "node:crypto";
import { createWriteStream } from "node:fs";
import { cp, mkdtemp, readFile, readdir, writeFile, access, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, resolve, join } from "node:path";
import { fileURLToPath } from "node:url";
import { createServer } from "node:net";
import { request as httpRequest } from "node:http";
import assert from "node:assert/strict";
import { encode } from "@auth/core/jwt";

const sourceWeb = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const repo = resolve(sourceWeb, "../..");
const webArg = process.argv.indexOf("--web-dir");
const web = webArg < 0 ? sourceWeb : resolve(process.argv[webArg + 1]);
const serve = process.argv.includes("--serve");
const ciBrowser = process.argv.includes("--ci-browser");
assert.ok(!ciBrowser || !serve, "--serve and --ci-browser are mutually exclusive");
// Next loads dotenv files independently of the child process environment.
// A second, clean UI checkout is supported when the developer has local settings.
for (const root of new Set(ciBrowser ? [web, sourceWeb] : [web])) {
  const entries = await readdir(root);
  assert.ok(!entries.some((name) => /^\.env(?:\.(?:development|production|test))?(?:\.local)?$/i.test(name)),
    "Run this fixture in a clean checkout without Next dotenv files");
}
const childEnv = Object.fromEntries(Object.entries(process.env).filter(([name]) =>
  /^(?:PATH|TEMP|TMP|TMPDIR|HOME|USERPROFILE|SYSTEMROOT|WINDIR|LOCALAPPDATA|APPDATA|COMSPEC|PATHEXT|PROGRAMFILES|SYSTEMDRIVE|PROGRAMDATA|XDG_CACHE_HOME|LANG|LC_ALL|TZ|CI|PLAYWRIGHT_BROWSERS_PATH)$/i.test(name)));
const goEnv = { ...childEnv, ...Object.fromEntries(Object.entries(process.env).filter(([name]) =>
  /^(?:GOROOT|GOPATH|GOCACHE|GOMODCACHE|GOTMPDIR|GOMAXPROCS)$/i.test(name))) };
const dir = await mkdtemp(join(tmpdir(), "issue323-"));
const container = `issue323-${randomUUID()}`;
const password = randomBytes(24).toString("hex");
const binary = join(dir, process.platform === "win32" ? "fixture.test.exe" : "fixture.test");
let containerId, go, next;
const children = [];
function run(command, args, { log, ...options } = {}) {
  return new Promise((resolveRun, reject) => {
    const p = spawn(command, args, { cwd: repo, windowsHide: true, env: childEnv, ...options });
    let stdout = "", stderr = "";
    p.stdout?.on("data", (s) => { stdout += s; });
    p.stderr?.on("data", (s) => { stderr += s; });
    p.on("error", reject);
    p.on("close", async (code) => {
      if (log) {
        try { await writeFile(join(dir, log), stdout + stderr, { mode: 0o600 }); }
        catch (err) { reject(err); return; }
      }
      if (code === 0) resolveRun(stdout.trim());
      else reject(new Error(`${command} exited ${code}: ${log ? join(dir, log) : stderr.slice(-2000)}`));
    });
  });
}
function start(command, args, log, options = {}) {
  const output = createWriteStream(join(dir, log));
  const p = spawn(command, args, { cwd: repo, windowsHide: true, env: childEnv, stdio: ["ignore", "pipe", "pipe"], ...options });
  p.stdout.pipe(output, { end: false }); p.stderr.pipe(output, { end: false });
  p.on("error", (error) => output.write(String(error)));
  p.on("close", () => output.end());
  children.push(p);
  return p;
}
async function until(check, description, budget = 120000) {
  const end = Date.now() + budget;
  while (Date.now() < end) {
    try { const result = await check(); if (result) return result; } catch { /* still starting */ }
    if (children.some((p) => p.exitCode !== null)) throw new Error(`Fixture process exited while waiting for ${description}; logs: ${dir}`);
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`Timeout waiting for ${description}; logs: ${dir}`);
}
async function freePort() {
  const server = createServer();
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  const port = server.address().port;
  await new Promise((r) => server.close(r));
  return port;
}
let closing;
async function stopChild(child) {
  if (!child?.pid || child.exitCode !== null || child.signalCode !== null) return;
  const exited = new Promise((resolveExit) => child.once("exit", resolveExit));
  if (child === go) await writeFile(join(dir, "stop"), "stop");
  else if (process.platform === "win32") {
    await run("taskkill.exe", ["/PID", String(child.pid), "/T", "/F"]).catch((err) => {
      if (child.exitCode === null && child.signalCode === null) throw err;
    });
  } else child.kill();
  await Promise.race([exited, new Promise((r) => setTimeout(r, 30000).unref())]);
  if (child.exitCode === null && child.signalCode === null) { child.kill("SIGKILL"); await exited; }
}
function cleanup() {
  return closing ??= (async () => {
    const stopped = await Promise.allSettled([stopChild(next), stopChild(go)]);
    try {
      if (containerId) await run("docker", ["stop", containerId]);
    } finally {
      for (const file of [binary, join(dir,"go.json"), join(dir,"fixture.json")]) await rm(file, {force:true});
    }
    for (const result of stopped) if (result.status === "rejected") throw result.reason;
    if (go) {
      const checked = await readFile(join(dir, "checked"), "utf8").catch(() => "");
      assert.ok(go.exitCode === 0 && checked === "ok", `Go fixture did not pass read-only/cleanup assertions; inspect ${join(dir, "go.log")}`);
    }
  })();
}
for (const signal of ["SIGINT","SIGTERM"]) process.once(signal, () => {
  cleanup().then(() => process.exit(ciBrowser ? 1 : 0), (e) => { console.error(e.message); process.exit(1); });
});

try {
  await access(join(web, "node_modules/next/dist/bin/next"));
  console.log(`Building test-only Go fixture in ${dir}`);
  await run("go", ["test", "-p", "2", "-c", "-o", binary, "./internal/app/httpapi"], { env: goEnv });
  containerId = await run("docker", ["run", "--rm", "-d", "--name", container, "-e", "POSTGRES_PASSWORD", "-e", "POSTGRES_DB=issue323_fixture", "-p", "127.0.0.1::5432", "postgres:17.2-alpine"], { env: { ...childEnv, POSTGRES_PASSWORD: password } });
  const mapping = await run("docker", ["port", containerId, "5432/tcp"]);
  assert.match(mapping, /^127\.0\.0\.1:\d+$/);
  const pgPort = mapping.split(":")[1];
  await until(async () => { await run("docker", ["exec", containerId, "pg_isready", "-h", "127.0.0.1", "-U", "postgres", "-d", "issue323_fixture"]); return true; }, "isolated PostgreSQL");
  const fixtureDSN = `host=127.0.0.1 port=${pgPort} user=postgres password=${password} dbname=issue323_fixture sslmode=disable`;
  go = start(binary, ["-test.run=^TestSheinDiagnosticBrowserFixture$", "-test.v", "-test.timeout=31m"], "go.log", {
    cwd: join(repo, "internal/app/httpapi"),
    env: { ...childEnv, ISSUE323_FIXTURE_DIR: dir, ISSUE323_FIXTURE_DSN: fixtureDSN },
  });
  const seed = await until(async () => JSON.parse(await readFile(join(dir, "go.json"), "utf8")), "Catalog Publisher -> POST seed");
  const port = await freePort();
  const origin = `http://127.0.0.1:${port}`;
  const secret = randomBytes(48).toString("base64url");
  const issuer = "http://127.0.0.1:1/fixture-external-identity";
  const client = "fixture-client";
  for (const local of [seed.goOrigin,seed.contextOrigin]) assert.match(local,/^http:\/\/127\.0\.0\.1:\d+$/);
  // Reuse the Auth.js namespace used by the product review fixture. No
  // session is shared with another port, application or real identity.
  const namespace = createHash("sha256").update(JSON.stringify([origin, issuer, client])).digest("hex").slice(0, 32);
  const sessionCookie = `shuomi.${namespace}.session-token`;
  // Use the shipped server for CI. Dev hot reload and Strict Mode remounts
  // can cancel an in-flight read between the response headers and its body.
  if (ciBrowser) {
    for (const name of ["public", ".next/static"]) {
      await cp(join(web, name), join(web, ".next/standalone", name), { recursive: true });
    }
  }
  const nextArgs = ciBrowser ? [join(web, ".next/standalone/server.js")]
    : [join(web, "node_modules/next/dist/bin/next"), "dev", "--hostname", "127.0.0.1", "--port", String(port)];
  next = start(process.execPath, nextArgs, "next.log", {
    cwd: web,
    env: { ...childEnv, NODE_ENV: ciBrowser ? "production" : "development", HOSTNAME: "127.0.0.1", PORT: String(port), NEXT_TELEMETRY_DISABLED: "1",
      AUTH_SECRET: secret, AUTH_URL: origin, LISTINGKIT_PUBLIC_BASE_URL: origin,
      ZITADEL_ISSUER_URL: issuer, ZITADEL_CLIENT_ID: client, ZITADEL_CLIENT_SECRET: "",
      SHEIN_RECORDS_API_ORIGIN: seed.goOrigin, LISTINGKIT_SERVICE_API_BASE: `${seed.contextOrigin}/api/v1` },
  });
  const sessions = {};
  for (const [name, accessToken] of Object.entries(seed.tokens)) {
    const roles = seed.roles[name];
    assert.ok(Array.isArray(roles) && roles.length);
    // Controlled external session issuance; actual Auth.js decryption, callbacks,
    // server token helper and page/API route handlers all run unchanged.
    const value = await encode({ secret, salt: sessionCookie, maxAge: 1800, token: { sub: name, name: `Fixture ${name}`, accessToken, expiresAt: Math.floor(Date.now() / 1000) + 1800, identityVersion: 3, identity: { tenantId: "200", userId: name, roles, userType: "zitadel" } } });
    sessions[name] = [{ name: sessionCookie, value, url: origin, httpOnly: true, sameSite: "Lax" }, { name: "shuomi_effective_organization", value: "200", url: origin, httpOnly: true, sameSite: "Lax" }];
  }
  const manifest = { webDirectory: web, completedWorkPath: "/api/workbench/completed-work?source=listing-local-preparation", origin, goOrigin: seed.goOrigin, contextOrigin: seed.contextOrigin, recordId: seed.recordId, recordCount: seed.recordCount, ownerRecordCount: seed.ownerRecordCount, otherRecordCount: seed.otherRecordCount, readonlyRecordId: seed.readonlyRecordId, organization300RecordId: seed.organization300RecordId, sessions, controlDirectory: dir, containerId, sessionBoundary: "synthetic Auth.js issuance and external Go verifier/grants only; no real ZITADEL login" };
  await writeFile(join(dir, "fixture.json"), JSON.stringify(manifest, null, 2), { mode: 0o600 });
  await until(async () => (await fetch(`${origin}/api/auth/session`)).ok, "actual Next server");
  console.log(JSON.stringify({ manifest: join(dir, "fixture.json"), origin, recordId: seed.recordId }));
  if (ciBrowser) {
    await run(process.execPath, ["scripts/ci-diagnostic.mjs", join(dir, "fixture.json")], { cwd: sourceWeb, stdio: "inherit" });
  } else if (serve) {
    console.log("Ready. Create stop-fixture in the control directory or send SIGINT for verified cleanup. Maximum lifetime: 30 minutes.");
    const expires = Date.now() + 29 * 60 * 1000;
    while (Date.now() < expires) {
      try { await access(join(dir, "stop-fixture")); break; } catch { /* continue serving */ }
      if (go.exitCode !== null || next.exitCode !== null) throw new Error(`Fixture process exited; inspect ${dir}`);
      await new Promise((r) => setTimeout(r, 500));
    }
  } else {
    const cookie = (name, org = "200") => sessions[name].map((c) => `${c.name}=${c.name === "shuomi_effective_organization" ? org : c.value}`).join("; ");
    const path = `/api/listing/shein-records/${seed.recordId}/offline-diagnostic`;
    const get = (name, query = "action=publish", org = "200", expected = org) => fetch(`${origin}${path}?${query}`, { headers: { cookie: cookie(name, org), "X-Expected-Organization-ID": expected, Authorization: "Bearer forged", "X-User-ID": "admin", "X-Requested-Organization-ID": "100" } });
    const list = (name, query = "limit=20", org = "200", expected = org) => fetch(`${origin}/api/listing/shein-records?${query}`, { headers: { cookie: cookie(name, org), "X-Expected-Organization-ID": expected, Authorization: "Bearer forged", "X-User-ID": "admin", "X-Requested-Organization-ID": "100" } });
    const goList = (name, query = "limit=20", org = "200") => fetch(`${seed.goOrigin}/api/listing/shein-records?${query}`, { headers: { ...(name ? { Authorization: `Bearer ${seed.tokens[name]}` } : {}), "X-Requested-Organization-ID": org } });
    const report = [];
    async function check(name, response, status, code) {
      assert.equal(response.status, status, name);
      assert.match(response.headers.get("cache-control"), /no-store/, name);
      const body = await response.json();
      if (code) assert.equal(body.error ?? body.code, code, name);
      report.push({ name, status, code: body.error ?? body.code ?? "diagnostic" });
      return body;
    }
    async function checkGoCollectionHeaders(name, response, status) {
      assert.equal(response.status, status, name);
      assert.match(response.headers.get("cache-control"), /no-store/, name);
      assert.equal(response.headers.get("x-content-type-options"), "nosniff", name);
      await response.arrayBuffer();
      report.push({ name, status, code: "direct_go_headers" });
    }
    await checkGoCollectionHeaders("direct Go missing identity headers", await goList(""), 401);
    await checkGoCollectionHeaders("direct Go success headers", await goList("owner"), 200);
    await checkGoCollectionHeaders("direct Go invalid request headers", await goList("owner", "limit=020"), 400);
    await checkGoCollectionHeaders("direct Go store denial headers", await goList("store"), 403);
    await checkGoCollectionHeaders("direct Go revoked grant headers", await goList("revoked"), 403);
    await checkGoCollectionHeaders("direct Go dependency failure headers", await goList("unavailable"), 503);
    const ownerFirst = await check("owner list page 1 actual BFF -> Go -> PG", await list("owner"), 200);
    assert.equal(ownerFirst.items.length, 20);
    assert.equal(typeof ownerFirst.next_cursor, "string");
    assert.equal(ownerFirst.items[0].snapshot_version, "1");
    const ownerSecond = await check("owner list page 2", await list("owner", `limit=20&cursor=${encodeURIComponent(ownerFirst.next_cursor)}`), 200);
    assert.equal(ownerSecond.items.length, seed.recordCount - 20);
    assert.equal(ownerSecond.next_cursor, null);
    assert.equal(new Set([...ownerFirst.items, ...ownerSecond.items].map((item) => item.record_id)).size, seed.recordCount);
    assert.ok(![...ownerFirst.items, ...ownerSecond.items].some((item) => item.record_id === seed.organization300RecordId));
    if (process.argv.includes("--completed-work")) {
      const completed = (name, query = "source=listing-local-preparation&limit=20", org = "200", expected = org) => fetch(`${origin}/api/workbench/completed-work?${query}`, { headers: { cookie: cookie(name, org), "X-Expected-Organization-ID": expected, Authorization: "Bearer forged" } });
      const firstWork = await check("completed work actual BFF -> Go -> PG after real POST replay", await completed("owner"), 200);
      const secondWork = await check("completed work second page", await completed("owner", `source=listing-local-preparation&limit=20&cursor=${encodeURIComponent(firstWork.next_cursor)}`), 200);
      assert.deepEqual([...firstWork.items, ...secondWork.items].map((item) => item.source_record_id), [...ownerFirst.items, ...ownerSecond.items].map((item) => item.record_id));
      assert.equal(firstWork.coverage, "listing-local-preparation-only");
      assert.equal(firstWork.projection_version, "2");
      assert.equal(new Set([...firstWork.items, ...secondWork.items].map((item) => item.source_record_id)).size, seed.recordCount);
      for (const [index, item] of firstWork.items.entries()) {
        assert.equal(item.completion_basis, "local_record_committed");
        assert.equal(item.work_scope, "store");
        assert.equal(item.store_id, ownerFirst.items[index].store_id);
        assert.equal(item.action, ownerFirst.items[index].action);
        assert.equal(item.title, "准备商品上架资料");
        assert.equal(item.result.href, `/workbench/shein-records/${item.source_record_id}/diagnostic`);
        for (const key of ["task_id", "store_name", "status", "progress", "operation_id", "owner_user_id"]) assert.ok(!(key in item));
      }
      const adminWork = await check("completed admin current organization", await completed("admin", "source=listing-local-preparation&limit=100"), 200);
      assert.equal(adminWork.items.length, seed.recordCount);
      await check("completed task-only member denied", await completed("other"), 403, "PERMISSION_DENIED");
      const emptyWork = await check("completed empty keeps coverage", await completed("owner", undefined, "100"), 200);
      assert.deepEqual(emptyWork, { projection_version: "2", coverage: "listing-local-preparation-only", items: [], next_cursor: null });
      const foreignWork = await check("completed second nonempty organization", await completed("owner", undefined, "300"), 200);
      assert.deepEqual(foreignWork.items.map((item) => item.source_record_id), [seed.organization300RecordId]);
      await check("completed scope cursor rejected", await completed("owner", `source=listing-local-preparation&cursor=${encodeURIComponent(firstWork.next_cursor)}`, "100"), 400, "invalid_request");
      await check("completed organization drift", await completed("owner", undefined, "200", "100"), 409, "ORGANIZATION_CONTEXT_CHANGED");
      await check("completed store-only denied", await completed("store"), 403, "PERMISSION_DENIED");
      const revoked = await completed("revoked"); assert.match(revoked.headers.get("set-cookie"), /Max-Age=0/);
      await check("completed revoked and clears cookie", revoked, 403, "ORGANIZATION_ACCESS_REVOKED");
      await check("completed dependency failure", await completed("unavailable"), 503, "DEPENDENCY_UNAVAILABLE");
      await check("completed unsupported lifecycle", await completed("owner", "source=listing-local-preparation&status=running"), 400, "invalid_request");
      await check("completed missing session", await fetch(`${origin}/api/workbench/completed-work?source=listing-local-preparation`), 401, "AUTHENTICATION_REQUIRED");
      const diagnostic = `/api/listing/shein-records/${firstWork.items[0].source_record_id}/offline-diagnostic?action=publish`;
      const result = await check("completed result diagnostic reauthorizes owner", await fetch(`${origin}${diagnostic}`, { headers: { cookie: cookie("owner"), "X-Expected-Organization-ID": "200" } }), 200);
      assert.equal(result.diagnostic_only, true);
      await check("completed result reference does not grant record access", await fetch(`${origin}${diagnostic}`, { headers: { cookie: cookie("other"), "X-Expected-Organization-ID": "200" } }), 403, "PERMISSION_DENIED");
    }
    const adminList = await check("organization admin list", await list("admin", "limit=100"), 200);
    assert.equal(adminList.items.length, seed.recordCount);
    await check("task-only member cannot list", await list("other", "limit=100"), 403, "PERMISSION_DENIED");
    const readonlyList = await check("read permission without write lists", await list("readonly", "limit=100"), 200);
    assert.equal(readonlyList.items.length, adminList.items.length);
    const emptyOrganization = await check("authorized organization with no records", await list("owner", "limit=20", "100"), 200);
    assert.deepEqual(emptyOrganization, { items: [], next_cursor: null });
    const organization300 = await check("second non-empty organization via actual BFF -> Go -> PG", await list("owner", "limit=20", "300"), 200);
    assert.deepEqual(organization300.items.map((item) => item.record_id), [seed.organization300RecordId]);
    assert.equal(organization300.next_cursor, null);
    await check("cursor cannot cross organization", await list("owner", `limit=20&cursor=${encodeURIComponent(ownerFirst.next_cursor)}`, "100"), 400, "invalid_request");
    await check("store read cannot list", await list("store"), 403, "PERMISSION_DENIED");
    await check("revoked grant cannot list", await list("revoked"), 403, "ORGANIZATION_ACCESS_REVOKED");
    await check("invalid list limit", await list("owner", "limit=020"), 400, "invalid_request");
    await check("duplicate list query", await list("owner", "limit=20&limit=20"), 400, "invalid_request");
    await check("list organization assertion mismatch", await list("owner", "limit=20", "200", "100"), 409, "ORGANIZATION_CONTEXT_CHANGED");
    await check("list dependency outage", await list("unavailable"), 503, "DEPENDENCY_UNAVAILABLE");
    const discoveredPath = `/api/listing/shein-records/${ownerFirst.items[0].record_id}/offline-diagnostic`;
    const first = await check("list-discovered record diagnostic", await fetch(`${origin}${discoveredPath}?action=publish`, { headers: { cookie: cookie("owner"), "X-Expected-Organization-ID": "200" } }), 200);
    assert.equal(first.diagnostic_only, true);
    assert.equal(first.external_freshness.status, "not_evaluated");
    assert.ok(first.not_evaluated.includes("submission_gate"));
    assert.ok(Array.isArray(first.offline_checks.blockers));
    assert.equal(first.action, "publish");
    await check("save_draft", await get("owner", "action=save_draft"), 200);
    await check("matching digest", await get("owner", `action=publish&expected_digest=${encodeURIComponent(first.input.actual_digest)}`), 200);
    await check("expected mismatch", await get("owner", `action=publish&expected_digest=sha256:${"0".repeat(64)}`), 409, "stale_input");
    await check("task-only member", await get("other"), 403, "PERMISSION_DENIED");
    await check("cross organization", await get("owner", "action=publish", "100"), 404, "not_found");
    await check("admin", await get("admin"), 200);
    await check("read permission without write", await fetch(`${origin}/api/listing/shein-records/${seed.readonlyRecordId}/offline-diagnostic?action=publish`, { headers: { cookie: cookie("readonly"), "X-Expected-Organization-ID": "200" } }), 200);
    await check("store read is insufficient", await get("store"), 403, "PERMISSION_DENIED");
    await check("revoked grant", await get("revoked"), 403, "ORGANIZATION_ACCESS_REVOKED");
    await check("organization assertion mismatch", await get("owner", "action=publish", "200", "100"), 409, "ORGANIZATION_CONTEXT_CHANGED");
    await check("missing action", await get("owner", ""), 400, "unsupported_action");
    await check("duplicate action", await get("owner", "action=publish&action=publish"), 400, "invalid_request");
    await check("external authorization outage", await get("unavailable"), 503, "DEPENDENCY_UNAVAILABLE");
    await check("real Go deadline survives BFF", await get("slow"), 504, "DEADLINE_EXCEEDED");
    await check("missing session ignores bearer", await fetch(`${origin}${path}?action=publish`, { headers: { Authorization: "Bearer forged" } }), 401, "AUTHENTICATION_REQUIRED");
    for (const method of ["POST", "PUT", "PATCH", "DELETE", "OPTIONS"]) await check(`reject ${method}`, await fetch(`${origin}${path}`, { method }), 405, "INVALID_REQUEST");
    const head = await fetch(`${origin}${path}`, { method: "HEAD" });
    assert.equal(head.status, 405); assert.match(head.headers.get("cache-control"), /no-store/);
    const bodyResponse = await new Promise((resolveResponse, reject) => {
      const r = httpRequest(`${origin}${path}?action=publish`, { method: "GET", headers: { cookie: cookie("owner"), "X-Expected-Organization-ID": "200", "Content-Length": "1" } }, (response) => {
        const chunks = []; response.on("data", (chunk) => chunks.push(chunk));
        response.on("end", () => resolveResponse(new Response(Buffer.concat(chunks), { status: response.statusCode, headers: response.headers })));
      });
      r.on("error", reject); r.end("x");
    });
    await check("actual GET body rejected", bodyResponse, 400, "invalid_request");
    const context = await fetch(`${origin}/api/workbench/context`, { headers: { cookie: cookie("owner") } });
    assert.equal(context.status, 200); assert.equal((await context.json()).organizations.length, 3);
    const switched = await fetch(`${origin}/api/workbench/context/effective-organization`, { method: "PUT", headers: { cookie: cookie("owner"), "Content-Type": "application/json" }, body: JSON.stringify({ organizationId: "100" }) });
    assert.equal(switched.status, 200, "real OrganizationSwitcher requires its audit dependency");
    assert.equal((await switched.json()).effectiveOrganizationId, "100");
    assert.match(switched.headers.get("set-cookie"), /shuomi_effective_organization=100/);
    report.push({ name: "actual context switch and selection cookie", status: 200 });
    const publicSession = await fetch(`${origin}/api/auth/session`, { headers: { cookie: cookie("owner") } });
    assert.ok(!(await publicSession.text()).includes(seed.tokens.owner));
    await writeFile(join(dir, "restart"), "restart");
    await until(async () => { await access(join(dir, "restarted")); return true; }, "repository/application rebuild");
    const again = await check("after app/repository rebuild", await get("owner"), 200);
    assert.equal(again.input.actual_digest, first.input.actual_digest);
    const listAgain = await check("collection after app/repository rebuild", await list("owner"), 200);
    assert.equal(listAgain.items.length, 20);
    console.log("Running related Go regressions against the isolated PostgreSQL...");
    const regression = await run(binary, ["-test.v", "-test.timeout=15m", "-test.skip=^TestSheinDiagnosticBrowserFixture$"], {
      cwd: join(repo, "internal/app/httpapi"), env: { ...goEnv, ISSUE376_TEST_DSN: fixtureDSN }, log: "go-regression.log",
    });
    await run("go", ["test", "-p", "2", "./internal/listing/record", "./internal/marketplace/shein/validator", "./internal/marketplace/validator", "-count=1"], { env: goEnv, log: "go-unit.log" });
    assert.doesNotMatch(regression, /^\s*--- SKIP: Test(?:Shein|DraftS1|SharedRegression)/m);
    assert.match(regression, /^--- PASS: TestSheinRecordHTTPPostgresRoundTrip /m);
    assert.match(regression, /^--- PASS: TestSheinDiagnosticPostgresHTTPRoundTrip /m);
    await writeFile(join(dir, "evidence.json"), JSON.stringify(report, null, 2));
    console.log(`PASS: ${report.length} cross-process assertions; evidence ${join(dir, "evidence.json")}`);
  }
} finally {
  await cleanup();
  console.log(`Fixture stopped; database removed, Go read-only assertions verified. Logs at ${dir}`);
}
