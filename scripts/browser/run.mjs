import { settledWithin, cleanupCommand } from "./lifecycle.mjs";
import { spawn } from "node:child_process";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { existsSync, createWriteStream } from "node:fs";
import path from "node:path";
import os from "node:os";
import { fileURLToPath } from "node:url";

const root = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../..",
);
const artifacts = path.resolve(
  process.env.E2E_TEST_ARTIFACT_DIR ||
    process.env.BROWSER_TEST_ARTIFACT_DIR ||
    path.join(
      root,
      ".local/saasforge-e2e",
      new Date().toISOString().replaceAll(":", "-") + "-" + process.pid,
    ),
);
if (existsSync(path.join(artifacts, "result.json")))
  throw new Error(
    "use a new E2E_TEST_ARTIFACT_DIR; previous evidence is immutable",
  );
await mkdir(artifacts, { recursive: true });

const localeTests = {
  "--language-dropdown": "^(TestUserLocaleBrowser|TestAdminLocaleBrowser|TestProjectStorageBrowser)$",
  "--project-files": "^(TestAdminLocaleBrowser|TestProjectStorageBrowser|TestProjectFileTransfersBrowser)$",
  "--project-transfers": "^TestProjectFileTransfersBrowser$",
  "--storage-admin": "^TestProjectStorageBrowser$",
  "--admin-locale": "^TestAdminLocaleBrowser$",
  "--user-locale": "^TestUserLocaleBrowser$",
};
const selectedTests = localeTests[process.argv[2]] ?? "^(TestSaaSForgeCurrentMainline|TestAdminLocaleBrowser|TestUserLocaleBrowser|TestProjectStorageBrowser|TestProjectFileTransfersBrowser)$";
const children = [];
let dir;
let fixture;
let exitCode = 1;
let error = "";
let cleanupVerified = true;
const start = Date.now();
const abort = new AbortController();
const deadline = setTimeout(
  () => abort.abort(new Error("SaaSForge E2E deadline")),
  9 * 60000,
);
const onSignal = () => abort.abort(new Error("SaaSForge E2E interrupted"));
process.on("SIGINT", onSignal);
process.on("SIGTERM", onSignal);

function launch(command, args, { env = process.env, log } = {}) {
  abort.signal.throwIfAborted();
  const stream = createWriteStream(path.join(artifacts, log));
  const proc = spawn(command, args, {
    cwd: root,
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

function groupAlive(pid) {
  try {
    process.kill(-pid, 0);
    return true;
  } catch (cause) {
    return cause.code !== "ESRCH";
  }
}

async function stop(child) {
  if (!child || child.error || child.groupGone) return;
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
  if (!child.closed || !child.groupGone) {
    cleanupVerified = false;
    exitCode = 1;
    error ||= "process group cleanup unverified";
    child.proc.stdout.destroy();
    child.proc.stderr.destroy();
    child.proc.unref();
  }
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

try {
  dir = await mkdtemp(path.join(os.tmpdir(), "saasforge-e2e-"));
  fixture = launch(
    "bash",
    [
      "scripts/test-database.sh",
      "-run",
      selectedTests,
      "-timeout=12m",
    ],
    {
      env: {
        ...process.env,
        E2E_TEST_ARTIFACT_DIR: artifacts,
        TEST_DATABASE_PACKAGE: "./internal/e2e",
        TEST_DATABASE_CONTAINER_ID_FILE: path.join(dir, "container-id"),
      },
      log: "e2e.log",
    },
  );
  await completed(fixture);
  exitCode = 0;
} catch (cause) {
  error = cause instanceof Error ? cause.message : String(cause);
  console.error(error);
} finally {
  clearTimeout(deadline);
  process.off("SIGINT", onSignal);
  process.off("SIGTERM", onSignal);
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
        databaseAndTestStopped:
          cleanupVerified &&
          children.every((child) => (child.closed && child.groupGone) || !!child.error),
      },
      null,
      2,
    ) + "\n",
  );
  console.log(
    "SaaSForge E2E " +
      (exitCode === 0 ? "PASS" : "FAIL") +
      "; reports: " +
      artifacts,
  );
  process.exitCode = exitCode;
}
