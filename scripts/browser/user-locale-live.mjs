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
  await page.waitForURL(user + "/en-US" + loginTarget, { timeout: 15000 });
  const before = (await context.cookies(user)).find((c) => c.name === "saasforge_session");
  assert.ok(before?.httpOnly);
  stage("user dashboard");
  await page.goto(user + "/zh-CN/app");
  await switchTo("en-US", "/en-US/app");
  const memberCard = page
    .getByRole("link")
    .filter({ has: page.getByRole("heading", { name: "memberWorkspace" }) });
  await memberCard.click();
  const teamPath = "/app/workspaces/" + fixture.memberWorkspace + "/settings/team";
  await page.locator('aside a[href="/en-US' + teamPath + '"]').click();
  await page.waitForURL(user + "/en-US" + teamPath);
  const workspacePath = teamPath + "?tab=members";
  const workspaceAPI = "/api/v1/workspaces/" + fixture.memberWorkspace;
  for (const locale of ["zh-CN", "en-US"]) {
    stage("workspace " + locale);
    const permitted = page.waitForResponse((r) => new URL(r.url()).pathname === workspaceAPI);
    if (locale === "zh-CN") await page.goto(user + "/zh-CN" + workspacePath);
    else await switchTo(locale, "/en-US" + workspacePath);
    assert.equal((await permitted).status(), 200);
    await page.getByRole("heading", { name: /团队与访问|Team (and|&) access/i }).waitFor();
  }
  stage("nonmember workspace");
  for (const locale of ["zh-CN", "en-US"]) {
    const rejected = page.waitForResponse(
      (r) => new URL(r.url()).pathname === "/api/v1/workspaces/" + fixture.otherWorkspace,
    );
    await page.goto(user + "/" + locale + "/app/workspaces/" + fixture.otherWorkspace + "/settings/team");
    assert.ok([403, 404].includes((await rejected).status()));
    await page.getByRole("main").getByRole("alert").waitFor();
    assert.equal(await page.getByRole("heading", { name: /团队与访问|Team (and|&) access/i }).count(), 0);
  }
  assert.ok((await context.cookies(user)).some((c) => c.name === before.name && c.value === before.value));
  assert.equal((await context.request.get(user + "/api/v1/auth/session")).status(), 200);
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
    await mailPage.waitForURL(user + "/en-US/login", { timeout: 15000 });
    assert.equal(count, 1);
    const magicSession = await magic.request.get(user + "/api/v1/auth/session");
    assert.equal(magicSession.status(), 200);
    assert.equal((await magicSession.json()).email, fixture.userEmail);
  } finally {
    await magic.close();
  }
  console.log(
    "PASS localized public, auth, callback, user and authorized workspace routes, nonmember boundary and mobile keyboard",
  );
}
