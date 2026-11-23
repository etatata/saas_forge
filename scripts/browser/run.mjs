import { readyHTTP, settledWithin, cleanupCommand } from "./lifecycle.mjs";
import { spawn } from "node:child_process";
import { createServer } from "node:net";
import {
  access,
  cp,
  mkdir,
  mkdtemp,
  readFile,
  rm,
  symlink,
  writeFile,
} from "node:fs/promises";
import { constants, existsSync, createWriteStream } from "node:fs";
import path from "node:path";
import os from "node:os";
import { fileURLToPath } from "node:url";
import { chromium } from "@playwright/test";
const root = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../..",
);
const artifacts = path.resolve(
  process.env.BROWSER_TEST_ARTIFACT_DIR ||
    path.join(
      root,
      ".local/browser-mainline",
      new Date().toISOString().replaceAll(":", "-") + "-" + process.pid,
    ),
);
if (existsSync(path.join(artifacts, "result.json")))
  throw new Error(
    "use a new BROWSER_TEST_ARTIFACT_DIR; previous evidence is immutable",
  );
await mkdir(artifacts, { recursive: true });
const children = [];
let dir,
  fixture,
  exitCode = 1,
  error = "",
  cleanupVerified = true;
const start = Date.now();
const abort = new AbortController();
const deadline = setTimeout(
  () => abort.abort(new Error("browser mainline runner deadline")),
  9 * 60000,
);
const onSignal = () => abort.abort(new Error("browser mainline interrupted"));
process.on("SIGINT", onSignal);
process.on("SIGTERM", onSignal);
function launch(command, args, { cwd = root, env = process.env, log } = {}) {
  abort.signal.throwIfAborted();
  const stream = createWriteStream(path.join(artifacts, log));
  const proc = spawn(command, args, {
    cwd,
    env,
    detached: true,
    stdio: ["ignore", "pipe", "pipe"],
  });
  proc.stdout.pipe(stream, { end: false });
  proc.stderr.pipe(stream, { end: false });
  const child = {
    proc,
    log,
    error: null,
    done: null,
    closed: false,
    groupGone: false,
  };
  child.done = new Promise((resolve) => {
    proc.once("error", (e) => {
      child.error = e;
      child.groupGone = true;
      stream.end();
      resolve({ error: e });
    });
    proc.once("close", (code, signal) => {
      child.closed = true;
      child.groupGone = !groupAlive(proc.pid);
      stream.end();
      resolve({ code, signal });
    });
  });
  children.push(child);
  return child;
}
const pause = () => new Promise((resolve) => setTimeout(resolve, 100));
async function waitFor(check, child) {
  const end = Date.now() + 90000;
  while (Date.now() < end) {
    abort.signal.throwIfAborted();
    if (child.error || child.proc.exitCode !== null || child.proc.signalCode)
      throw new Error("fixture process exited; see logs");
    try {
      const value = await check();
      if (value) return value;
    } catch {}
    await pause();
  }
  throw new Error("fixture readiness deadline; see logs");
}
async function completed(child) {
  abort.signal.throwIfAborted();
  const outcome = await Promise.race([
    child.done,
    new Promise((_, reject) =>
      abort.signal.addEventListener(
        "abort",
        () => reject(abort.signal.reason),
        { once: true },
      ),
    ),
  ]);
  if (outcome.error || outcome.code !== 0)
    throw new Error(child.log + " failed; see " + artifacts);
}
function groupAlive(pid) {
  try {
    process.kill(-pid, 0);
    return true;
  } catch (error) {
    return error.code !== "ESRCH";
  }
}
async function stop(child) {
  if (!child || child.error || child.groupGone) return;
  // Keep ownership while descendants exist, even if the pnpm/bash leader exits.
  try {
    process.kill(-child.proc.pid, "SIGTERM");
  } catch {}
  await settledWithin(child.done, 5000);
  if (!child.groupGone && groupAlive(child.proc.pid)) {
    try {
      process.kill(-child.proc.pid, "SIGKILL");
    } catch {}
  }
  await settledWithin(child.done, 5000);
  const limit = Date.now() + 2000;
  while (!child.groupGone && Date.now() < limit) {
    child.groupGone = !groupAlive(child.proc.pid);
    if (!child.groupGone) await pause();
  }
  if (!child.closed || !child.groupGone) {
    cleanupVerified = false;
    exitCode = 1;
    error ||= "process group cleanup unverified";
    child.proc.stdout.destroy();
    child.proc.stderr.destroy();
    child.proc.unref();
  }
}
async function port() {
  const s = createServer();
  await new Promise((resolve, reject) => {
    s.once("error", reject);
    s.listen(0, "127.0.0.1", resolve);
  });
  const value = s.address().port;
  await new Promise((resolve) => s.close(resolve));
  return value;
}
try {
  const executable =
    process.env.BROWSER_EXECUTABLE || chromium.executablePath();
  await access(executable, constants.X_OK);
  dir = await mkdtemp(path.join(os.tmpdir(), "dianying-browser-mainline-"));
  const origin = "http://localhost:" + (await port());
  const env = {
    ...process.env,
    BROWSER_MAINLINE_DIR: dir,
    BROWSER_MAINLINE_ORIGIN: origin,
    BROWSER_TEST_ARTIFACT_DIR: artifacts,
    TEST_DATABASE_CONTAINER_ID_FILE: path.join(dir, "container-id"),
    NEXT_TELEMETRY_DISABLED: "1",
  };
  const virtual = path.join(
    root,
    "backend/internal/httpapi/browser_mainline_fixture_test.go",
  );
  if (existsSync(virtual))
    throw new Error("browser overlay target is occupied");
  const overlay = path.join(dir, "overlay.json");
  await writeFile(
    overlay,
    JSON.stringify({
      Replace: {
        [virtual]: path.join(root, "scripts/browser/mainline-fixture_test.go"),
      },
    }),
  );
  fixture = launch(
    "bash",
    [
      "scripts/test-database.sh",
      "-overlay",
      overlay,
      "-run",
      "^TestBrowserMainlineFixture$",
      "-timeout=12m",
    ],
    {
      env: { ...env, TEST_DATABASE_PACKAGE: "./internal/httpapi" },
      log: "fixture.log",
    },
  );
  const metadata = await waitFor(
    async () =>
      JSON.parse(await readFile(path.join(dir, "fixture.json"), "utf8")),
    fixture,
  );
  const web = path.join(dir, "web");
  await mkdir(web);
  await cp(path.join(root, "apps"), path.join(web, "apps"), {
    recursive: true,
    filter: (source) =>
      !["node_modules", ".next", ".local"].includes(path.basename(source)) &&
      !path.basename(source).startsWith(".env"),
  });
  await cp(path.join(root, "packages"), path.join(web, "packages"), {
    recursive: true,
    filter: (source) => path.basename(source) !== "node_modules",
  });
  for (const file of ["package.json", "pnpm-workspace.yaml"])
    await cp(path.join(root, file), path.join(web, file));
  for (const entry of [
    "node_modules",
    "apps/merchant-web/node_modules",
    "packages/api-client/node_modules",
  ])
    await symlink(path.join(root, entry), path.join(web, entry), "dir");
  const webEnv = {
    ...env,
    MERCHANT_ORIGIN: origin,
    ADMIN_ORIGIN: origin.replace("localhost", "admin.localhost"),
    MERCHANT_BACKEND_URL: metadata.merchantBackend,
    ADMIN_BACKEND_URL: metadata.adminBackend,
  };
  const build = launch(
    "pnpm",
    ["--dir", "apps/merchant-web", "build", "--webpack"],
    { cwd: web, env: webEnv, log: "build.log" },
  );
  await completed(build);
  const next = launch(
    "pnpm",
    [
      "--dir",
      "apps/merchant-web",
      "start",
      "--hostname",
      "127.0.0.1",
      "--port",
      new URL(origin).port,
    ],
    { cwd: web, env: webEnv, log: "web.log" },
  );
  await waitFor(async () => {
    return await readyHTTP(origin + "/login", abort.signal);
  }, next);
  const tests = launch(
    "pnpm",
    [
      "exec",
      "playwright",
      "test",
      "--config",
      "scripts/browser/playwright.config.mjs",
    ],
    { env: webEnv, log: "browser.log" },
  );
  await completed(tests);
  exitCode = 0;
} catch (e) {
  error = e.message;
  console.error(error);
} finally {
  clearTimeout(deadline);
  process.off("SIGINT", onSignal);
  process.off("SIGTERM", onSignal);
  // Ask the Go fixture to finish before terminating its parent: test-database's
  // EXIT trap owns the database. Forced teardown still has an exact own ID.
  if (dir) {
    await writeFile(path.join(dir, "stop"), "stop");
    if (fixture) {
      const stopped = await settledWithin(fixture.done, 15000);
      if (!stopped || stopped.code !== 0) {
        cleanupVerified = false;
        exitCode = 1;
        error ||= "fixture teardown failed";
      }
    }
  }
  for (const child of children.toReversed()) await stop(child);
  if (dir) {
    const id = await readFile(path.join(dir, "container-id"), "utf8").catch(
      () => null,
    );
    if (id && /^[a-f0-9]{64}\s*$/.test(id)) {
      const result = await cleanupCommand("docker", ["rm", "-fv", id.trim()]);
      cleanupVerified =
        cleanupVerified &&
        !result.timedOut &&
        (result.code === 0 || result.message.includes("No such container"));
      if (!cleanupVerified) {
        exitCode = 1;
        error ||= "database cleanup unverified";
      }
    }
    await rm(dir, { recursive: true, force: true });
  }
  await writeFile(
    path.join(artifacts, "result.json"),
    JSON.stringify(
      {
        exitCode,
        error,
        elapsedSeconds: (Date.now() - start) / 1000,
        fixtureAndWebStopped:
          cleanupVerified &&
          children.every((c) => (c.closed && c.groupGone) || !!c.error),
      },
      null,
      2,
    ) + "\n",
  );
  console.log(
    "Browser mainline " +
      (exitCode === 0 ? "PASS" : "FAIL") +
      "; reports: " +
      artifacts,
  );
  process.exitCode = exitCode;
}
