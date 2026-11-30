import { chooseLanguage } from "./language-dropdown.mjs";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { readFile } from "node:fs/promises";
import path from "node:path";

export async function checkStorageAdmin({
  page,
  admin,
  stage,
  reauthenticate,
}) {
  stage("storage navigation");
  await page
    .getByRole("navigation")
    .getByRole("link", { name: "平台配置", exact: true })
    .click();
  await page.waitForURL(admin + "/admin/zh-CN/platform-config");
  await page.getByRole("heading", { name: "项目文件存储" }).waitFor();
  await chooseLanguage(page, "English");
  await page.waitForURL(admin + "/admin/en-US/platform-config");
  await page.getByRole("button", { name: "Read", exact: true }).click();
  const panel = page.getByRole("region", { name: "Project file storage" });
  const candidate = panel.getByRole("combobox");
  const action = async (button, suffix, scope = panel, expected = 200) => {
    stage("storage " + suffix);
    const response = () => page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname ===
          "/api/v1/admin/platform-config/storage/" + suffix &&
        r.request().method() === "POST",
    );
    const initial = response();
    await scope.getByRole("button", { name: button, exact: true }).click();
    let result = await initial;
    if (result.status() === 403) {
      assert.equal((await result.json()).code, "REAUTHENTICATION_REQUIRED");
      const retry = response();
      await reauthenticate();
      result = await retry;
    }
    assert.equal(result.status(), expected);
  };
  await page.waitForFunction(() => document.querySelector("textarea")?.value.includes("project-a"));
  await page.getByLabel("Configuration JSON").fill(JSON.stringify({
    provider: "s3", bucket: "project-b", region: "us-east-1",
    endpoint: "https://s3.us-east-1.amazonaws.com",
    access_key: "browser-fixture", secret_key: randomBytes(32).toString("base64")
  }));
  await action("Save draft", "draft", page, 201);
  for (const [revision, command, route] of [
    [2, "Publish candidate", "publish"],
    [1, "Roll back to revision", "rollback"],
  ]) {
    stage("storage " + route);
    await candidate.selectOption(String(revision));
    await panel.getByLabel("Audit reason").fill("Browser test reconciliation");
    await action("Probe candidate", "probe");
    await action("Open maintenance", "maintenance/open");
    await action("Confirm manual copy", "maintenance/confirm");
    await action(command, route);
    await panel.getByText("Operation completed.", { exact: true }).waitFor();
  }

  stage("storage return navigation");
  await chooseLanguage(page, "简体中文");
  await page.waitForURL(admin + "/admin/zh-CN/platform-config");
  await page.getByRole("button", { name: "读取", exact: true }).click();
  const chinese = page.getByRole("region", { name: "项目文件存储" });
  await chinese.getByText("运行中", { exact: true }).waitFor();
  await page.locator('nav a[href="/admin/zh-CN"]').click();
  await page.waitForURL(admin + "/admin/zh-CN");
}

export async function checkWorkspaceFileTransfers({context, fixture, user, stage}) {
  stage("workspace file login");
  const account = await context.browser().newContext();
  try {
    const userPage = await account.newPage();
    const settings = "/en-US/app/workspaces/" + fixture.workspace + "/settings";
    await userPage.goto(user + "/en-US/login");
    await userPage.locator("input[name=email]").first().fill(fixture.userEmail);
    await userPage
      .locator("input[name=password]")
      .first()
      .fill(fixture.password);
    await userPage
      .locator("form")
      .filter({ has: userPage.locator("input[name=password]") })
      .first()
      .locator("[type=submit]")
      .click();
    await userPage.waitForURL(user + "/en-US/app/workspaces/" + fixture.workspace + "/ai");
    await userPage.locator('nav a[href="' + settings + '"]').click();
    await userPage.waitForURL(user + settings);
    const outside = await account.request.get(user + "/api/v1/workspaces/" + fixture.nonMemberWorkspace + "/files");
    assert.equal(outside.status(), 404);
    const files = userPage.getByRole("region", { name: "Workspace files" });
    const upload = async (name, mime, buffer) => {
      await files
        .locator("input[type=file]")
        .setInputFiles({ name, mimeType: mime, buffer });
      await files.getByRole("button", { name: "Upload", exact: true }).click();
      const row = files.getByRole("listitem").filter({ hasText: name });
      await row.waitFor({ timeout: 95000 });
      return row;
    };
    stage("attachment upload and download");
    const bytes = Buffer.from("project file transfer\n");
    const attachment = await upload("attachment.txt", "text/plain", bytes);
    const downloaded = userPage.waitForEvent("download", { timeout: 15000 });
    await attachment.getByRole("button", { name: "Download" }).click();
    const receipt = await downloaded;
    assert.deepEqual(await readFile(await receipt.path()), bytes);
    stage("private image preview");
    const image = await upload(
      "image.png",
      "image/png",
      Buffer.from(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNgCJgAAAE0AOGeVZdoAAAAAElFTkSuQmCC",
        "base64",
      ),
    );
    await image.getByRole("button", { name: "Preview" }).click();
    await userPage.waitForFunction(
      () => document.querySelector('img[alt="image.png"]')?.naturalWidth > 0,
    );
    await files.getByRole("button", { name: "Close preview" }).click();
    stage("multipart MP4 playback");
    const clipPath = path.join(fixture.scratch, "fixture.mp4");
    execFileSync(
      "ffmpeg",
      [
        "-hide_banner",
        "-loglevel",
        "error",
        "-f",
        "lavfi",
        "-i",
        "color=c=blue:s=160x90:r=10",
        "-t",
        "3",
        "-c:v",
        "libvpx-vp9",
        "-pix_fmt",
        "yuv420p",
        "-movflags",
        "+faststart",
        clipPath,
      ],
      { stdio: "pipe" },
    );
    const padding = Buffer.alloc(33 * 1024 * 1024);
    padding.writeUInt32BE(padding.length);
    padding.write("free", 4);
    const movie = Buffer.concat([await readFile(clipPath), padding]);
    const clipRow = await upload("sample.mp4", "video/mp4", movie);
    const range = userPage.waitForResponse(
      (r) => r.status() === 206 && r.request().resourceType() === "media",
    );
    await clipRow.getByRole("button", { name: "Play" }).click();
    await range;
    await userPage.locator("video").evaluate(async (el) => {
      el.muted = true;
      await el.play();
      el.currentTime = 1.5;
    });
    await userPage.waitForFunction(() => {
      const v = document.querySelector("video");
      return v && !v.paused && v.videoWidth > 0 && v.currentTime >= 1.5;
    });
    await files.getByRole("button", { name: "Close preview" }).click();
    stage("delete authorized file");
    userPage.once("dialog", (dialog) => dialog.accept());
    await attachment.getByRole("button", { name: "Delete" }).click();
    await attachment.waitFor({ state: "detached" });
  } finally {
    await account.close();
  }
}
