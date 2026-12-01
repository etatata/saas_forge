import { chooseLanguage } from "./language-dropdown.mjs";
// Run through TestAdminLocaleBrowser or TestUserLocaleBrowser. The fixture is passed on stdin so that
// one-use links and test credentials never appear in argv, reports or traces.
import assert from "node:assert/strict"
import { spawn } from "node:child_process"
import { createHmac } from "node:crypto"
import { cp, mkdir, symlink } from "node:fs/promises"
import path from "node:path"
import http from "node:http"
import { setTimeout as delay } from "node:timers/promises"
import { chromium } from "@playwright/test"
import { settledWithin } from "./lifecycle.mjs"
import { checkStorageAdmin, checkWorkspaceFileTransfers } from "./project-storage-live.mjs"
import { checkUserLocale } from "./user-locale-live.mjs"

const data = []
for await (const part of process.stdin) data.push(part)
const fixture = JSON.parse(Buffer.concat(data))
const admin = fixture.adminOrigin
const user = "http://localhost:" + fixture.port
const root = process.cwd()
const app = path.join(fixture.scratch, "apps/web")

function authenticatorCode(base32) {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
  const bits = [...base32.trim()].map(c => {
    const index = alphabet.indexOf(c)
    assert.ok(index >= 0)
    return index.toString(2).padStart(5, "0")
  }).join("")
  const key = Buffer.from(bits.match(/.{8}/g).map(byte => parseInt(byte, 2)))
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)))
  const digest = createHmac("sha1", key).update(counter).digest()
  const number = digest.readUInt32BE(digest.at(-1) & 15) & 0x7fffffff
  return (number % 1000000).toString().padStart(6, "0")
}

async function checkAdminLocale(page, context) {
  const englishMail = async (link, route) => {
    await page.goto(link)
    await chooseLanguage(page, "English")
    await page.waitForURL(url => url.pathname === "/en-US/admin/" + route && url.search === new URL(link).search)
  }
  stage = "verify email"
  await englishMail(fixture.verify, "verify-email")
  await page.getByRole("button", { name: "Verify email", exact: true }).click()
  await page.getByText("Email verified. You can sign in now.").waitFor()
  stage = "reset password"
  await englishMail(fixture.reset, "reset-password")
  await page.locator('input[name="newPassword"]').fill(fixture.password + "2")
  await page.getByRole("button", { name: "Update password", exact: true }).click()
  await page.getByText("Password updated and previous sessions revoked. Sign in again.").waitFor()

  stage = "activate invited admin"
  await englishMail(fixture.activate, "activate")
  await page.getByRole("button", { name: "Start activation" }).click()
  const secret = await page.getByLabel("MFA key", { exact: true }).innerText()
  await page.locator('[name="newPassword"]').fill(fixture.password)
  await page.locator('[name="confirmPassword"]').fill(fixture.password)
  const activationCounter = Math.floor(Date.now() / 30000)
  await page.locator('[name="code"]').fill(authenticatorCode(secret))
  await page.getByRole("button", { name: "Complete activation" }).click()
  await page.getByText("Account activated. Sign in with your email, new password, and a fresh authenticator code.").waitFor()

  stage = "user session isolation"
  const login = await context.request.post(user + "/api/v1/auth/login", { data: { email: fixture.userEmail, password: fixture.password } })
  assert.equal(login.status(), 200)
  assert.equal((await login.json()).identityDomain, "user")
  assert.ok((await context.cookies(user)).some(c => c.name === "saasforge_session" && c.httpOnly))
  assert.equal((await context.request.get(admin + "/api/v1/admin/auth/session", {headers:{origin:admin}})).status(), 401)
  assert.equal((await context.request.get(user + "/en-US/admin/login")).status(), 404)
  assert.equal((await context.request.get(admin + "/api/v1/admin/platform-config/storage/cutover?revision=0", { headers: { origin: admin } })).status(), 401)

  stage = "MFA deep-link login"
  const resource = "/en-US/admin/ai-calls/test-attempt?callWorkspaceId=test-space"
  await page.goto(admin + resource)
  await page.waitForURL(admin + "/en-US/admin/login?returnTo=" + encodeURIComponent(resource))
  await page.locator('input[name="email"]').first().fill(fixture.email)
  await page.locator('input[name="password"]').first().fill(fixture.password)
  while (Math.floor(Date.now() / 30000) <= activationCounter) await delay(500)
  const loginCounter = Math.floor(Date.now() / 30000)
  await page.locator('input[name="code"]').first().fill(authenticatorCode(secret))
  await page.getByRole("button", { name: "Sign in", exact: true }).click()
  await page.waitForURL(admin + resource)
  const nav = page.getByRole("navigation", { name: "Admin navigation" })
  await nav.getByRole("link", { name: "Workspaces" }).waitFor()
  assert.equal(await nav.getByRole("link", { name: "AI calls" }).count(), 0)
  const adminCookie = (await context.cookies(admin)).find(c => c.name === "saasforge_admin_session")
  assert.ok(adminCookie?.httpOnly && adminCookie.domain === "admin.localhost" && adminCookie.sameSite === "Lax")
  assert.ok(!(await context.cookies(user)).some(c => c.name === "saasforge_admin_session"))

  stage = "language switch and session continuity"
  await chooseLanguage(page, "简体中文")
  await page.waitForURL(admin + resource.replace("en-US", "zh-CN"))
  await page.locator('nav a[href="/zh-CN/admin"]').click()
  await page.getByRole("main").getByRole("link", { name: "用户空间" }).waitFor()
  const session = await context.request.get(admin + "/api/v1/admin/auth/session", {headers:{origin:admin}})
  assert.equal(session.status(), 200)
  const result = await session.json()
  assert.equal(result.identityDomain, "admin")
  assert.equal(result.email, fixture.email)
  if (fixture.surface === "storage") {
    assert.ok(result.permissions.includes("platform-config.configure"))
    await checkStorageAdmin({
      page, admin, stage: name => { stage = name },
      reauthenticate: async () => {
        const modal = page.getByRole("dialog", { name: "Reauthenticate" })
        await modal.getByLabel("Current password").fill(fixture.password)
        while (Math.floor(Date.now() / 30000) <= loginCounter) await delay(500)
        await modal.getByLabel("New MFA code").fill(authenticatorCode(secret))
        await modal.getByRole("button", { name: "Verify and continue" }).click()
      },
    })
  } else {
    assert.deepEqual(result.permissions, ["user.read"])
    assert.equal(await page.locator('nav a[href$="/platform-config"]').count(), 0)
    assert.equal((await context.request.get(admin + "/api/v1/admin/platform-config/storage/cutover?revision=0", { headers: { origin: admin } })).status(), 403)
  }
  assert.ok((await context.cookies(admin)).some(c => c.name === adminCookie.name && c.value === adminCookie.value))
  stage = "sign out"
  await page.goto(admin + "/en-US/admin/login")
  await page.getByRole("button", { name: "Sign out", exact: true }).click()
  await page.getByRole("button", { name: "Sign in", exact: true }).waitFor()
  assert.equal((await context.request.get(admin + "/api/v1/admin/auth/session", { headers: { origin: admin } })).status(), 401)
  console.log("PASS real email verification, reset, activation, MFA, host cookies, return path, permissions and language switch")
}

let stage = "prepare isolated Next app"
let browser, next, nextDone
try {
  // next dev has one lock per app. A temporary source copy leaves running
  // development servers, their .env files and build directories untouched.
  await mkdir(app, { recursive: true })
  for (const entry of ["app", "components", "hooks", "lib", "public", "proxy.ts", "next.config.ts", "package.json", "tsconfig.json", "postcss.config.mjs"]) {
    await cp(path.join(root, "apps/web", entry), path.join(app, entry), { recursive: true })
  }
  for (const [src, dst] of [["node_modules", "node_modules"], ["packages", "packages"], ["apps/web/node_modules", "apps/web/node_modules"]]) {
    await symlink(path.join(root, src), path.join(fixture.scratch, dst))
  }
  stage = "start Next"
  next = spawn(process.execPath, [path.join(app, "node_modules/next/dist/bin/next"), "dev", "--webpack", "-H", "127.0.0.1", "-p", fixture.port], {
    cwd: app, stdio: "ignore",
    env: { PROJECT_FILE_BROWSER_ORIGINS: fixture.storageOrigins || "", PATH: process.env.PATH, HOME: process.env.HOME, NODE_ENV: "development", NEXT_TELEMETRY_DISABLED: "1", USER_ORIGIN: user, ADMIN_ORIGIN: admin, USER_BACKEND_URL: fixture.userBackend, ADMIN_BACKEND_URL: fixture.adminBackend },
  })
  nextDone = new Promise(resolve => next.once("close", resolve))
  let ready = false
  for (let i = 0; i < 120; i++) {
    assert.equal(next.exitCode, null)
    const status = await new Promise(resolve => {
      const request = http.get("http://127.0.0.1:" + fixture.port + "/api/v1/admin/auth/session", {
        headers: { host: new URL(admin).host, origin: admin },
      }, response => { response.resume(); resolve(response.statusCode) })
      request.once("error", () => resolve(0))
    })
    if (status === 401) { ready = true; break }
    // A cold dev build can return 500 during setup. Only the real 401 marks the API ready.
    await delay(500)
  }
  assert.ok(ready)

  stage = "launch Chromium"
  browser = await chromium.launch()
  const context = await browser.newContext()
  const page = await context.newPage()
  page.setDefaultTimeout(45000)
  page.setDefaultNavigationTimeout(60000)
  if (fixture.surface === "transfers") {
    await checkWorkspaceFileTransfers({ context, fixture, user, stage: name => { stage = name } })
  } else if (fixture.surface === "user") {
    await checkUserLocale({ page, context, fixture, user, stage: name => { stage = name } })
  } else {
    await checkAdminLocale(page, context)
  }
} catch (error) {
  // Playwright call logs may include the value of a field or an email URL.
  console.error("Locale browser failure at " + stage + " (" + error.name + ")")
  process.exitCode = 1
} finally {
  await browser?.close()
  if (next && next.exitCode === null) {
    next.kill("SIGTERM")
    if (await settledWithin(nextDone.then(() => true), 10000) === null) { next.kill("SIGKILL"); await nextDone }
  }
}
