import assert from "node:assert/strict";

export async function checkScopedWorkspace({ page, user, fixture, switchTo, stage }) {
  const defaultPath = "/app/workspaces/" + fixture.memberWorkspace;
  const altPath = "/app/workspaces/" + fixture.secondWorkspace;
  stage("permitted non-default workspace");
  const teamPath = altPath + "/settings/team";
  const workspacePath = teamPath + "?tab=members&filter=active&filter=pending";
  const workspaceAPI = "/api/v1/workspaces/" + fixture.secondWorkspace;
  for (const locale of ["zh-CN", "en-US"]) {
    stage("workspace " + locale);
    const permitted = page.waitForResponse((r) => new URL(r.url()).pathname === workspaceAPI);
    if (locale === "zh-CN") await page.goto(user + "/zh-CN" + workspacePath);
    else await switchTo(locale, "/en-US" + workspacePath);
    assert.equal((await permitted).status(), 200);
    await page.getByRole("heading", { name: /团队与访问|Team (and|&) access/i }).waitFor();
  }
  for (const target of ["ai", "credits", "billing", "notifications"]) {
    await page
      .locator('aside a[href="/en-US' + defaultPath + "/" + target + '"]')
      .first()
      .waitFor();
  }
  await page.locator('aside a[href="/en-US' + altPath + '/settings"]').waitFor();
  await page.locator('aside a[href="/en-US/app/account"]').waitFor();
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
}
