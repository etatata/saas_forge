import { checkScopedWorkspace } from "./scoped-workspace-live.mjs";
import assert from "node:assert/strict";
import { settledWithin } from "./lifecycle.mjs";

export async function checkMobileSwitcher(page, user) {
  for (const width of [320, 375]) {
    await page.setViewportSize({ width, height: 740 });
    await page.goto(user + "/zh-CN/pricing");
    const group = page.getByRole("navigation", { name: "语言", exact: true });
    await group.waitFor();
    const rect = await group.boundingBox();
    assert.ok(
      rect && rect.x >= 0 && rect.y >= 0 && rect.x + rect.width <= width && rect.y + rect.height <= 740,
      `At ${width}px the language navigation spans ${rect?.x} to ${rect?.x + rect?.width}px`,
    );
    const english = group.getByRole("link", { name: "English" });
    for (let i = 0; i < 15 && !(await english.evaluate((el) => el === document.activeElement)); i++)
      await page.keyboard.press("Tab");
    assert.ok(await english.evaluate((el) => el === document.activeElement));
    await page.keyboard.press("Enter");
    await page.waitForURL(user + "/en-US/pricing");
  }
  await page.setViewportSize({ width: 1280, height: 800 });
}

async function submitPassword(page, fixture) {
  await page.locator('input[name="email"]').first().fill(fixture.userEmail);
  await page.locator('input[name="password"]').first().fill(fixture.password);
  const response = page.waitForResponse(
    (r) => new URL(r.url()).pathname === "/api/v1/auth/login" && r.request().method() === "POST",
  );
  await page
    .locator("form")
    .filter({ has: page.locator('input[name="password"]') })
    .first()
    .locator('[type="submit"]')
    .click();
  assert.equal((await response).status(), 200);
}

export async function checkUserLocale({ page, context, fixture, user, stage }) {
  async function switchTo(locale, expected) {
    const target = page.getByRole("link", { name: locale === "en-US" ? "English" : "简体中文", exact: true });
    assert.equal(await target.getAttribute("href"), expected);
    await target.click();
    await page.waitForURL(user + expected);
    assert.equal(await page.locator("html").getAttribute("lang"), locale);
    assert.equal(
      await page
        .getByRole("link", { name: locale === "en-US" ? "English" : "简体中文", exact: true })
        .getAttribute("aria-current"),
      "page",
    );
  }
  stage("mobile keyboard");
  await checkMobileSwitcher(page, user);
  for (const suffix of ["", "/pricing", "/blog/launch?tag=one&tag=two"]) {
    stage("public " + suffix.split("?")[0]);
    await page.goto(user + "/zh-CN" + suffix);
    await switchTo("en-US", "/en-US" + suffix);
    if (suffix.startsWith("/blog")) await page.getByRole("heading", { name: "launch" }).waitFor();
    await switchTo("zh-CN", "/zh-CN" + suffix);
  }
  for (const route of ["login", "register"]) {
    stage("auth " + route);
    const params = new URLSearchParams([
      ["returnTo", "/zh-CN/app"],
      ["ignored", "unused"],
    ]);
    if (route !== "login") params.set("token", "sample+test");
    await page.goto(user + "/zh-CN/" + route + "?" + params);
    params.delete("ignored");
    params.set("returnTo", "/en-US/app");
    await switchTo("en-US", "/en-US/" + route + "?" + params);
    if (route === "register")
      await page.getByText("Complete the invitation to join your workspace.").waitFor();
  }
  stage("OAuth callback");
  const callback = await page.goto(user + "/en-US/oauth/callback?code=fixture&state=fixture");
  assert.doesNotMatch(await callback.text(), /href="\/zh-CN\/oauth\/callback/);
  await page.getByRole("main").getByRole("alert").waitFor();
  assert.equal(await page.getByRole("navigation", { name: "Language", exact: true }).count(), 0);
  assert.equal(await page.getByRole("link", { name: "简体中文", exact: true }).count(), 0);

  stage("user login");
  const loginTarget = "/app/workspaces/" + fixture.memberWorkspace + "/settings/team?from=signin";
  await page.goto(user + "/zh-CN/login?" + new URLSearchParams({ returnTo: "/zh-CN" + loginTarget }));
  await switchTo("en-US", "/en-US/login?" + new URLSearchParams({ returnTo: "/en-US" + loginTarget }));
  await submitPassword(page, fixture);
  await page.waitForURL(user + "/en-US" + loginTarget, { timeout: 15000 });
  const before = (await context.cookies(user)).find((c) => c.name === "saasforge_session");
  assert.ok(before?.httpOnly);
  stage("canonical dashboard and localized menus");
  const defaultPath = "/app/workspaces/" + fixture.memberWorkspace;
  const altPath = "/app/workspaces/" + fixture.secondWorkspace;
  for (const [entry, section] of [
    ["", "ai"],
    ["/ai/runs", "ai/runs"],
    ["/ai", "ai"],
    ["/credits", "credits"],
    ["/billing", "billing"],
  ]) {
    await page.goto(user + "/zh-CN/app" + entry);
    await page.waitForURL(user + "/zh-CN" + defaultPath + "/" + section, { timeout: 15000 });
  }
  stage("switch locale on the default workspace");
  await switchTo("en-US", "/en-US" + defaultPath + "/billing");
  const settings = "/en-US" + defaultPath + "/settings";
  await page.locator('aside a[href="' + settings + '"]').click();
  await page.waitForURL(user + settings);
  await page.getByRole("combobox").waitFor();
  assert.equal(await page.locator('a[href$="/settings/team"]').count(), 0);
  await checkScopedWorkspace({ page, user, fixture, switchTo, stage });
  assert.ok((await context.cookies(user)).some((c) => c.name === before.name && c.value === before.value));
  assert.equal((await context.request.get(user + "/api/v1/auth/session")).status(), 200);
  stage("select and persist a workspace");
  await page.goto(user + settings);
  const dropdown = page.getByRole("combobox", { name: "切换工作空间" });
  const draft = page.locator('input[name="workspaceName"]');
  await draft.fill("temporary draft");
  await dropdown.selectOption(fixture.secondWorkspace);
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "取消切换" }).click();
  assert.equal(await draft.inputValue(), "temporary draft");
  await dropdown.selectOption(fixture.secondWorkspace);
  const written = page.waitForResponse(
    (r) => new URL(r.url()).pathname === "/api/v1/workspaces/default" && r.request().method() === "POST",
  );
  await dialog.getByRole("button", { name: "放弃修改并切换" }).click();
  assert.equal((await written).status(), 200);
  await page.waitForURL(user + "/en-US" + altPath + "/settings");
  await page.locator('aside a[href="/en-US' + altPath + '/credits"]').click();
  await page.waitForURL(user + "/en-US" + altPath + "/credits");
  stage("password default on a new session");
  const fresh = await context.browser().newContext();
  try {
    const nextPage = await fresh.newPage();
    await nextPage.goto(user + "/en-US/login");
    await submitPassword(nextPage, fixture);
    await nextPage.waitForURL(user + "/en-US" + altPath + "/ai", { timeout: 20000 });
  } finally {
    await fresh.close();
  }
  stage("in-flight magic link");
  const magic = await context.browser().newContext();
  try {
    const mailPage = await magic.newPage();
    const path = "/api/v1/auth/magic-link/consume";
    let count = 0;
    const pending = Promise.withResolvers();
    const release = Promise.withResolvers();
    await mailPage.route(
      (url) => url.pathname === path,
      async (route) => {
        count++;
        pending.resolve();
        await release.promise;
        await route.continue();
      },
    );
    await mailPage.goto(user + "/zh-CN/magic-link?" + new URLSearchParams({ token: fixture.magicToken }), {
      waitUntil: "domcontentloaded",
    });
    assert.ok(
      await settledWithin(
        pending.promise.then(() => true),
        15000,
      ),
      "magic-link request started",
    );
    const consumed = mailPage.waitForResponse((r) => new URL(r.url()).pathname === path);
    try {
      await mailPage.getByRole("link", { name: "English", exact: true }).click({ noWaitAfter: true });
    } finally {
      release.resolve();
    }
    assert.equal((await consumed).status(), 200);
    await mailPage.waitForURL(user + "/en-US" + altPath + "/ai", { timeout: 20000 });
    assert.equal(count, 1);
    const magicSession = await magic.request.get(user + "/api/v1/auth/session");
    assert.equal(magicSession.status(), 200);
    assert.equal((await magicSession.json()).email, fixture.userEmail);
  } finally {
    await magic.close();
  }
  stage("OAuth callback and personal workspace initialization");
  const oauth = await context.browser().newContext();
  try {
    const oauthPage = await oauth.newPage();
    await oauthPage.goto(user + "/en-US/login");
    const callback = oauthPage.waitForResponse(
      (r) => new URL(r.url()).pathname === "/api/v1/auth/oauth/google/callback",
      { timeout: 20000 },
    );
    await oauthPage.getByRole("button", { name: "Google", exact: true }).click();
    assert.equal((await callback).status(), 200);
    await oauthPage.waitForURL(
      (url) => url.origin === user && /^\/en-US\/app\/workspaces\/[a-f0-9-]+\/ai$/.test(url.pathname),
      { timeout: 20000 },
    );
    const session = await oauth.request.get(user + "/api/v1/auth/session");
    assert.equal((await session.json()).email, "oauth-workspace@example.test");
    const personalPath = new URL(oauthPage.url()).pathname;
    await oauthPage.goto(user + "/en-US/app");
    await oauthPage.waitForURL(user + personalPath);
  } finally {
    await oauth.close();
  }
  console.log(
    "PASS localized public, auth, callback, user and authorized workspace routes, nonmember boundary and mobile keyboard",
  );
}
