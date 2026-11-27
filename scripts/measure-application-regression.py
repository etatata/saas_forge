#!/usr/bin/env python3
"""Compare unchanged application test groups using two separate temporary stacks."""

from collections import defaultdict
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import statistics
import subprocess
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
GROUPS = {
    "crash": (
        "TestM1WorkerCrashRecoveryAcrossExternalEffects",
        ("stage_start/permit", "stage_start/accepted", "stage_start/artifact",
         "keyframe/accepted", "keyframe/artifact", "video/accepted", "video/known_id", "video/artifact"),
    ),
    "reject": (
        "TestMarketingRepairRejectsUnauthorizedOrRevokedSourceWithoutEffects",
        ("merchant", "stale-mfa", "disabled-creator", "removed-member",
         "license-revoked", "subjective", "wrong-file"),
    ),
}
REQUIRED_PHASES = {
    "crash": {"crash.setup", "crash.first_ready", "crash.barrier", "crash.pre_kill_verify",
              "crash.kill", "crash.lease_expiry", "crash.replacement_ready",
              "crash.replacement_complete", "crash.verify_replay"},
    "reject": {"compose.render.total", "compose.input.stage", "compose.input.probe",
               "compose.input.decode", "compose.encode", "compose.output.probe",
               "compose.output.decode", "compose.output.verify", "compose.docker.cli_start",
               "compose.docker.wait", "compose.docker.cleanup", "compose.publish_callback",
               "compose.reconcile", "repair.source.total"},
}


def read_cases(log, group):
    parent, children = GROUPS[group]
    expected = {parent, *(parent + "/" + case for case in children)}
    entries = re.findall(r"^[ \t]*--- (PASS|FAIL|SKIP): (\S+) \(([\d.]+)s\)$", log, re.M)
    if len(entries) != len(expected) or {name for _, name, _ in entries} != expected:
        raise ValueError(f"{group}: wrong test roster")
    if any(state != "PASS" for state, _, _ in entries):
        raise ValueError(f"{group}: skipped or failed test")
    return {name: float(seconds) for _, name, seconds in entries}


def read_timings(log, cases, group):
    phases = defaultdict(list)
    seen = defaultdict(set)
    for payload in re.findall(r"FIXTURE_TIMING (\{[^\n]+\})", log):
        event = json.loads(payload)
        case, phase, elapsed = (event[k] for k in ("test", "phase", "elapsed_ms"))
        if case not in cases or event["test_failed"] or elapsed < 0:
            raise ValueError(f"{group}: invalid fixture timing event")
        seen[case].add(phase)
        phases[phase].append(elapsed / 1000)
    for case in cases:
        if "/" in case and not REQUIRED_PHASES[group] <= seen[case]:
            raise ValueError(f"{group}: missing required phases for {case}")
    return {k: {"count": len(v), "totalSeconds": sum(v), "medianSeconds": statistics.median(v)}
            for k, v in sorted(phases.items())}


def write_json(path, payload):
    with path.open("x") as out:
        json.dump(payload, out, indent=2)
        out.write("\n")


def command_output(*argv):
    return subprocess.check_output(argv, cwd=ROOT, text=True).strip()


def clean_revision():
    status = command_output("git", "status", "--porcelain", "--", "backend", "scripts")
    if status:
        raise ValueError("Commit the benchmark source before measuring.")
    return command_output("git", "rev-parse", "HEAD")


def assert_idle():
    if command_output("docker", "ps", "--filter", "label=saasforge-purpose=migration-test", "--format", "{{.ID}}"):
        raise ValueError("Another database regression is already using Docker.")


def run_group(directory, group, env, tmp):
    parent, _ = GROUPS[group]
    args = ["bash", "scripts/test-database.sh", "-run", f"^{parent}$"]
    process_env = dict(env, TMPDIR=tmp, TEST_DATABASE_CONTAINER_ID_FILE=str(directory / "container-id.txt"))
    with (directory / "raw.log").open("x") as log:
        wall_started = time.time()
        begin = time.monotonic()
        rc = subprocess.run(args, cwd=ROOT, env=process_env, stdout=log, stderr=subprocess.STDOUT).returncode
        end = time.monotonic()
        clock_gap = time.time() - wall_started - (end - begin)
    return dict(command=args, group=group, exitCode=rc, startMonotonic=begin, endMonotonic=end,
                seconds=end - begin, clockGapSeconds=clock_gap)


def verify_group(directory, result):
    group = result["group"]
    container_file = directory / "container-id.txt"
    container = container_file.read_text().strip() if container_file.exists() else ""
    removed = False
    if re.fullmatch(r"[0-9a-f]{64}", container):
        inspect = subprocess.run(["docker", "inspect", "--type", "container", container], capture_output=True, text=True)
        removed = inspect.returncode != 0 and re.search(r"No such (object|container)", inspect.stderr) is not None
    result["containerID"] = container
    result["containerRemoved"] = removed
    try:
        if result["exitCode"] != 0 or not removed or abs(result["clockGapSeconds"]) >= 1:
            raise ValueError(f"{group}: command, cleanup or clock check failed")
        raw = (directory / "raw.log").read_text()
        result["cases"] = read_cases(raw, group)
        result["phases"] = read_timings(raw, result["cases"], group)
    except ValueError as error:
        result["error"] = str(error)
    write_json(directory / "result.json", result)
    return result


def run_sample(directory, mode, env):
    assert_idle()
    directory.mkdir()
    print(directory.name, flush=True)
    # Temporary directories, log verification and exact Docker inspection
    # are outside the measured command interval in both modes.
    with ExitStack() as stack:
        runs = []
        for group in GROUPS:
            target = directory / group
            target.mkdir()
            tmp = stack.enter_context(tempfile.TemporaryDirectory(prefix="tmp-", dir=target))
            runs.append((target, group, env, tmp))
        with ThreadPoolExecutor(max_workers=2 if mode == "parallel" else 1) as pool:
            futures = [pool.submit(run_group, *run) for run in runs]
            groups = [f.result() for f in futures]
    for group in groups:
        verify_group(directory / group["group"], group)
    begin = min(g["startMonotonic"] for g in groups)
    end = max(g["endMonotonic"] for g in groups)
    overlap = min(g["endMonotonic"] for g in groups) - max(g["startMonotonic"] for g in groups)
    result = dict(mode=mode, seconds=end - begin, overlapSeconds=max(0, overlap), groups=groups)
    distinct = len({g["containerID"] for g in groups}) == len(groups)
    if any("error" in g for g in groups) or not distinct or (overlap > 0) != (mode == "parallel"):
        result["error"] = "A group failed or its processes did not follow the expected schedule."
    write_json(directory / "result.json", result)
    if "error" in result:
        raise ValueError(f"{directory.name}: {result['error']}")
    print(f"{directory.name} completed in {result['seconds']:.2f}s", flush=True)
    return result


def main(args):
    if len(args) != 1:
        raise ValueError("Usage: measure-application-regression.py <new-output-directory>")
    out = Path(args[0]).resolve()
    out.mkdir()
    revision = clean_revision()
    assert_idle()
    media = os.environ.get("TEST_MEDIA_IMAGE", "")
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", media):
        raise ValueError("Set TEST_MEDIA_IMAGE to the fixed local media image ID.")
    postgres = command_output("docker", "image", "inspect", "--format", "{{.Id}}", "postgres:17.5-alpine")
    if command_output("docker", "image", "inspect", "--format", "{{.Id}}", media) != media:
        raise ValueError("The configured media image is unavailable.")
    env = {k: v for k, v in os.environ.items() if k != "DATABASE_URL" and not k.startswith("TEST_DATABASE_")}
    env.pop("TEST_M1_CRASH_CONFIG", None)
    fixed = dict(TEST_DATABASE_PACKAGE="./internal/application", TEST_DATABASE_FIXTURE_MODE="clone",
                 TEST_DATABASE_TMPFS="true", TEST_FIXTURE_TIMING="true", TEST_SYNTHETIC_MEDIA_CACHE="true",
                 TEST_MEDIA_IMAGE=media, GOMAXPROCS="2", GOFLAGS="-p=1")
    env.update(fixed)
    write_json(out / "environment.json", dict(revision=revision, startedAt=datetime.now(timezone.utc).isoformat(),
        go=command_output("go", "version"), docker=command_output("docker", "info", "--format", "CPUs={{.NCPU}} memory={{.MemTotal}}"),
        postgres=postgres, settings=fixed, goCache=command_output("go", "env", "GOCACHE")))
    samples = []
    for mode in ("serial", "parallel", "parallel", "serial"):
        if clean_revision() != revision:
            raise ValueError("Benchmark source revision changed.")
        samples.append(run_sample(out / f"{len(samples) + 1:02d}-{mode}", mode, env))
        if clean_revision() != revision:
            raise ValueError("Benchmark source revision changed during a sample.")
        if command_output("docker", "image", "inspect", "--format", "{{.Id}}", "postgres:17.5-alpine") != postgres:
            raise ValueError("PostgreSQL image changed during a sample.")
    medians = {mode: statistics.median(s["seconds"] for s in samples if s["mode"] == mode)
               for mode in ("serial", "parallel")}
    write_json(out / "comparison.json", dict(revision=revision, samples=samples, medianSeconds=medians,
        savedSeconds=medians["serial"] - medians["parallel"],
        savingsPercent=(1 - medians["parallel"] / medians["serial"]) * 100))


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        raise SystemExit(str(error))
