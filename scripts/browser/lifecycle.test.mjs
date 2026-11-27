import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import {
  mkdtempSync,
  writeFileSync,
  readFileSync,
  existsSync,
  rmSync,
} from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { spawnSync } from "node:child_process";
import { readyHTTP, cleanupCommand } from "./lifecycle.mjs";
test("a connected readiness request cannot outlive the caller deadline", async () => {
  const server = createServer(() => {});
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const abort = new AbortController();
  const timer = setTimeout(() => abort.abort(new Error("caller deadline")), 30);
  try {
    await assert.rejects(
      readyHTTP("http://127.0.0.1:" + server.address().port, abort.signal),
      /caller deadline/,
    );
  } finally {
    clearTimeout(timer);
    server.closeAllConnections();
    await new Promise((resolve) => server.close(resolve));
  }
});
test("a hung cleanup command is killed and cannot report verified cleanup", async () => {
  const outcome = await cleanupCommand(
    process.execPath,
    ["-e", "setInterval(()=>{},1000)"],
    50,
  );
  assert.equal(outcome.timedOut, true);
  assert.equal(outcome.code, null);
});

const databaseScript = fileURLToPath(
  new URL("../test-database.sh", import.meta.url),
);
const defaultDatabasePackages = [
  "./migrations-saasforge",
  "./internal/database",
  "./internal/dbgen",
  "./internal/testutil",
];
for (const [name, selected, wanted, fixtureMode = "", timeoutMinutes = ""] of [
  [
    "default database gate retains SaaSForge database packages",
    "",
    defaultDatabasePackages,
  ],
  [
    "migration fixture selects only its package",
    "./migrations-saasforge",
    ["./migrations-saasforge"],
  ],
  [
    "database comparison selects only its package",
    "./internal/database",
    ["./internal/database"],
  ],
  ["schema comparison uses the SaaSForge packages", "", defaultDatabasePackages, "schema"],
  ["extended database budget retains SaaSForge packages", "", defaultDatabasePackages, "", "55"],
  ["invalid database budget is rejected before creating resources", "", null, "", "0"],
  ["invalid fixture mode is rejected before creating resources", "", null, "../outside"],
  [
    "invalid fixture package is rejected before creating resources",
    "../outside",
    null,
  ],
]) {
  test(name, () => {
    const dir = mkdtempSync(path.join(tmpdir(), "saasforge-database-package-"));
    const goLog = path.join(dir, "go.json");
    const dockerLog = path.join(dir, "docker.jsonl");
    const header = `#!${process.execPath}\n`;
    writeFileSync(
      path.join(dir, "docker"),
      header +
        `const fs=require('node:fs');const a=process.argv.slice(2);fs.appendFileSync(process.env.FAKE_DOCKER_LOG,JSON.stringify(a)+'\\n');if(a[0]==='run'||a[0]==='rm')console.log('a'.repeat(64));if(a[0]==='port')console.log('127.0.0.1:16432');`,
      { mode: 0o700 },
    );
    writeFileSync(
      path.join(dir, "go"),
      header +
        `require('node:fs').appendFileSync(process.env.FAKE_GO_LOG,JSON.stringify({args:process.argv.slice(2), template:process.env.TEST_DATABASE_TEMPLATE, migration:process.env.DATABASE_URL})+'\\n');`,
      { mode: 0o700 },
    );
    try {
      const result = spawnSync(
        "bash",
        [databaseScript, "-run", "^TestBrowserMainlineFixture$"],
        {
          encoding: "utf8",
          timeout: 10000,
          env: {
            ...process.env,
            PATH: dir + path.delimiter + process.env.PATH,
            TEST_MEDIA_IMAGE: "sha256:" + "0".repeat(64),
            TEST_DATABASE_TMPFS: "false",
            TEST_DATABASE_FIXTURE_MODE: fixtureMode,
            TEST_DATABASE_TIMEOUT_MINUTES: timeoutMinutes,
            DATABASE_URL: "",
            TEST_DATABASE_PACKAGE: selected,
            TEST_DATABASE_CONTAINER_ID_FILE: path.join(dir, "container-id"),
            FAKE_GO_LOG: goLog,
            FAKE_DOCKER_LOG: dockerLog,
          },
        },
      );
      if (wanted === null) {
        assert.equal(result.status, 2, result.stderr);
        assert.equal(existsSync(goLog), false);
        assert.equal(existsSync(dockerLog), false);
      } else {
        assert.equal(result.status, 0, result.stderr);
        const calls = readFileSync(goLog, "utf8").trim().split("\n").map(JSON.parse);
        const dockerCalls = readFileSync(dockerLog, "utf8").trim().split("\n").map(JSON.parse);
        const readiness = dockerCalls.find((call) => call.includes("pg_isready"));
        assert.deepEqual(readiness.slice(2, 5), ["pg_isready", "-h", "127.0.0.1"]);
        const { args, template } = calls.at(-1);
        if (fixtureMode === "schema") {
          assert.equal(calls.length, 1);
          assert.equal(template, "");
        } else {
          assert.equal(calls.length, 2);
          assert.deepEqual(calls[0].args, ["run", "./cmd/saasforge-migrate"]);
          assert.match(template, /^fixture_[a-f0-9]{24}$/);
          assert.equal(new URL(calls[0].migration).pathname, "/" + template);
          assert.ok(dockerCalls.some((call) => call.some((arg) => arg.includes("ALLOW_CONNECTIONS false"))));
        }
        assert.deepEqual(args.filter((arg) => arg.startsWith("./")), wanted);
        assert.ok(args.includes("-count=1"));
        assert.ok(args.includes(`-timeout=${timeoutMinutes || "40"}m`));
      }
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });
}
