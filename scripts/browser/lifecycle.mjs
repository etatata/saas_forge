import { spawn } from "node:child_process";
export async function readyHTTP(url, signal, timeout = 2000) {
  const r = await fetch(url, {
    signal: AbortSignal.any([signal, AbortSignal.timeout(timeout)]),
  });
  return r.status === 200;
}
export async function settledWithin(promise, milliseconds) {
  let timer;
  try {
    return await Promise.race([
      promise,
      new Promise((resolve) => {
        timer = setTimeout(() => resolve(null), milliseconds);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
}
export function cleanupCommand(command, args, timeout = 10000) {
  return new Promise((resolve) => {
    const proc = spawn(command, args, { stdio: ["ignore", "ignore", "pipe"] });
    let message = "",
      settled = false;
    const finish = (result) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve(result);
    };
    const timer = setTimeout(() => {
      proc.kill("SIGKILL");
      proc.stderr.destroy();
      proc.unref();
      finish({ code: null, timedOut: true, message });
    }, timeout);
    proc.stderr.on("data", (data) => {
      message += data;
    });
    proc.once("error", () => finish({ code: -1, timedOut: false, message }));
    proc.once("close", (code) => finish({ code, timedOut: false, message }));
  });
}
