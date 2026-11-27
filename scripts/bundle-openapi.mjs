import { spawnSync } from "node:child_process";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const repository = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const require = createRequire(import.meta.url);
const redocly = join(dirname(require.resolve("@redocly/cli/package.json")), "bin/cli.js");
const banner = "# 此文件由 root.yaml 经 pnpm contracts:bundle 生成；请勿手工修改。\n";

export async function bundleOpenAPI({
  source = join(repository, "contracts/openapi/root.yaml"),
  output = join(repository, "contracts/openapi/openapi.yaml"),
  check = false,
  quiet = false,
} = {}) {
  const directory = await mkdtemp(join(tmpdir(), "saasforge-openapi-bundle-"));
  try {
    const temporary = join(directory, "openapi.yaml");
    const result = spawnSync(process.execPath, [redocly, "bundle", source,
      "--output", temporary, "--ext", "yaml",
      "--component-renaming-conflicts-severity", "error"], {
      cwd: repository, encoding: "utf8", stdio: quiet ? "pipe" : "inherit",
    });
    if (result.error || result.status !== 0) {
      throw new Error("Redocly bundle failed: source references must resolve.", { cause: result.error });
    }
    const generated = banner + await readFile(temporary, "utf8");
    if (check) {
      const current = await readFile(output, "utf8").catch((error) => {
        if (error.code === "ENOENT") return null;
        throw error;
      });
      if (current !== generated) {
        throw new Error("OpenAPI bundle is stale; run pnpm contracts:generate and commit the generated files.");
      }
      if (!quiet) process.stdout.write("OpenAPI bundle is current; check made no repository writes.\n");
    } else {
      // Only publish after the whole source graph bundles successfully.
      await writeFile(output, generated);
    }
  } finally {
    await rm(directory, { recursive: true, force: true });
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const args = process.argv.slice(2);
  if (args.some((arg) => arg !== "--check")) {
    process.stderr.write("Usage: node scripts/bundle-openapi.mjs [--check]\n");
    process.exitCode = 1;
  } else {
    try { await bundleOpenAPI({ check: args.includes("--check") }); }
    catch (error) { process.stderr.write(error.message + "\n"); process.exitCode = 1; }
  }
}
