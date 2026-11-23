import { test, expect } from "@playwright/test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { randomUUID } from "node:crypto";
const fixture = () =>
  JSON.parse(
    readFileSync(process.env.BROWSER_MAINLINE_DIR + "/fixture.json", "utf8"),
  );
async function facts() {
  const f = fixture();
  const r = await fetch(f.merchantBackend + "/__browser/facts", {
    headers: { "X-Fixture-Key": f.controlKey },
  });
  assert.equal(r.status, 200);
  return r.json();
}
async function enter(page) {
  const f = fixture();
  await page.goto("/login");
  await page.getByLabel("邮箱", { exact: true }).fill(f.email);
  await page.getByLabel("密码", { exact: true }).fill(f.password);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByRole("link", { name: "进入工作空间", exact: true }).click();
  await page.getByRole("link", { name: "创作", exact: true }).click();
  await expect(page.getByLabel("创作提示词", { exact: true })).toBeVisible();
}

async function enterAdmin(page, f, account) {
  await page.goto(f.origin.replace("localhost", "admin.localhost") + "/admin/login");
  await page.getByLabel("邮箱", { exact: true }).fill(f[account + "Email"]);
  await page.getByLabel("密码", { exact: true }).fill(f.password);
  await page.getByLabel("MFA 验证码", { exact: true }).fill(f[account + "Code"]);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.getByRole("link", { name: "进入运营后台", exact: true }).click();
}

test("管理员从商家空间恢复原任务的失败项并重放提交回执", async ({ page, browser }) => {
  const f = fixture();
  const path = `/api/v1/admin/workspaces/${f.workspaceId}/projects/${f.recoveryProjectId}/tasks/${f.recoveryTaskId}/dag-recovery`;
  const openTask = async (admin, account) => {
    await enterAdmin(admin, f, account);
    await admin.getByLabel("商家与账号").getByRole("link", { name: "商家空间", exact: true }).click();
    await admin.getByLabel("空间名称或完整空间 ID").fill(f.workspaceId);
    await admin.getByRole("button", { name: "查询", exact: true }).click();
    await admin.getByRole("region", { name: "空间列表", exact: true }).getByRole("button").first().click();
    const task = admin.getByRole("region", { name: "关联任务", exact: true })
      .getByRole("listitem").filter({ hasText: f.recoveryTaskId });
    await expect(task.getByText("执行失败", { exact: true })).toBeVisible();
    return task;
  };

  const limited = await browser.newContext();
  try {
    const reader = await limited.newPage();
    const task = await openTask(reader, "recoveryReader");
    await expect(task.getByRole("button", { name: "恢复失败项", exact: true })).toHaveCount(0);
    const response = await reader.request.get(new URL(path, reader.url()).href, { headers: { Origin: new URL(reader.url()).origin } });
    expect(response.status()).toBe(403);
  } finally {
    await limited.close();
  }

  const task = await openTask(page, "recoveryAdmin");
  await task.getByRole("button", { name: "恢复失败项", exact: true }).click();
  const recovery = task.getByRole("region", { name: "恢复失败项", exact: true });
  await expect(recovery.getByText(/^恢复截止时间 /)).toBeVisible();
  let original;
  await page.route(`**${path}`, async route => {
    if (route.request().method() !== "POST") return route.continue();
    const committed = await route.fetch();
    expect(committed.status()).toBe(200);
    original = await committed.json();
    await route.abort("connectionreset");
  }, { times: 1 });
  const confirm = recovery.getByRole("button", { name: "确认恢复", exact: true });
  await confirm.click();
  await expect(recovery.getByRole("alert")).toBeVisible();
  const replay = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname === path);
  await confirm.click();
  expect(await (await replay).json()).toEqual(original);
  await expect(recovery.getByRole("status")).toHaveText("已提交恢复，原任务进入第 2 个执行代次。");
  await recovery.getByRole("button", { name: "返回", exact: true }).click();
  await expect(task.getByRole("button", { name: "恢复失败项", exact: true })).toHaveCount(0);
});

test("运营通过调用和任务核对同截止费用，调用查看者不能读取账务", async ({ page, browser }) => {
  const f = fixture();
  const attemptPath = `/api/v1/admin/ai-calls/${f.callAttemptId}`;
  const periodPath = "/api/v1/admin/model-costs";
  const expense = {
    eventId: f.callExpenseId, state: "unknown", actual: null,
    currency: "USD", estimate: { amount: "2.5" },
  };

  await enterAdmin(page, f, "costAdmin");
  const nav = page.getByRole("navigation", { name: "后台导航" });
  await expect(nav.getByRole("link", { name: "模型成本", exact: true })).toBeVisible();
  await nav.getByRole("link", { name: "AI 调用", exact: true }).click();
  await page.getByLabel("登记起始日期", { exact: true }).fill(f.callFromDate);
  await page.getByLabel("登记截止日期（不含）", { exact: true }).fill(f.callBeforeDate);
  await page.getByLabel("空间 ID", { exact: true }).fill(f.workspaceId);
  await page.getByLabel("AI 作业 ID", { exact: true }).fill(f.callJobId);
  await page.getByRole("combobox", { name: "费用查看用途", exact: true }).selectOption("billing_review");
  await page.getByRole("button", { name: "查询", exact: true }).click();
  const call = page.getByRole("row").filter({ hasText: f.callJobId });
  await expect(call).toHaveCount(1);
  await expect(call.getByText("synthetic-report-attempt", { exact: true })).toBeVisible();
  await expect(call.getByText("估算 2.5 USD", { exact: true })).toBeVisible();
  await expect(call.getByText(`账务单元 ${f.callBillingUnitId}`, { exact: true })).toBeVisible();
  await call.getByRole("link", { name: "查看尝试 1", exact: true }).click();
  const evidence = page.getByRole("region", { name: "调用证据", exact: true });
  await expect(evidence.getByText(/^提交请求 #/u)).toBeVisible();
  await expect(evidence.getByText(/^同步响应 #/u)).toBeVisible();
  await expect(evidence.getByText(/^状态查询 #/u)).toHaveText(["状态查询 #3", "状态查询 #4"]);
  await expect(evidence.getByText("正文状态", { exact: true })).toHaveCount(5);
  await expect(evidence.getByText("未留存", { exact: true })).toHaveCount(5);
  await expect(evidence.getByText("无独立采集记录", { exact: true })).toHaveCount(4);
  await expect(evidence.getByText(/^结果 #/u)).toBeVisible();
  await expect(evidence.getByText("完整、超限", { exact: true })).toBeVisible();
  await expect(evidence.getByText("synthetic report timing", { exact: true })).toHaveCount(0);
  await page.getByRole("link", { name: "返回 AI 调用列表", exact: true }).click();
  await expect(page.getByLabel("AI 作业 ID", { exact: true })).toHaveValue(f.callJobId);
  await expect(page.getByRole("combobox", { name: "费用查看用途", exact: true })).toHaveValue("billing_review");
  await call.getByRole("link", { name: "查看尝试 1", exact: true }).click();
  await page.getByRole("link", { name: "返回任务时间线", exact: true }).click();
  await expect(page.getByText(f.callTaskId, { exact: true })).toBeVisible();
  await page.getByRole("link", { name: "返回视频任务", exact: true }).click();
  await page.getByLabel("任务 ID", { exact: true }).fill(f.callTaskId);
  await page.getByRole("combobox", { name: "列表费用查看用途", exact: true }).selectOption("operations_review");
  await page.getByRole("button", { name: "查询", exact: true }).click();
  const taskRow = page.getByRole("row").filter({ has: page.getByRole("link", { name: f.callTaskId, exact: true }) });
  await expect(taskRow.getByText("结算中", { exact: true })).toBeVisible();
  await expect(taskRow.getByText("净消耗 无关联流水", { exact: true })).toBeVisible();
  await taskRow.getByText("1 条关联费用", { exact: true }).click();
  await expect(taskRow.getByText("实际待确认 · 估算 2.5 USD", { exact: true })).toBeVisible();
  await page.getByRole("link", { name: f.callTaskId, exact: true }).click();

  const taskCosts = page.getByRole("region", { name: "任务费用及关联 Credits", exact: true });
  const snapshotResponse = page.waitForResponse(r =>
    r.request().method() === "GET" && new URL(r.url()).pathname.startsWith("/api/v1/admin/video-task-reports/"));
  await taskCosts.getByRole("combobox", { name: "查看用途", exact: true }).selectOption("billing_review");
  await taskCosts.getByRole("button", { name: "生成费用快照", exact: true }).click();
  const snapshot = await snapshotResponse;
  expect(snapshot.status()).toBe(200);
  const { report, items } = await snapshot.json();
  expect(items.map(item => item.id)).toEqual([f.callTaskId]);
  expect(items[0].costEvidence).toHaveLength(1);
  expect(items[0].costEvidence[0]).toMatchObject(expense);
  expect(report.costs.linkedCredits.ledgerCount).toBe(0);
  await expect(taskCosts.getByText(f.callExpenseId, { exact: true })).toBeVisible();
  await expect(taskCosts.getByText("无关联流水", { exact: true })).toBeVisible();

  const periodResponse = page.waitForResponse(r => new URL(r.url()).pathname === periodPath);
  await taskCosts.getByRole("link", { name: "在模型成本中核对", exact: true }).click();
  const period = await periodResponse;
  expect(period.status()).toBe(200);
  const periodURL = new URL(period.url());
  expect(periodURL.searchParams.get("asOf")).toBe(report.summary.asOf);
  expect(periodURL.searchParams.get("snapshotId")).toBe(report.id);
  expect(periodURL.searchParams.get("eventId")).toBe(f.callExpenseId);
  const periodData = await period.json();
  expect(periodData.asOf).toBe(report.summary.asOf);
  expect(periodData.expenses).toHaveLength(1);
  expect(periodData.expenses[0].evidence).toMatchObject(expense);
  expect(periodData.linkedCredits.ledgerCount).toBe(0);
  const modelExpense = page.locator(`#expense-${f.callExpenseId}`);
  await expect(modelExpense.getByText("2.5 USD", { exact: true })).toBeVisible();
  await modelExpense.getByRole("link", { name: "查看调用详情", exact: true }).click();

  const callCosts = page.getByRole("region", { name: "费用及关联 Credits", exact: true });
  const callCostResponse = page.waitForResponse(r => new URL(r.url()).pathname === `${attemptPath}/costs`);
  await callCosts.getByRole("combobox", { name: "查看用途", exact: true }).selectOption("billing_review");
  await callCosts.getByRole("button", { name: "查看费用", exact: true }).click();
  const callCost = await callCostResponse;
  expect(callCost.status()).toBe(200);
  const callCostURL = new URL(callCost.url());
  expect(callCostURL.searchParams.get("asOf")).toBe(report.summary.asOf);
  expect(callCostURL.searchParams.get("snapshotId")).toBe(report.id);
  expect(callCostURL.searchParams.get("eventId")).toBe(f.callExpenseId);
  const callCostData = await callCost.json();
  expect(callCostData.asOf).toBe(report.summary.asOf);
  expect(callCostData.expenses).toEqual([periodData.expenses[0].evidence]);
  expect(callCostData).not.toHaveProperty("linkedCredits");
  await expect(callCosts.getByText(f.callBillingUnitId, { exact: true })).toBeVisible();
  await expect(callCosts.getByText("2.5 USD", { exact: true })).toBeVisible();

  const limited = await browser.newContext();
  try {
    const admin = await limited.newPage();
    await enterAdmin(admin, f, "callAdmin");
    await expect(admin.getByRole("navigation", { name: "后台导航" })
      .getByRole("link", { name: "模型成本", exact: true })).toHaveCount(0);
    await admin.goto(page.url());
    await expect(admin.getByRole("region", { name: "调用证据", exact: true })
      .getByText(/^提交请求 #/u)).toBeVisible();
    await expect(admin.getByText("当前账号无成本查看权限。", { exact: true })).toBeVisible();
    await expect(admin.getByText(f.callExpenseId, { exact: true })).toHaveCount(0);
    const paths = [callCostURL, periodURL].map(url => url.pathname + url.search);
    const statuses = await admin.evaluate(async paths => Promise.all(paths.map(async path =>
      (await fetch(path, { referrerPolicy: "origin" })).status)), paths);
    expect(statuses).toEqual([403, 403]);
  } finally {
    await limited.close();
  }
});

test("运营用任务导出权限下载原快照，只有任务查看权限的账号无法领取", async ({ page, browser }) => {
  const f = fixture();
  await enterAdmin(page, f, "taskExportAdmin");
  await page.getByRole("navigation", { name: "后台导航" }).getByRole("link", { name: "视频任务", exact: true }).click();
  await page.getByLabel("任务 ID", { exact: true }).fill(f.callTaskId);
  await page.getByRole("button", { name: "查询", exact: true }).click();
  await page.getByRole("link", { name: f.callTaskId, exact: true }).click();
  const exports = page.getByRole("region", { name: "任务报告导出", exact: true });
  await exports.getByRole("combobox", { name: "查看用途", exact: true }).selectOption("operations_review");
  await exports.getByRole("button", { name: "生成任务快照", exact: true }).click();
  const fields = exports.getByRole("combobox", { name: "导出字段", exact: true });
  await expect(fields).toBeVisible();
  await expect(fields.locator('option[value="costs"]')).toHaveCount(0);
  await exports.getByRole("button", { name: "准备 CSV", exact: true }).click();
  const download = exports.getByRole("link", { name: "下载 CSV", exact: true });
  await expect(download).toBeVisible();
  const path = await download.getAttribute("href");
  const downloaded = page.waitForEvent("download");
  await download.click();
  const attachment = await downloaded;
  expect(attachment.suggestedFilename()).toBe("task-report.csv");
  const csv = readFileSync(await attachment.path(), "utf8");
  expect(csv).toContain(f.callTaskId);
  expect(csv).not.toContain("cost_event_id");
  expect(csv).not.toContain(f.callExpenseId);
  await exports.getByRole("button", { name: "准备 CSV", exact: true }).click();
  await expect(download).toHaveAttribute("href", path);

  const limited = await browser.newContext();
  try {
    const admin = await limited.newPage();
    await enterAdmin(admin, f, "exportDeniedAdmin");
    await admin.goto(page.url());
    await expect(admin.getByRole("region", { name: "任务报告导出", exact: true })).toHaveCount(0);
    const status = await admin.evaluate(async url => (await fetch(url, { referrerPolicy: "origin" })).status, path);
    expect(status).toBe(403);
  } finally {
    await limited.close();
  }
});

test("商家从创作进入用量，核对余额、期间和空间访问", async ({ page }) => {
  await enter(page);
  const wallet = page.getByRole("link", { name: /可用余额 .* Credits/ });
  await expect(wallet).toBeVisible();
  const balance = (await wallet.textContent()).replace(/^可用余额\s*/, "");
  await page.getByRole("link", { name: "用量与计费", exact: true }).click();
  await expect(page.getByRole("heading", { name: "用量与计费" })).toBeVisible();
  await expect(page.getByText(balance, { exact: true })).toBeVisible();
  await expect(page.getByText(/Asia\/Shanghai/)).toBeVisible();
  await expect(page.getByRole("cell", { name: "额度到账", exact: true })).toBeVisible();
  await page.getByLabel("起始日期", { exact: true }).fill("2020-01-01");
  await page.getByLabel("截止日期（不含）", { exact: true }).fill("2020-01-02");
  await page.getByRole("button", { name: "筛选", exact: true }).click();
  await expect(page.getByText("此期间暂无流水。")).toBeVisible();
  await page.getByRole("button", { name: "本月", exact: true }).click();
  await expect(page.getByRole("cell", { name: "额度到账", exact: true })).toBeVisible();
  const status = await page.evaluate(async (wid) => (await fetch(`/api/v1/workspaces/${wid}/billing/usage`, { referrerPolicy: "origin" })).status, randomUUID());
  expect([403, 404]).toContain(status);
  await page.getByRole("link", { name: "创作", exact: true }).click();
  await expect(page.getByLabel("创作提示词", { exact: true })).toBeVisible();
});

function observe(page) {
  const mutations = [];
  page.on("request", (r) => {
    const path = new URL(r.url()).pathname;
    if (r.method() === "POST" && /\/marketing-requests(?:\/|$)/.test(path))
      mutations.push({
        path,
        body: r.postDataJSON(),
        key: r.headers()["idempotency-key"],
      });
  });
  return mutations;
}
async function save(page, text) {
  const saved = page.waitForResponse(
    (r) =>
      r.request().method() === "PUT" &&
      r.url().includes("/creative-drafts/main") &&
      r.request().postDataJSON()?.content?.prompt === text,
  );
  await page.getByLabel("创作提示词", { exact: true }).fill(text);
  const r = await saved;
  expect(r.status()).toBe(200);
  return r.json();
}

test("从项目分镜发现到期任务，明确报价确认并恢复丢失回执", async ({ page }) => {
  const f = fixture();
  const before = await facts();
  const taskId = randomUUID();
  const expiryEventId = randomUUID();
  const quoteId = "wait-recovery-" + "c".repeat(64);
  const expiredAt = "2026-11-18T02:00:00Z";
  const expiresAt = "2026-11-18T02:15:00Z";
  const discoveryReads = [];
  const writes = [];
  let confirmed = false;
  let canReadOffer = false;
  let hideSelected = false;
  const anotherTaskId = randomUUID();
  await page.route("**/wait-recoveries", async (route) => {
    const real = await route.fetch();
    discoveryReads.push(real.status());
    expect(real.status()).toBe(200);
    const item = { videoTaskId: hideSelected ? anotherTaskId : taskId, expiredAt };
    await route.fulfill({ response: real, json: { items: confirmed ? [] : [item], nextCursor: hideSelected ? anotherTaskId : null } });
  });
  await page.route(`**/marketing-requests/${taskId}/status`, route => route.fulfill({ json: {
    videoTaskId: taskId, status: "user_not_continued", revision: "2", updatedAt: expiredAt,
    waitKind: null, deadlineAt: null, nextCheckAt: null, workVersionId: null,
    allowedActions: ["open_storyboard", "request_recovery_quote"],
  } }));
  await page.route(`**/marketing-requests/${taskId}/wait-recovery`, (route) => canReadOffer
    ? route.fulfill({ json: { videoTaskId: taskId, expiryEventId, projectRevision: "0", storyboardRevision: "2", capability: "video.image_to_video", quantity: "3", unit: "second" } })
    : route.fulfill({ status: 403, json: { code: "FORBIDDEN" } }));
  await page.route(new RegExp(`/marketing-requests/${taskId}/wait-recovery-quotes(?:/[^/]+/confirm)?$`), async (route) => {
    const request = route.request();
    expect(request.method()).toBe("POST");
    expect(request.headers()["x-csrf-token"]).toBeTruthy();
    const confirmation = request.url().endsWith("/confirm");
    writes.push({ confirmation, key: request.headers()["idempotency-key"], body: request.postDataJSON() });
    if (!confirmation) {
      await route.fulfill({ json: { quoteId, maxCredits: "30", expiresAt, status: "open" } });
    } else if (!confirmed) {
      confirmed = true;
      await route.abort("connectionreset");
    } else {
      await route.fulfill({ status: 202, json: { quoteId, videoTaskId: taskId, status: "accepted" } });
    }
  });

  await enter(page);
  await page.getByRole("link", { name: "项目", exact: true }).click();
  const project = page.getByRole("listitem").filter({ has: page.getByRole("heading", { name: "浏览器主链目标项目", exact: true }) });
  await project.getByRole("link", { name: "打开分镜", exact: true }).click();
  const recovery = page.getByRole("region", { name: "到期任务", exact: true });
  await expect(recovery.getByText(/用户未继续/)).toBeVisible();
  expect(writes).toEqual([]);
  await recovery.getByRole("button", { name: "核对余量", exact: true }).click();
  await expect(recovery.getByRole("alert")).toContainText("无权访问");
  await expect(recovery.getByText(taskId, { exact: false })).toHaveCount(0);
  canReadOffer = true;
  await recovery.getByRole("button", { name: "重试读取到期任务", exact: true }).click();
  await expect(recovery.getByRole("button", { name: "核对余量", exact: true })).toBeVisible();
  hideSelected = true;
  const selected = new URL(page.url());
  selected.searchParams.set("videoTaskId", taskId);
  await page.goto(selected.href);
  await expect(recovery.getByText(anotherTaskId, { exact: false })).toBeVisible();
  await page.getByRole("link", { name: "核对到期任务余量", exact: true }).click();
  await expect(recovery.getByText(taskId, { exact: false })).toBeVisible();
  await expect(recovery.getByText("视频镜头 · 3 秒", { exact: true })).toBeVisible();
  await expect(recovery.getByText("按已确认分镜修订 2 制作正片。", { exact: true })).toBeVisible();
  expect(writes).toEqual([]);
  await recovery.getByRole("button", { name: "获取余量报价", exact: true }).click();
  await expect(recovery.getByText("最高预占 30 Credits", { exact: true })).toBeVisible();
  expect(writes.map((write) => write.body)).toEqual([{ expiryEventId, projectRevision: "0", storyboardRevision: "2" }]);
  await recovery.getByRole("button", { name: "确认预占并续跑", exact: true }).click();
  await expect(recovery.getByText(/结果待核对/)).toBeVisible();
  await page.reload();
  await expect(recovery.getByRole("button", { name: "核对原确认", exact: true })).toBeEnabled();
  expect(writes).toHaveLength(2);
  await recovery.getByRole("button", { name: "核对原确认", exact: true }).click();
  await expect(recovery.getByRole("status")).toContainText(`原任务 ${taskId} 已排队`);
  expect(writes).toHaveLength(3);
  expect(writes[2]).toEqual(writes[1]);
  expect(writes[2].key).not.toBe(writes[0].key);
  expect(discoveryReads.length).toBeGreaterThanOrEqual(2);
  await page.getByRole("link", { name: "返回项目", exact: true }).click();
  await expect(page.getByRole("heading", { name: "项目", exact: true })).toBeVisible();
  expect(await facts()).toEqual(before);
});

test("所有者从团队设置费用上限并恢复原保存回执", async ({ page }) => {
  const f = fixture();
  await enter(page);
  await page.getByRole("link", { name: "团队与访问", exact: true }).click();
  const row = page.getByRole("row").filter({ hasText: f.feeMemberEmail });
  await row.getByRole("button", { name: "费用上限", exact: true }).click();
  const panel = page.getByRole("region", { name: `${f.feeMemberEmail} 的费用上限`, exact: true });
  await panel.getByLabel("单次积分上限").fill("30");
  await panel.getByLabel("每月积分上限").fill("40");
  await panel.getByLabel("调整原因").fill("合成单次和周期权限测试");
  const feePath = `/members/${f.feeMemberId}/fee-limits`;
  const save = panel.getByRole("button", { name: "保存费用上限", exact: true });
  const rejected = page.waitForResponse(r => r.request().method() === "PUT" && new URL(r.url()).pathname.endsWith(feePath));
  await save.click();
  expect((await rejected).status()).toBe(403);
  await panel.getByLabel("当前账号密码").fill(f.password);
  const verified = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith("/auth/reauth"));
  await panel.getByRole("button", { name: "重新验证身份", exact: true }).click();
  expect((await verified).status()).toBe(204);
  let first;
  await page.route(`**${feePath}`, async route => {
    if (route.request().method() !== "PUT") return route.continue();
    const committed = await route.fetch();
    expect(committed.status()).toBe(200);
    first = await committed.json();
    await route.abort("connectionreset");
  }, { times: 1 });
  const retry = panel.getByRole("button", { name: "重试原操作", exact: true });
  await retry.click();
  await expect(panel.getByRole("alert")).toContainText("保存结果待核对");
  const replayed = page.waitForResponse(r => r.request().method() === "PUT" && new URL(r.url()).pathname.endsWith(feePath));
  await retry.click();
  const replay = await replayed;
  expect(replay.status()).toBe(200);
  expect(await replay.json()).toEqual(first);
  await row.getByRole("button", { name: "费用上限", exact: true }).click();
  await expect(panel.getByLabel("单次积分上限")).toHaveValue("30");
  await expect(panel.getByLabel("每月积分上限")).toHaveValue("40");
});

test("草稿保存与技能详情取消不触发任务、报价或预占", async ({ page }) => {
  const before = await facts(),
    posts = observe(page);
  await enter(page);
  await save(page, "合成商品：主链草稿保存与取消对照");
  await page.reload();
  await expect(page.getByLabel("创作提示词", { exact: true })).toHaveValue(
    "合成商品：主链草稿保存与取消对照",
  );
  await page.getByRole("button", { name: /^技能：/ }).click();
  await page.getByRole("button", { name: "查看详情", exact: true }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).not.toBeVisible();
  await expect(
    page.getByRole("button", { name: "查看详情", exact: true }),
  ).toBeFocused();
  expect(posts).toEqual([]);
  expect(await facts()).toEqual(before);
});

test("真实草稿初读迟到不覆盖刚输入的内容", async ({ page }) => {
  const before = await facts();
  let release;
  const hold = new Promise((resolve) => {
    release = resolve;
  });
  let started;
  const ready = new Promise((resolve) => {
    started = resolve;
  });
  const writes = [];
  page.on("request", (r) => {
    if (r.method() === "PUT" && r.url().includes("/creative-drafts/main"))
      writes.push(r.postDataJSON());
  });
  await page.route("**/creative-drafts/main", async (route) => {
    if (route.request().method() !== "GET") {
      await route.continue();
      return;
    }
    const response = await route.fetch();
    started();
    await hold;
    await route.fulfill({ response });
  });
  let saving;
  try {
    await enter(page);
    await ready;
    saving = save(page, "合成商品：初读期间仍须保留的新输入");
    saving.catch(() => {});
    await expect(page.getByLabel("创作提示词", { exact: true })).toHaveValue(
      "合成商品：初读期间仍须保留的新输入",
    );
    await page.waitForTimeout(650);
    expect(writes).toEqual([]);
    release();
    await saving;
    await expect(page.getByLabel("创作提示词", { exact: true })).toHaveValue(
      "合成商品：初读期间仍须保留的新输入",
    );
    expect(await facts()).toEqual(before);
  } finally {
    release();
  }
});

test("真实营销主链确认仅预占一次，离页返回恢复原结果", async ({ page, browser }) => {
  const f = fixture(),
    before = await facts(),
    posts = observe(page);
  await enter(page);
  const saved = await save(page, "合成商品：浏览器持续回归目标输入");
  await page.getByLabel("营销请求所属项目").selectOption(f.targetProjectId);
  await page.getByLabel("营销请求推广许可地域").fill("CN");
  const sent = page.waitForResponse(
    (r) =>
      r.request().method() === "POST" &&
      new URL(r.url()).pathname.endsWith("/marketing-requests"),
  );
  await page.getByRole("button", { name: "发送营销请求", exact: true }).click();
  const response = await sent;
  expect(response.status()).toBe(202);
  const receipt = await response.json();
  expect(receipt.projectRef).toBe(f.targetProjectId);
  expect(posts[0].body).toEqual({
    draftId: "main",
    revision: saved.revision,
    licenseRegion: "CN",
  });
  const quote = page.getByRole("region", { name: "营销总报价", exact: true });
  await expect(quote.getByText("9:16 · 720p", { exact: true })).toBeVisible();
  const sampleTerms = quote.getByText(/每个已确认分镜包含 1 个本机样片/);
  await expect(sampleTerms).toHaveCount(0);
  await page.route(
    "**/quote-summary",
    async (route) => {
      const response = await route.fetch();
      const summary = await response.json();
      await route.fulfill({
        response,
        json: {
          ...summary,
          plan: { ...summary.plan, durationMs: "30000", samplePolicy: "sample-first-v1" },
          sampleComposition: {
            maxDurationMs: 20000,
            includedCompositions: 1,
            coverage: "complete_shot_prefix",
            reuse: "exact_clips_and_narration",
          },
        },
      });
    },
    { times: 1 },
  );
  await quote.getByRole("button", { name: "重新读取产出摘要", exact: true }).click();
  await expect(sampleTerms).toContainText("成片超过 20 秒时");
  await expect(sampleTerms).toContainText("按原文件版本复用样片镜头及适用旁白");
  for (let n = 0; n < 2; n++) {
    const summary = page.waitForResponse(
      (r) =>
        r.request().method() === "GET" && r.url().endsWith("/quote-summary"),
    );
    await quote
      .getByRole("button", { name: "重新读取产出摘要", exact: true })
      .click();
    expect((await summary).status()).toBe(200);
  }
  await expect(sampleTerms).toHaveCount(0);
  expect(await facts()).toEqual({
    ...before,
    requests: before.requests + 1,
    tasks: before.tasks + 1,
    targetTasks: before.targetTasks + 1,
  });
  const quotation = page.waitForResponse(
    (r) =>
      r.request().method() === "POST" &&
      new URL(r.url()).pathname.endsWith("/total-quotes"),
  );
  await quote
    .getByRole("button", { name: "已核对产出，获取总报价", exact: true })
    .click();
  const quoteResponse = await quotation;
  expect(quoteResponse.status()).toBe(200);
  const originalQuote = await quoteResponse.json();
  await expect(
    quote.getByRole("button", {
      name: "确认总报价并预占 110 Credits",
      exact: true,
    }),
  ).toBeEnabled();
  const priced = await facts();
  expect(priced).toEqual({
    ...before,
    requests: before.requests + 1,
    tasks: before.tasks + 1,
    targetTasks: before.targetTasks + 1,
    units: before.units + 1,
  });
  // Two physical clicks exercise the public button's in-flight/receipt guard.
  const confirm = quote.getByRole("button", {
    name: "确认总报价并预占 110 Credits",
    exact: true,
  });
  const confirmation = page.waitForResponse(
    (r) =>
      r.request().method() === "POST" &&
      new URL(r.url()).pathname.endsWith("/confirm"),
  );
  await confirm.dblclick();
  const acceptedResponse = await confirmation;
  expect(acceptedResponse.status()).toBe(202);
  const accepted = await acceptedResponse.json();
  expect(accepted.videoTaskId).toBe(receipt.videoTaskId);
  expect(accepted.quoteId).toBe(originalQuote.quoteId);
  await expect(
    quote.getByText("总报价已确认或恢复，阶段命令已提交。", { exact: false }),
  ).toBeVisible();
  const committed = {
    ...priced,
    confirmed: before.confirmed + 1,
    linkedConfirmedTasks: before.linkedConfirmedTasks + 1,
    reservations: before.reservations + 1,
    reservedCredits: before.reservedCredits + 110,
    reserveLedger: before.reserveLedger + 1,
    runs: before.runs + 1,
    jobs: before.jobs + 1,
  };
  expect(await facts()).toEqual(committed);
  expect(posts.filter((p) => p.path.endsWith("/confirm"))).toHaveLength(1);
  // Wait for the storyboard's initial reads before leaving the page. Its
  // cleanup aborts them when navigation wins the race against PostgreSQL.
  const workspaceAPI = `/api/v1/workspaces/${f.workspaceId}`;
  const projectAPI = `${workspaceAPI}/projects/${f.targetProjectId}`;
  const storyboardReads = Promise.all(
    [
      `${projectAPI}/storyboard/document`,
      `${workspaceAPI}/assets`,
      `${workspaceAPI}/characters`,
      `${projectAPI}/licenses`,
    ].map((path) =>
      page.waitForResponse(
        (r) => r.request().method() === "GET" && new URL(r.url()).pathname === path,
      ),
    ),
  );
  await page.getByRole("link", { name: "前往项目分镜", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "脚本与分镜", exact: true }),
  ).toBeVisible();
  expect((await storyboardReads).map((r) => r.status())).toEqual([404, 200, 200, 200]);
  await expect(page.getByText("暂无镜头。添加第一个镜头后编辑脚本与时段。", { exact: true })).toBeVisible();
  const stagePreview = page.getByRole("region", { name: "营销阶段产出", exact: true });
  await expect(stagePreview.getByText("预览已排队，等待发布产出。", { exact: true })).toBeVisible({ timeout: 3000 });
  await expect(stagePreview.getByRole("heading", { name: "已发布脚本", exact: true })).toHaveCount(0);
  const stageRoute = `**/marketing-requests/${receipt.videoTaskId}/stage-preview`;
  const versionIdForPreview = randomUUID();
  const outputIdForPreview = randomUUID();
  const secondOutputId = randomUUID();
  await page.route(stageRoute, route => route.fulfill({ json: {
    videoTaskId: receipt.videoTaskId, status: "ready", productionConfirmable: true,
    script: { outputId: randomUUID(), resultId: randomUUID(), digest: "a".repeat(64), text: "保留原任务的持久脚本" },
    keyframes: [
      { outputId: outputIdForPreview, resultId: randomUUID(), digest: "b".repeat(64), shotId: "shot-1",
        title: "杯体特写", fileId: randomUUID(), fileVersionId: versionIdForPreview },
      { outputId: secondOutputId, resultId: randomUUID(), digest: "c".repeat(64), shotId: "shot-2",
        title: "杯盖特写", fileId: randomUUID(), fileVersionId: randomUUID() },
    ],
  } }), { times: 1 });
  await stagePreview.getByRole("button", { name: "刷新阶段产出", exact: true }).click();
  await expect(stagePreview.getByText("保留原任务的持久脚本", { exact: true })).toBeVisible();
  await expect(stagePreview.getByText("杯体特写", { exact: true })).toBeVisible();
  await expect(stagePreview.getByText(`文件版本 ${versionIdForPreview}`, { exact: true })).toBeVisible();
  const keyframeRoute = `${stageRoute}/keyframes/${outputIdForPreview}`;
  const image = stagePreview.getByRole("img", { name: "杯体特写", exact: true });
  const frameCard = stagePreview.getByRole("listitem").filter({ hasText: "杯体特写" });
  await page.route(keyframeRoute, route => route.fulfill({ status: 409, json: { code: "LICENSE_BLOCKED" } }), { times: 1 });
  await frameCard.getByRole("button", { name: "预览关键帧", exact: true }).click();
  await expect(stagePreview.getByRole("alert").filter({ hasText: "关键帧的引用许可尚未通过或已失效" })).toBeVisible();
  await expect(image).toHaveCount(0);
  await page.route(keyframeRoute, route => route.fulfill({
    contentType: "image/png",
    body: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aMx0AAAAASUVORK5CYII=", "base64"),
  }), { times: 1 });
  await stagePreview.getByRole("button", { name: "重试预览关键帧", exact: true }).click();
  await expect(image).toBeVisible();
  await expect.poll(() => image.evaluate(element => element.naturalWidth)).toBe(1);
  await page.route(`${stageRoute}/keyframes/${secondOutputId}`, route => route.fulfill({ status: 403, json: { code: "FORBIDDEN" } }), { times: 1 });
  await page.route(stageRoute, route => route.fulfill({ status: 403, json: { code: "FORBIDDEN" } }), { times: 1 });
  await stagePreview.getByRole("listitem").filter({ hasText: "杯盖特写" }).getByRole("button", { name: "预览关键帧", exact: true }).click();
  await expect(stagePreview.getByRole("alert").filter({ hasText: "此任务的阶段产出不存在或当前已无权访问" })).toBeVisible();
  await expect(stagePreview.getByText("保留原任务的持久脚本", { exact: true })).toHaveCount(0);
  await expect(stagePreview.getByText(`文件版本 ${versionIdForPreview}`, { exact: true })).toHaveCount(0);
  await expect(image).toHaveCount(0);
  await page.getByRole("link", { name: "项目", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "浏览器主链目标项目", exact: true }),
  ).toBeVisible();
  await page.getByRole("link", { name: "创作", exact: true }).click();
  await page.getByRole("button", { name: "按原请求重试", exact: true }).click();
  await page
    .getByRole("button", { name: "恢复总报价确认结果", exact: true })
    .click();
  await expect(
    page.getByText("总报价已确认或恢复，阶段命令已提交。", { exact: false }),
  ).toBeVisible();
  const sends = posts.filter((p) => p.path.endsWith("/marketing-requests")),
    confirms = posts.filter((p) => p.path.endsWith("/confirm"));
  expect(sends).toHaveLength(2);
  expect(sends[1]).toEqual(sends[0]);
  expect(confirms).toHaveLength(2);
  expect(confirms[1]).toEqual(confirms[0]);
  expect(posts.filter((p) => p.path.endsWith("/total-quotes"))).toHaveLength(1);
  expect(await facts()).toEqual(committed);
  expect(committed.aiAttempts).toBe(before.aiAttempts);
  await test
    .info()
    .attach("verified-task-and-financial-facts", {
      body: Buffer.from(
        JSON.stringify({
          task: receipt.videoTaskId,
          project: receipt.projectRef,
          quote: originalQuote.quoteId,
          before,
          priced,
          committed,
          posts,
        }),
      ),
      contentType: "application/json",
    });

  // Continue from the real project entry with its original confirmed budget.
  await page.getByRole("navigation", { name: "主导航", exact: true }).getByRole("link", { name: "项目", exact: true }).click();
  const target = page.getByRole("listitem").filter({ has: page.getByRole("heading", { name: "浏览器主链目标项目", exact: true }) });
  await target.getByRole("link", { name: "打开分镜", exact: true }).click();
  await page.getByRole("button", { name: "添加镜头", exact: true }).click();
  await page.getByLabel("脚本", { exact: true }).fill("合成项目的制作分镜");
  await page.getByLabel("总时长（毫秒）", { exact: true }).fill("6000");
  await page.getByLabel("镜头 1 标题", { exact: true }).fill("浏览器核对镜头");
  await page.getByLabel("结束（毫秒）", { exact: true }).fill("6000");
  await page.getByRole("button", { name: "保存新修订", exact: true }).click();
  await page.getByRole("button", { name: "确认当前分镜", exact: true }).click();
  const budgetButton = page.getByRole("button", { name: "核对预算", exact: true });
  await expect(stagePreview.getByText("预览已排队，等待发布产出。", { exact: true })).toBeVisible();
  await expect(budgetButton).toBeDisabled();
  expect(await facts()).toEqual(committed);
  await page.getByRole("navigation", { name: "主导航", exact: true }).getByRole("link", { name: "通知", exact: true }).click();
  await expect(page.getByRole("heading", { name: "站内通知", exact: true })).toBeVisible();
  const inboxPath = `/api/v1/workspaces/${f.workspaceId}/notifications`;
  const publishedPreview = await fetch(f.merchantBackend + "/__browser/publish-preview", {
    method: "POST",
    headers: { "X-Fixture-Key": f.controlKey, "Content-Type": "application/json" },
    body: JSON.stringify({ taskId: receipt.videoTaskId }),
  });
  expect(publishedPreview.status).toBe(204);
  const notificationFacts = await facts();
  await page.getByRole("button", { name: "刷新", exact: true }).click();
  const inbox = page.getByRole("list", { name: "站内通知", exact: true });
  await expect(inbox.getByRole("heading", { name: "任务等待处理", exact: true })).toHaveCount(1);
  const noticeOptions = { headers: { Origin: f.origin } };
  const inboxResponse = await page.request.get(inboxPath, noticeOptions);
  expect(inboxResponse.status()).toBe(200);
  expect(inboxResponse.headers()["cache-control"]).toBe("private, no-store");
  const inboxItems = (await inboxResponse.json()).items.filter(item => item.taskId === receipt.videoTaskId);
  expect(inboxItems).toEqual([expect.objectContaining({ kind: "needs_input", projectId: receipt.projectRef, readAt: null })]);
  expect(Object.keys(inboxItems[0]).sort()).toEqual(["id", "kind", "occurredAt", "projectId", "readAt", "taskId"]);
  const readResponse = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname === `${inboxPath}/${inboxItems[0].id}/read`);
  await inbox.getByRole("button", { name: "标为已读", exact: true }).click();
  const marked = await readResponse;
  expect(marked.status()).toBe(200);
  const readReceipt = await marked.json();
  await expect(inbox.getByText(/ · 已读$/)).toBeVisible();
  await page.reload();
  await expect(inbox.getByText(/ · 已读$/)).toBeVisible();
  const refreshed = await page.request.get(inboxPath, noticeOptions);
  expect((await refreshed.json()).items.find(item => item.id === inboxItems[0].id).readAt).toBe(readReceipt.readAt);
  await expect(inbox.getByRole("link", { name: "查看原任务", exact: true })).toHaveAttribute("href", new RegExp(`videoTaskId=${receipt.videoTaskId}$`));
  const pendingTask = randomUUID();
  const recoveryAddress = await page.evaluate(({ projectId, taskId, key }) => {
    const prefix = "dianying-marketing-recovery-v1:";
    const scope = sessionStorage.getItem(prefix + "owner");
    const slot = ["storyboard-production", projectId];
    const address = prefix + JSON.stringify([scope, slot]);
    const input = { videoTaskId: taskId, expectedRevision: "1", expectedProjectRevision: "1" };
    sessionStorage.setItem(address, JSON.stringify({ version: 1, scope, slot, data: { key, input } }));
    return address;
  }, { projectId: receipt.projectRef, taskId: pendingTask, key: randomUUID() });
  await page.route(`**/marketing-requests/${receipt.videoTaskId}/status`, route => route.fulfill({
    status: 409, json: { code: "CONFLICT" },
  }), { times: 1 });
  await inbox.getByRole("link", { name: "查看原任务", exact: true }).click();
  await expect(page.getByRole("button", { name: "恢复原制作动作", exact: true })).toBeVisible();
  await expect(stagePreview.getByText("已发布的合成测试脚本", { exact: true })).toBeVisible();
  const taskState = page.getByRole("region", { name: "原任务状态", exact: true });
  await expect(taskState.getByRole("alert")).toContainText("暂时无法读取原任务状态");
  await expect(taskState.getByText("等待截止", { exact: true })).toBeVisible();
  const taskSelection = page.getByRole("region", { name: "总报价与制作", exact: true }).getByRole("combobox", { name: "营销请求", exact: true });
  await expect(taskSelection).toHaveValue(receipt.videoTaskId);
  await page.evaluate(address => sessionStorage.removeItem(address), recoveryAddress);
  expect(await facts()).toEqual(notificationFacts);
  await page.reload();
  await expect(stagePreview.getByText("已发布的合成测试脚本", { exact: true })).toBeVisible();
  await stagePreview.getByRole("button", { name: "预览关键帧", exact: true }).click();
  const persistedPreview = stagePreview.getByRole("img", { name: "已发布测试镜头", exact: true });
  await expect(persistedPreview).toBeVisible();
  await expect.poll(() => persistedPreview.evaluate(element => element.naturalWidth)).toBe(4);
  await page.route("**/storyboard/budget-quotes", route => route.fulfill({ status: 409, json: { code: "LICENSE_BLOCKED" } }), { times: 1 });
  await page.route(stageRoute, route => route.fulfill({ status: 409, json: { code: "LICENSE_BLOCKED" } }), { times: 1 });
  await budgetButton.click();
  await expect(stagePreview.getByRole("alert")).toContainText("引用许可尚未通过或已失效");
  await expect(persistedPreview).toHaveCount(0);
  await expect(budgetButton).toBeDisabled();
  await stagePreview.getByRole("button", { name: "刷新阶段产出", exact: true }).click();
  await budgetButton.click();
  const releaseRequests = [];
  await page.route("**/storyboard/production", async route => {
    const request = route.request();
    releaseRequests.push({ key: request.headers()["idempotency-key"], input: request.postDataJSON() });
    if (releaseRequests.length === 1) {
      const persisted = await route.fetch();
      expect(persisted.status()).toBe(202);
      await route.abort("failed");
    } else {
      await route.continue();
    }
  });
  await page.getByRole("button", { name: "确认并制作（不新增预占）", exact: true }).click();
  await expect(page.getByRole("alert").filter({ hasText: "制作提交结果待核对" })).toBeVisible();
  await page.reload();
  await page.getByRole("button", { name: "恢复原制作动作", exact: true }).click();
  const releaseLink = page.getByRole("link", { name: "查看镜头制作", exact: true });
  await expect(releaseLink).toHaveAttribute("href", new RegExp(`task=${receipt.videoTaskId}&revision=1$`));
  expect(releaseRequests).toHaveLength(2);
  expect(releaseRequests[0].key).toBeTruthy();
  expect(releaseRequests[1]).toEqual(releaseRequests[0]);
  expect(await facts()).toEqual({ ...committed, jobs: committed.jobs + 2, aiAttempts: committed.aiAttempts + 2 });
  const statusResponse = page.waitForResponse(r => new URL(r.url()).pathname.endsWith(`/storyboard/production/${receipt.videoTaskId}/1`));
  await releaseLink.click();
  await expect(page.getByRole("heading", { name: "合成 · 已排队", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "浏览器核对镜头", exact: true })).toBeVisible();
  await expect(page.getByText(/镜头视频版本|成片版本/)).toHaveCount(0);
  await page.screenshot({ path: test.info().outputPath("storyboard-production-status.png"), fullPage: true });

  const timelineContext = await browser.newContext();
  try {
    const admin = await timelineContext.newPage();
    await admin.goto(f.origin.replace("localhost", "admin.localhost") + "/admin/login");
    await admin.getByLabel("邮箱", { exact: true }).fill(f.timelineAdminEmail);
    await admin.getByLabel("密码", { exact: true }).fill(f.password);
    await admin.getByLabel("MFA 验证码", { exact: true }).fill(f.timelineAdminCode);
    await admin.getByRole("button", { name: "登录", exact: true }).click();
    await admin.getByRole("link", { name: "进入运营后台", exact: true }).click();
    await admin.getByRole("navigation", { name: "后台导航" })
      .getByRole("link", { name: "视频任务", exact: true }).click();
    await admin.getByLabel("任务 ID", { exact: true }).fill(receipt.videoTaskId);
    const oneDay = 24 * 60 * 60 * 1000;
    const fromDate = new Date(Date.now() - oneDay).toISOString().slice(0, 10);
    const beforeDate = new Date(Date.now() + 2 * oneDay).toISOString().slice(0, 10);
    await admin.getByLabel("创建开始日", { exact: true }).fill(fromDate);
    await admin.getByLabel("创建截止日（不含）", { exact: true }).fill(beforeDate);
    await admin.getByRole("button", { name: "查询", exact: true }).click();
    const summary = admin.getByRole("region", { name: "任务统计", exact: true });
    await expect(summary.getByText("供应商尝试", { exact: true })).toBeVisible();
    await expect(summary.getByText("最终作品版本", { exact: true })).toBeVisible();
    await expect(summary.locator("dt", { hasText: "终结覆盖率" }).locator("+ dd")).toHaveText(/\(\d+ \/ 1\)/u);
    await admin.getByRole("link", { name: receipt.videoTaskId, exact: true }).click();
    const timeline = admin.getByRole("region", { name: "执行时间线", exact: true });
    await expect(timeline.getByText("当前账号无权查看供应商尝试。", { exact: true })).toBeVisible();
    const release = timeline.getByRole("listitem").filter({ hasText: "制作发布" });
    await expect(release.getByText("分镜修订", { exact: true })).toBeVisible();
    await release.getByText("查看镜头和音轨", { exact: true }).click();
    await expect(release.getByText("0–6000 ms", { exact: true })).toBeVisible();
    await expect(release.getByText("本次发布无音轨记录。", { exact: true })).toBeVisible();
    await expect(admin.getByRole("navigation", { name: "后台导航" }).getByRole("link", { name: "工单", exact: true })).toHaveCount(0);
  } finally {
    await timelineContext.close();
  }

  const ticketContext = await browser.newContext();
  try {
    const admin = await ticketContext.newPage();
    await admin.goto(f.origin.replace("localhost", "admin.localhost") + "/admin/login");
    await admin.getByLabel("邮箱", { exact: true }).fill(f.ticketAdminEmail);
    await admin.getByLabel("密码", { exact: true }).fill(f.password);
    await admin.getByLabel("MFA 验证码", { exact: true }).fill(f.ticketAdminCode);
    await admin.getByRole("button", { name: "登录", exact: true }).click();
    await admin.getByRole("link", { name: "进入运营后台", exact: true }).click();
    await admin.getByRole("navigation", { name: "后台导航" }).getByRole("link", { name: "工单", exact: true }).click();
    await admin.getByRole("textbox", { name: "空间 ID", exact: true }).fill(f.workspaceId);
    await admin.getByRole("textbox", { name: "任务 ID", exact: true }).fill(receipt.videoTaskId);
    await admin.getByRole("button", { name: "查询", exact: true }).click();
    await expect(admin.getByRole("link", { name: "返回视频任务", exact: true })).toBeVisible();
    await expect(admin.getByRole("textbox", { name: "关联任务", exact: true })).toHaveValue(receipt.videoTaskId);
    await admin.getByRole("textbox", { name: "标题", exact: true }).fill("浏览器工单");
    await admin.getByRole("textbox", { name: "下一步", exact: true }).fill("核对已发布分镜");
    const tomorrow = new Date(Date.now() + 24 * 60 * 60 * 1000);
    tomorrow.setMinutes(tomorrow.getMinutes() - tomorrow.getTimezoneOffset());
    await admin.getByLabel("时限", { exact: true }).fill(tomorrow.toISOString().slice(0, 16));
    await admin.getByRole("button", { name: "创建工单", exact: true }).click();
    const ticket = admin.getByRole("article").filter({ hasText: "浏览器工单" });
    await expect(ticket.getByRole("heading", { name: "浏览器工单", exact: true })).toBeVisible();
    await ticket.getByText("追加失败主因", { exact: true }).click();
    await ticket.getByRole("textbox", { name: "失败修订", exact: true }).fill("999");
    await ticket.getByRole("combobox", { name: "主因", exact: true }).selectOption("storage_persistence");
    await ticket.getByRole("textbox", { name: "证据标识", exact: true }).fill("browser:missing-revision");
    const rejectedAttribution = admin.waitForResponse(response =>
      response.request().method() === "POST" && new URL(response.url()).pathname.endsWith("/attributions"));
    await ticket.getByRole("button", { name: "追加主因", exact: true }).click();
    expect((await rejectedAttribution).status()).toBe(409);
    await expect(ticket.getByRole("alert")).toBeVisible();
    await admin.getByRole("link", { name: "返回视频任务", exact: true }).click();
    await expect(admin.getByRole("heading", { name: "视频任务详情", exact: true })).toBeVisible();
  } finally {
    await ticketContext.close();
  }

  // Drive the visible restricted-output state after login. Real publication
  // and exact assessment identities are exercised in the isolated worker case.
  const status = await (await statusResponse).json();
  const versionId = "abf5a70c-bcef-4fba-98ff-9819e2c4efdc";
  const statusRoute = `**/storyboard/production/${receipt.videoTaskId}/1`;
  const reviewRoute = `**/projects/${f.targetProjectId}/works/${versionId}`;
  const inspectionRoute = `${reviewRoute}/inspections`;
  const fileRoute = `**/projects/${f.targetProjectId}/works/${versionId}/file?*`;
  const materialRoute = `${reviewRoute}/material`;
  const acceptRoute = `${reviewRoute}/acceptance`;
  const appealRoute = `${reviewRoute}/quality-appeals`;
  const workFile = { fileId: "59aa0aa2-df8a-4e93-b22a-0d38b7fa35fd", fileVersionId: "5623eb8e-edb0-4520-8a53-2dd62383b84e", sha256: "a".repeat(64) };
  let denied = false;
  let inspectionDenied = false;
  let allowedByFixture = false;
  let workAccepted = false;
  let latestAppeal;
  await page.route(statusRoute, route => route.fulfill({ json: {
    ...status, workVersionId: versionId, status: "succeeded", composition: "succeeded",
  } }));
  await page.route(reviewRoute, route => denied
    ? route.fulfill({ status: 403, json: { code: "FORBIDDEN" } })
    : route.fulfill({ json: {
      workVersionId: versionId, projectId: f.targetProjectId, taskId: receipt.videoTaskId,
      workId: "f31cdbdf-9ad3-4e00-8c56-a2031e86a1ad", ordinal: "2", technical: "succeeded",
      machineReview: allowedByFixture ? "passed" : "unknown", manualReview: "unreviewed",
      quality: allowedByFixture ? "passed" : "unreviewed", acceptance: workAccepted ? "accepted" : "unaccepted",
      acceptanceRevision: workAccepted ? "1" : "0", latestAppeal,
      playbackRequestable: allowedByFixture, deliveryRequestable: allowedByFixture && workAccepted,
      file: workFile,
    } }));
  await page.route(inspectionRoute, route => denied || inspectionDenied
    ? route.fulfill({ status: 403, json: { code: "FORBIDDEN" } })
    : route.fulfill({ json: {
      workVersionId: versionId, taskId: receipt.videoTaskId, file: workFile,
      specDigest: "b".repeat(64), profileDigest: "c".repeat(64), policyRef: "inspection-v1",
      status: "ready", durationMs: 30000, targetMs: 20000, playbackRequestable: allowedByFixture,
      window: { startMs: 0, endMs: 18000, full: false },
      evidence: [{ id: "27ae42b8-3caf-4862-8df8-b130db79b0e0", digest: "d".repeat(64), startMs: 0, endMs: 18000,
        checks: { product: "defect", captions: "defect", sync: "unchecked", composition: "passed", sound: "defect", style: "unchecked" },
        recordedAt: "2026-11-18T00:00:00Z" }],
    } }));
  const acceptanceRequests = [];
  await page.route(acceptRoute, route => {
    const request = route.request();
    acceptanceRequests.push({ key: request.headers()["idempotency-key"], body: request.postDataJSON() });
    workAccepted = true;
    if (acceptanceRequests.length === 1) return route.abort("failed");
    return route.fulfill({ json: { id: "200bce49-9fc1-47fc-919e-7552e9666227", workVersionId: versionId, revision: "1", state: "accepted" } });
  });
  const appealRequests = [];
  await page.route(appealRoute, route => {
    const request = route.request();
    appealRequests.push({ key: request.headers()["idempotency-key"], body: request.postDataJSON() });
    latestAppeal = {
      id: "1bc4ff69-01fc-42dc-95c3-2b8a9e67b915", workVersionId: versionId, reasonCode: "PRICE_MISMATCH",
      status: "submitted", submittedAt: "2026-11-18T00:00:00Z",
    };
    return route.fulfill({ json: latestAppeal });
  });
  const mediaRequests = [];
  page.on("request", request => {
    if (new URL(request.url()).pathname.endsWith(`/works/${versionId}/file`)) mediaRequests.push(request.url());
  });
  await page.reload();
  const reviewLink = page.getByRole("link", { name: "查看成片与复核", exact: true });
  await expect(reviewLink).toHaveAttribute("href", new RegExp(`version=${versionId}&task=${receipt.videoTaskId}&revision=1$`));
  await reviewLink.click();
  await expect(page.getByRole("heading", { name: "成片 V2", exact: true })).toBeVisible();
  await expect(page.getByText("此版本尚无可用于播放授权的机器审核结论。")).toBeVisible();
  const coverage = page.getByRole("region", { name: "检查覆盖与证据", exact: true });
  await expect(coverage.getByText("检查窗口 0–18 秒", { exact: true })).toBeVisible({ timeout: 3000 });
  await expect(coverage.getByText("18–30 秒待检查", { exact: true })).toBeVisible();
  await expect(coverage.getByText("字幕：发现缺陷", { exact: true })).toBeVisible();
  await expect(coverage.getByText("声音：发现缺陷", { exact: true })).toBeVisible();
  await expect(coverage.getByText("商品：发现缺陷", { exact: true })).toBeVisible();
  await expect(coverage.getByRole("button", { name: /定位至/ })).toHaveCount(0);
  await expect(page.getByText("尚未接受", { exact: true })).toBeVisible();
  expect(acceptanceRequests).toEqual([]);
  await expect(page.getByRole("button", { name: /下载原件|导出 MP4|转为素材/ })).toHaveCount(0);
  await page.screenshot({ path: test.info().outputPath("work-review-restricted.png"), fullPage: true });
  expect(mediaRequests).toEqual([]);
  await page.getByRole("button", { name: "确认接受 V2", exact: true }).click();
  await expect(page.getByRole("alert").filter({ hasText: "提交结果待核对" })).toBeVisible();
  await page.reload();
  const recoverWorkAction = page.getByRole("button", { name: "恢复原作品操作", exact: true });
  await recoverWorkAction.click();
  await expect(recoverWorkAction).toHaveCount(0);
  await expect(page.getByText("已接受", { exact: true })).toBeVisible();
  expect(acceptanceRequests).toHaveLength(2);
  expect(acceptanceRequests[0].key).toBeTruthy();
  expect(acceptanceRequests[1]).toEqual(acceptanceRequests[0]);
  expect(acceptanceRequests[0].body).toEqual({ file: workFile, expectedRevision: "0" });
  await page.getByRole("combobox", { name: "质量问题", exact: true }).selectOption("PRICE_MISMATCH");
  await page.getByRole("button", { name: "提交质量申诉", exact: true }).click();
  await expect(page.getByText("申诉已提交 · 价格不符", { exact: true })).toBeVisible();
  expect(appealRequests).toHaveLength(1);
  expect(appealRequests[0].key).toBeTruthy();
  expect(appealRequests[0].body).toEqual({ file: workFile, reasonCode: "PRICE_MISMATCH" });
  await expect(page.getByText("已接受", { exact: true })).toBeVisible();
  await expect(page.getByText("此版本尚无可用于播放授权的机器审核结论。")).toBeVisible();
  expect(mediaRequests).toEqual([]);
  allowedByFixture = true;
  await page.getByRole("button", { name: "刷新复核状态", exact: true }).click();
  const materialRequests = [];
  const materialConfirmation = "f".repeat(64);
  await page.route(materialRoute, route => {
    materialRequests.push(route.request().postDataJSON());
    return materialRequests.length === 1 ? route.fulfill({ status: 409, json: {
      code: "WORK_FACTS_CONFIRMATION_REQUIRED", confirmation: materialConfirmation,
      changes: [{ profileId: randomUUID(), snapshotId: randomUUID(), currentVersionId: randomUUID(),
        name: "咖啡", before: { price: "10", currency: "CNY", salesStatus: "在售" },
        current: { price: "12", currency: "CNY", salesStatus: "停售" }, promotionExpired: true }],
    } }) : route.fulfill({ json: {
      id: randomUUID(), projectId: f.targetProjectId, taskId: receipt.videoTaskId, workVersionId: versionId, ...workFile,
      createdAt: "2026-11-22T00:00:00Z",
    } });
  });
  await page.getByRole("button", { name: "转为素材", exact: true }).click();
  const changes = page.getByRole("region", { name: "核对商品差异", exact: true });
  await expect(changes.getByText("活动已截止", { exact: true })).toBeVisible();
  await expect(changes.getByText("售价由 10 CNY 变为 12 CNY", { exact: true })).toBeVisible();
  await expect(changes.getByText("销售状态由 在售 变为 停售", { exact: true })).toBeVisible();
  expect(materialRequests).toEqual([{ taskId: receipt.videoTaskId, ...workFile }]);
  await changes.getByRole("button", { name: "确认差异并转为素材", exact: true }).click();
  await expect(page.getByRole("link", { name: "查看素材库", exact: true })).toBeVisible();
  expect(materialRequests[1]).toEqual({ taskId: receipt.videoTaskId, ...workFile, confirmation: materialConfirmation });
  await page.unroute(materialRoute);
  await page.route(fileRoute, route => {
    denied = true;
    return route.fulfill({ status: 403, json: { code: "FORBIDDEN" } });
  });
  await page.getByRole("button", { name: "下载原件", exact: true }).click();
  await expect(page.getByRole("alert").filter({ hasText: "当前会话无法读取此作品版本。" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "成片 V2", exact: true })).toHaveCount(0);
  await expect(coverage).toHaveCount(0);
  expect(mediaRequests).toHaveLength(1);
  expect(Object.fromEntries(new URL(mediaRequests[0]).searchParams)).toEqual({
    taskId: receipt.videoTaskId, fileId: "59aa0aa2-df8a-4e93-b22a-0d38b7fa35fd",
    fileVersionId: "5623eb8e-edb0-4520-8a53-2dd62383b84e", sha256: "a".repeat(64), purpose: "original_download",
  });
  await page.unroute(statusRoute);
  await page.getByRole("link", { name: "返回镜头制作", exact: true }).click();
  await expect(page.getByRole("heading", { name: "合成 · 已排队", exact: true })).toBeVisible();
  await page.getByRole("link", { name: "返回分镜", exact: true }).click();
  await expect(page.getByRole("link", { name: "查看镜头制作", exact: true })).toBeVisible();
  await page.getByRole("link", { name: "返回项目", exact: true }).click();
  await expect(target).toBeVisible();
  await page.getByRole("link", { name: "作品", exact: true }).click();
  await expect(page.getByRole("heading", { name: "作品", exact: true })).toBeVisible();
  await expect(page.getByText("暂无可查看的作品。", { exact: true })).toBeVisible();
  const worksPath = new URL(page.url()).pathname;
  const listRoute = `**/api/v1/workspaces/${worksPath.split("/")[2]}/works`;
  const workId = "f31cdbdf-9ad3-4e00-8c56-a2031e86a1ad";
  denied = false;
  allowedByFixture = false;
  const listItem = {
    workId, projectId: f.targetProjectId, projectName: "浏览器主链目标项目",
    requestId: receipt.requestId, taskId: receipt.videoTaskId,
    review: {
      workVersionId: versionId, workId, projectId: f.targetProjectId, taskId: receipt.videoTaskId,
      ordinal: "2", technical: "succeeded", machineReview: "unknown", manualReview: "unreviewed",
      quality: "unreviewed", acceptance: "accepted", acceptanceRevision: "1",
      playbackRequestable: false, deliveryRequestable: false, file: workFile,
    },
  };
  const secondWorkId = "dada3571-4da8-4aed-be89-ae3d32cba321";
  const secondTaskId = "5c26b754-1f59-4a66-8ef7-0971d8fe589d";
  const secondVersionId = "ec731cd3-02c8-4c72-8e61-9f7c4fd107da";
  const newerVersionId = randomUUID();
  const sampleVersionId = randomUUID();
  const newerReview = {
    ...listItem.review, workVersionId: newerVersionId, ordinal: "3", acceptance: "unaccepted",
    acceptanceRevision: "0", machineReview: "passed", playbackRequestable: true,
    file: { ...workFile, fileVersionId: randomUUID(), sha256: "e".repeat(64) },
  };
  const sampleReview = {
    ...listItem.review, workVersionId: sampleVersionId, ordinal: "1",
    sampleCoverage: { endMs: 18000, durationMs: 30000 },
  };
  const newerRoute = `**/projects/${f.targetProjectId}/works/${newerVersionId}`;
  const sampleRoute = `**/projects/${f.targetProjectId}/works/${sampleVersionId}`;
  await page.route(newerRoute, route => route.fulfill({ json: newerReview }));
  await page.route(`${newerRoute}/inspections`, route => route.fulfill({ json: {
    workVersionId: newerVersionId, taskId: receipt.videoTaskId, file: newerReview.file,
    specDigest: "e".repeat(64), status: "ready", durationMs: 6000, targetMs: 20000,
    window: { startMs: 0, endMs: 6000, full: true }, playbackRequestable: true, evidence: [],
  } }));
  await page.route(sampleRoute, route => route.fulfill({ json: sampleReview }));
  await page.route(`${sampleRoute}/inspections`, route => route.fulfill({ json: {
    workVersionId: sampleVersionId, taskId: receipt.videoTaskId, file: sampleReview.file,
    specDigest: "b".repeat(64), status: "ready", durationMs: 18000, targetMs: 20000,
    window: { startMs: 0, endMs: 18000, full: true }, playbackRequestable: false, evidence: [],
  } }));
  const withVersions = {
    ...listItem, latest: newerReview, sample: sampleReview,
    reviewWindow: { startMs: 0, endMs: 18000, full: false },
  };
  await page.route(listRoute, route => route.fulfill({ json: { items: [withVersions, {
    ...listItem, workId: secondWorkId, taskId: secondTaskId,
    review: { ...listItem.review, workId: secondWorkId, taskId: secondTaskId, workVersionId: secondVersionId },
  }] } }));
  await page.reload();
  const listed = page.getByRole("link", { name: `复核 浏览器主链目标项目 版本 2，任务 ${receipt.videoTaskId.slice(0, 8)}`, exact: true });
  await expect(page.getByRole("link", { name: "复核 浏览器主链目标项目 版本 2，任务 5c26b754", exact: true }))
    .toHaveAttribute("href", new RegExp(`version=${secondVersionId}&task=${secondTaskId}&from=works$`));
  await expect(listed).toHaveAttribute("href", new RegExp(`version=${versionId}&task=${receipt.videoTaskId}&from=works$`));
  await listed.focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("heading", { name: "成片 V2", exact: true })).toBeVisible();
  await expect(page.getByText("此版本尚无可用于播放授权的机器审核结论。")).toBeVisible();
  await page.getByRole("link", { name: "返回作品", exact: true }).click();
  await expect(listed).toBeVisible();
  await page.getByRole("link", { name: /复核 .*版本 3，任务/ }).click();
  await expect(page.getByRole("heading", { name: "成片 V3", exact: true })).toBeVisible();
  await expect(coverage.getByText("全片检查窗口 0–6 秒", { exact: true })).toBeVisible();
  await expect(coverage.getByText("此版本尚无已登记的检查结果。", { exact: true })).toBeVisible();
  await expect(coverage.getByText(/发现缺陷/)).toHaveCount(0);
  await expect(page.getByRole("button", { name: "复核全片", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: /继续制作|下载原件|复核检查窗口/ })).toHaveCount(0);
  await expect(page.getByText("尚未接受", { exact: true })).toBeVisible();
  await page.getByRole("link", { name: "返回作品", exact: true }).click();
  await page.getByRole("link", { name: /复核 .*样片版本 1，任务/ }).click();
  await expect(page.getByRole("heading", { name: "真实样片 V1", exact: true })).toBeVisible();
  await expect(coverage.getByText("样片检查窗口 0–18 秒", { exact: true })).toBeVisible();
  await expect(page.getByText("样片覆盖 0–18 秒 · 全片规划 30 秒", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: /继续制作|下载原件|导出 MP4/ })).toHaveCount(0);
  await page.getByRole("link", { name: "返回作品", exact: true }).click();
  allowedByFixture = true;
  const fromInspection = page.getByRole("link", { name: "检查窗口 0–18 秒", exact: true });
  await fromInspection.focus();
  await page.keyboard.press("Enter");
  await expect(coverage).toBeFocused();
  await page.unroute(fileRoute);
  let releaseMedia;
  const holdMedia = new Promise(resolve => { releaseMedia = resolve; });
  await page.route(fileRoute, async route => {
    await holdMedia;
    await route.abort().catch(() => {});
  });
  try {
    const locate = coverage.getByRole("button", { name: "定位至 0–18 秒", exact: true });
    await locate.focus();
    await page.keyboard.press("Enter");
    const player = page.locator("video");
    await expect(player).toHaveAttribute("src", new RegExp(`fileVersionId=${workFile.fileVersionId}.*purpose=review_playback#t=0,18$`));
    await expect(player).toBeFocused();
    inspectionDenied = true;
    await page.getByRole("button", { name: "刷新复核状态", exact: true }).click();
    await expect(page.getByRole("alert").filter({ hasText: "当前会话无法读取此作品版本。" })).toBeVisible();
    await expect(coverage).toHaveCount(0);
    await expect(player).toHaveCount(0);
  } finally {
    releaseMedia();
  }
  await page.getByRole("link", { name: "返回作品", exact: true }).click();
  await page.unroute(listRoute);
  await page.unroute(reviewRoute);
  await page.unroute(inspectionRoute);
  await page.unroute(fileRoute);
  await page.unroute(acceptRoute);
  await page.unroute(appealRoute);

  const published = await fetch(f.merchantBackend + "/__browser/publish-work", {
    method: "POST",
    headers: { "X-Fixture-Key": f.controlKey, "Content-Type": "application/json" },
    body: JSON.stringify({ taskId: receipt.videoTaskId }),
  });
  expect(published.status).toBe(200);
  const persisted = await published.json();
  const listPath = `/api/v1/workspaces/${f.workspaceId}/works`;
  const workPath = `/api/v1/workspaces/${f.workspaceId}/projects/${f.targetProjectId}/works/${persisted.workVersionId}`;
  const realList = page.waitForResponse(r => new URL(r.url()).pathname === listPath);
  await page.reload();
  const list = await realList;
  expect(list.status()).toBe(200);
  expect((await list.json()).items).toEqual([
    expect.objectContaining({
      projectId: f.targetProjectId, taskId: receipt.videoTaskId,
      review: expect.objectContaining({ ...persisted, acceptance: "unaccepted", machineReview: "unknown" }),
    }),
  ]);
  const exactLabel = `复核 浏览器主链目标项目 版本 1，任务 ${receipt.videoTaskId.slice(0, 8)}`;
  const exactReview = page.getByRole("link", { name: exactLabel, exact: true });
  const realDetail = page.waitForResponse(r => new URL(r.url()).pathname === workPath);
  await exactReview.click();
  const detail = await realDetail;
  expect(detail.status()).toBe(200);
  expect(await detail.json()).toMatchObject({ ...persisted, taskId: receipt.videoTaskId, quality: "unreviewed", machineReview: "unknown" });
  await expect(page.getByRole("heading", { name: "成片 V1", exact: true })).toBeVisible();

  await page.getByRole("link", { name: "返回作品", exact: true }).click();
  const historyButton = page.getByRole("button", { name: "查看全部正式版本", exact: true });
  const historyResponse = page.waitForResponse(r => /\/works\/[^/]+\/versions$/.test(new URL(r.url()).pathname));
  await historyButton.click();
  expect((await historyResponse).status()).toBe(200);
  const history = page.getByRole("region", { name: "浏览器主链目标项目的正式版本", exact: true });
  await expect(history.getByRole("heading", { name: "正式版本 V1", exact: true })).toBeVisible();
  await expect(history.getByText(/尚无审核结论/)).toBeVisible();
  await history.getByRole("link", { name: exactLabel, exact: true }).click();
  await expect(page.getByRole("heading", { name: "成片 V1", exact: true })).toBeVisible();
  await page.getByRole("link", { name: "返回作品", exact: true }).click();
  await expect(history.getByRole("heading", { name: "正式版本 V1", exact: true })).toBeVisible();
  await history.getByRole("link", { name: exactLabel, exact: true }).click();
  await expect(page.getByRole("heading", { name: "成片 V1", exact: true })).toBeVisible();
  const beforeReviewActions = await facts();
  await page.getByRole("button", { name: "确认接受 V1", exact: true }).click();
  await expect(page.getByText("已接受", { exact: true })).toBeVisible();
  await page.getByRole("combobox", { name: "质量问题", exact: true }).selectOption("PRICE_MISMATCH");
  await page.getByRole("button", { name: "提交质量申诉", exact: true }).click();
  await expect(page.getByText("申诉已提交 · 价格不符", { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByText("申诉已提交 · 价格不符", { exact: true })).toBeVisible();
  await expect(page.getByText("已接受", { exact: true })).toBeVisible();
  await expect(page.getByText("此版本尚无可用于播放授权的机器审核结论。")).toBeVisible();
  const origin = { headers: { Origin: f.origin } };
  const inspection = await page.request.get(`${workPath}/inspections`, origin);
  expect(inspection.status()).toBe(200);
  expect(inspection.headers()["cache-control"]).toContain("no-store");
  expect(await inspection.json()).toMatchObject({
    ...persisted, taskId: receipt.videoTaskId, status: "source_unavailable",
    playbackRequestable: false, evidence: [],
  });
  const foreign = await page.request.get(`${workPath.replace(f.workspaceId, randomUUID())}/inspections`, origin);
  expect(foreign.status()).toBe(404);
  expect(await foreign.json()).toMatchObject({ code: "NOT_FOUND" });
  const bytes = await page.request.get(`${workPath}/file`, {
    ...origin,
    params: { ...persisted.file, taskId: receipt.videoTaskId, purpose: "review_playback" },
  });
  expect(bytes.status()).toBe(403);
  expect(await bytes.json()).toMatchObject({ code: "FORBIDDEN" });
  const csrf = await page.request.get("/api/v1/auth/csrf", origin);
  expect(csrf.ok()).toBeTruthy();
  const material = await page.request.post(`${workPath}/material`, {
    headers: { ...origin.headers, "X-CSRF-Token": (await csrf.json()).csrfToken },
    data: { ...persisted.file, taskId: receipt.videoTaskId },
  });
  expect(material.status()).toBe(403);
  const materialList = await page.request.get(`/api/v1/workspaces/${f.workspaceId}/work-materials`, origin);
  expect(materialList.status()).toBe(200);
  expect(await materialList.json()).toEqual({ items: [], nextCursor: null });
  expect(await facts()).toEqual(beforeReviewActions);
  await page.getByRole("link", { name: "返回作品", exact: true }).click();
  await expect(history.getByRole("link", { name: exactLabel, exact: true })).toBeVisible();
  await page.getByRole("navigation", { name: "主导航", exact: true }).getByRole("link", { name: "通知", exact: true }).click();
  const completed = page.getByRole("listitem").filter({ has: page.getByRole("heading", { name: "制作已完成", exact: true }) });
  await expect(completed).toHaveCount(1);
  await completed.getByRole("button", { name: "标为已读", exact: true }).click();
  await expect(completed.getByText(/ · 已读$/)).toBeVisible();
  await completed.getByRole("link", { name: "查看原任务", exact: true }).click();
  const terminal = page.getByRole("region", { name: "原任务状态", exact: true });
  await expect(terminal.getByText("正式成片已完成", { exact: true })).toBeVisible();
  await expect(terminal.getByText("等待截止", { exact: true })).toHaveCount(0);
  const exactCompletion = terminal.getByRole("link", { name: "复核原成片", exact: true });
  expect(new URL(await exactCompletion.getAttribute("href"), f.origin).searchParams.get("version")).toBe(persisted.workVersionId);
  await exactCompletion.click();
  await expect(page.getByRole("heading", { name: "成片 V1", exact: true })).toBeVisible();
  expect(await facts()).toEqual(beforeReviewActions);
});

test("资料采纳预览和项目分镜按当前请求展示报价失效", async ({ page }) => {
  const f = fixture();
  await enter(page);
  await save(page, "合成商品：资料采纳与报价影响");
  await page.getByLabel("营销请求所属项目").selectOption(f.targetProjectId);
  await page.getByLabel("营销请求推广许可地域").fill("CN");
  const sent = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith("/marketing-requests"));
  await page.getByRole("button", { name: "发送营销请求", exact: true }).click();
  const request = await (await sent).json();
  const quote = page.getByRole("region", { name: "营销总报价", exact: true });
  const quoted = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith("/total-quotes"));
  await quote.getByRole("button", { name: "已核对产出，获取总报价", exact: true }).click();
  expect((await quoted).status()).toBe(200);
  const before = await facts();
  await page.getByRole("navigation", { name: "资产分类导航", exact: true }).getByRole("link", { name: "商品", exact: true }).click();
  await page.getByRole("button", { name: "新增商品", exact: true }).click();
  await page.getByLabel("名称", { exact: true }).fill("报价影响合成商品");
  await page.getByLabel("活动截止时间", { exact: true }).fill("2026-12-01T18:00");
  await page.getByRole("button", { name: "保存新版本", exact: true }).click();
  await expect(page.getByRole("status").filter({ hasText: "已保存新版本；项目继续保留原快照。" })).toBeVisible();
  await page.getByRole("button", { name: "关闭编辑", exact: true }).click();
  await expect(page.getByRole("button", { name: "编辑商品", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "编辑商品", exact: true }).click();
  await expect(page.getByLabel("活动截止时间", { exact: true })).toHaveValue("2026-12-01T18:00");
  await page.getByRole("button", { name: "关闭编辑", exact: true }).click();
  await page.getByLabel("选择项目", { exact: true }).selectOption(f.targetProjectId);
  await page.getByRole("button", { name: "查看差异并准备采纳版本 1", exact: true }).click();
  const preview = page.getByRole("region", { name: "采纳后的报价影响", exact: true });
  await expect(preview.getByText("资料修订已变化，请按新输入重新核对报价。", { exact: true })).toBeVisible();
  await expect(preview.getByText(new RegExp(request.requestId.slice(0, 8)))).toBeVisible();
  expect(await facts()).toEqual(before);
  await page.getByLabel("确认采纳差异", { exact: true }).check();
  await page.getByRole("button", { name: "确认采纳此版本", exact: true }).click();
  await expect(page.getByRole("region", { name: "当前报价影响", exact: true }).getByText("资料修订已变化，请按新输入重新核对报价。", { exact: true })).toBeVisible();
  await page.getByRole("navigation", { name: "主导航", exact: true }).getByRole("link", { name: "项目", exact: true }).click();
  const target = page.getByRole("listitem").filter({ has: page.getByRole("heading", { name: "浏览器主链目标项目", exact: true }) });
  await expect(target.getByText(/需要重新确认/)).toBeVisible();
  await target.getByRole("link", { name: "打开分镜", exact: true }).click();
  const impact = page.getByRole("region", { name: "当前报价影响", exact: true });
  await expect(impact.getByText("资料修订已变化，请按新输入重新核对报价。", { exact: true })).toBeVisible();
  await expect(impact.getByText(new RegExp(request.requestId.slice(0, 8)))).toBeVisible();
  await page.screenshot({ path: test.info().outputPath("quote-reconfirmation.png"), fullPage: true });
  expect(await facts()).toEqual(before);
  await page.getByRole("link", { name: "返回项目", exact: true }).click();
  await expect(page.getByRole("heading", { name: "浏览器主链目标项目", exact: true })).toBeVisible();
  await page.goto(`/w/${f.workspaceId}/projects/${f.targetProjectId}/storyboard?videoTaskId=${request.videoTaskId}`);
  const selectTask = page.getByRole("combobox", { name: "营销请求", exact: true });
  await expect(selectTask).toHaveValue(request.videoTaskId);
  const stage = page.getByRole("region", { name: "营销阶段产出", exact: true });
  await expect(stage.getByText("等待确认总报价。", { exact: true })).toBeVisible();
  const otherTask = await selectTask.locator("option").evaluateAll((options, currentTask) =>
    options.find(option => option.value !== currentTask)?.value, request.videoTaskId);
  expect(otherTask).toBeTruthy();
  await selectTask.selectOption(otherTask);
  await expect(stage.getByText("已发布的合成测试脚本", { exact: true })).toBeVisible();
  await page.getByLabel("脚本", { exact: true }).fill("保存修订时保留当前营销任务");
  await page.getByRole("button", { name: "保存新修订", exact: true }).click();
  await expect(page.getByRole("status").filter({ hasText: "已保存新修订" })).toBeVisible();
  await expect(selectTask).toHaveValue(otherTask);
});

test("在原分镜核对实际旁白并恢复冲突和采纳回执", async ({ page }) => {
  const f = fixture();
  await page.addInitScript(() => {
    const original = URL.createObjectURL.bind(URL);
    const audioSizes = new Map();
    URL.createObjectURL = object => {
      const url = original(object);
      if (object instanceof Blob && object.type === "audio/wav") audioSizes.set(url, object.size);
      return url;
    };
    window.narrationPreviewSize = url => audioSizes.get(url);
  });
  await enter(page);
  await page.getByRole("navigation", { name: "主导航", exact: true }).getByRole("link", { name: "项目", exact: true }).click();
  const project = page.getByRole("listitem").filter({ has: page.getByRole("heading", { name: "浏览器旁白分镜", exact: true }) });
  await project.getByRole("link", { name: "打开分镜", exact: true }).click();
  await expect(page.getByText(/分镜修订 2.*已确认/)).toBeVisible();
  const narration = page.getByRole("region", { name: "句级字幕与旁白", exact: true });
  await expect(narration.getByText("200–2400", { exact: true })).toBeVisible();
  await expect(narration.getByText(new RegExp(f.timelineAudioVersionId))).toBeVisible();
  const originalAudio = page.waitForResponse(response => new URL(response.url()).pathname.endsWith("/document/versions/2/audio/source-narration/preview"));
  await page.getByRole("button", { name: "试听原音轨", exact: true }).click();
  const audio = page.locator("audio[aria-label='source-narration.wav']");
  await expect(audio).toBeVisible();
  await expect(audio).toHaveAttribute("src", /^blob:/);
  expect(await audio.evaluate(element => element.playbackRate)).toBe(1);
  const response = await originalAudio;
  expect(response.headers()["content-type"]).toBe("audio/wav");
  expect(await audio.evaluate(element => window.narrationPreviewSize(element.src))).toBe(44 + 7 * 16000 * 2);
  const exactWav = await page.request.get(response.url(), { headers: { Origin: f.origin } });
  expect(exactWav.status()).toBe(200);
  const wav = await exactWav.body();
  expect(wav.subarray(0, 4).toString()).toBe("RIFF");
  expect(wav.subarray(8, 12).toString()).toBe("WAVE");
  expect(wav.readUInt32LE(24)).toBe(16000);
  expect(wav.readUInt32LE(40)).toBe(7 * 16000 * 2);
  expect(wav.length).toBe(44 + 7 * 16000 * 2);
  expect(wav.readInt16LE(44 + 2 * 1600)).toBe(0);
  expect(Math.abs(wav.readInt16LE(44 + 2 * 16008))).toBeGreaterThan(500);
  await page.getByRole("button", { name: "关闭试听", exact: true }).click();

  const start = narration.getByLabel("句 1 源开始（毫秒）", { exact: true });
  const end = narration.getByLabel("源结束（毫秒）", { exact: true });
  const preview = narration.getByRole("button", { name: "预览字幕候选", exact: true });
  await start.fill("800");
  await end.fill("2800");
  await preview.click();
  await expect(narration.getByText("300–2300", { exact: true })).toBeVisible();
  await expect(narration.getByText("200–2400", { exact: true })).toBeVisible();
  await narration.getByRole("button", { name: "取消候选", exact: true }).click();
  await expect(start).toHaveValue("800");
  await expect(page.getByText(/分镜修订 2.*已确认/)).toBeVisible();
  const transcript = narration.getByRole("textbox", { name: "已核对的旁白文字", exact: true });
  await transcript.fill("与对白不符");
  await preview.click();
  await expect(narration.getByRole("alert")).toContainText("是否逐字一致");
  await expect(page.getByRole("heading", { name: /比较服务器版本/ })).toHaveCount(0);
  await transcript.fill("独立旁白");

  const competing = await page.context().newPage();
  try {
    await competing.goto(page.url());
    const gain = competing.getByRole("spinbutton", { name: /增益/ });
    await expect(gain).toHaveValue("650");
    await gain.fill("750");
    const saved = competing.waitForResponse(response => response.request().method() === "PUT" && new URL(response.url()).pathname.endsWith("/storyboard/document"));
    await competing.getByRole("button", { name: "保存新修订", exact: true }).click();
    expect((await saved).status()).toBe(200);
  } finally {
    await competing.close();
  }
  const stale = page.waitForResponse(response => new URL(response.url()).pathname.endsWith("/narration-alignment-candidates"));
  await preview.click();
  expect((await stale).status()).toBe(409);
  await expect(page.getByRole("heading", { name: "比较服务器版本（修订 3）", exact: true })).toBeVisible();
  await expect(start).toHaveValue("800");
  await expect(end).toHaveValue("2800");
  await page.getByRole("button", { name: "采用服务器版本", exact: true }).click();
  await page.getByRole("button", { name: "确认放弃本地修改并采用", exact: true }).click();
  await expect(page.getByRole("spinbutton", { name: /增益/ })).toHaveValue("750");
  await expect(start).toHaveValue("800");
  await preview.click();
  await expect(narration.getByText("300–2300", { exact: true })).toBeVisible();

  let adoptionRequests = 0;
  page.on("request", request => {
    if (request.method() === "PUT" && new URL(request.url()).pathname.endsWith("/storyboard/document/narration-alignment")) adoptionRequests++;
  });
  await page.route("**/storyboard/document/narration-alignment", async route => {
    const persisted = await route.fetch();
    expect(persisted.status()).toBe(200);
    await route.abort("failed");
  }, { times: 1 });
  await narration.getByRole("button", { name: "采纳为新修订", exact: true }).click();
  await expect(narration.getByText("原采纳结果待核对 · 目标修订 4", { exact: true })).toBeVisible();
  const targetRead = page.waitForResponse(response => response.request().method() === "GET" && new URL(response.url()).pathname.endsWith("/document/versions/4"));
  page.once("dialog", dialog => dialog.accept());
  await page.reload();
  expect((await targetRead).status()).toBe(200);
  await expect(narration.getByText("已核对原采纳结果。字幕保存在分镜修订 4。", { exact: true })).toBeVisible();
  await expect(narration.getByText("300–2300", { exact: true })).toBeVisible();
  await expect(page.getByText(/分镜修订 4.*待确认/)).toBeVisible();
  expect(adoptionRequests).toBe(1);
  const old = await page.request.get(`/api/v1/workspaces/${f.workspaceId}/projects/${f.timelineProjectId}/storyboard/document/versions/2`, { headers: { Origin: f.origin } });
  expect(old.status()).toBe(200);
  expect(await old.json()).toMatchObject({ confirmed: true, revision: "2", content: {
    captionCues: [{ startMs: "200", endMs: "2400", text: "独立旁白" }],
    audioTracks: [{ fileVersionId: f.timelineAudioVersionId, gainMilli: 650 }],
  } });
  await page.getByRole("link", { name: "返回项目", exact: true }).click();
  await expect(project).toBeVisible();
});

test("两端登录完成原任务补件、审核及重新报价", async ({ page, browser }) => {
  const f = fixture();
  await enter(page);
  await save(page, "合成活动：运营补件主链");
  await page.getByLabel("营销请求所属项目").selectOption(f.targetProjectId);
  await page.getByLabel("营销请求推广许可地域").fill("CN");
  const sent = page.waitForResponse(r => r.request().method() === "POST" && r.url().endsWith("/marketing-requests"));
  await page.getByRole("button", { name: "发送营销请求", exact: true }).click();
  const admission = await sent;
  expect(admission.status()).toBe(202);
  const { videoTaskId } = await admission.json();
  const issueQuote = async (card) => {
    const result = page.waitForResponse(r => r.request().method() === "POST" && r.url().endsWith("/total-quotes"));
    await card.getByRole("button", { name: "已核对产出，获取总报价", exact: true }).click();
    const response = await result;
    expect(response.status()).toBe(200);
    return response.json();
  };
  const originalCard = page.getByRole("region", { name: "营销总报价" });
  let firstQuote;
  await page.route("**/total-quotes", async route => {
    const committed = await route.fetch();
    expect(committed.status()).toBe(200);
    firstQuote = await committed.json();
    await route.abort("connectionreset");
  }, { times: 1 });
  await originalCard.getByRole("button", { name: "已核对产出，获取总报价", exact: true }).click();
  await expect(originalCard.getByRole("alert")).toContainText("本次结果暂时未知");

  const adminContext = await browser.newContext();
  try {
    const admin = await adminContext.newPage();
    await admin.goto(f.origin.replace("localhost", "admin.localhost") + "/admin/login");
    await admin.getByLabel("邮箱", { exact: true }).fill(f.supplementAdminEmail);
    await admin.getByLabel("密码", { exact: true }).fill(f.password);
    await admin.getByLabel("MFA 验证码", { exact: true }).fill(f.supplementAdminCode);
    await admin.getByRole("button", { name: "登录", exact: true }).click();
    await admin.getByRole("link", { name: "进入运营后台", exact: true }).click();
    await admin.getByRole("navigation", { name: "后台导航" })
      .getByRole("link", { name: "视频任务", exact: true }).click();
    await expect(admin.getByText(/^本页读取于 /)).toBeVisible();
    await admin.getByLabel("任务 ID", { exact: true }).fill(videoTaskId);
    const filteredTasks = admin.waitForResponse(response => {
      const url = new URL(response.url());
      return url.pathname === "/api/v1/admin/video-tasks" && url.searchParams.get("taskId") === videoTaskId;
    });
    await admin.getByRole("button", { name: "查询", exact: true }).click();
    expect((await filteredTasks).status()).toBe(200);
    await admin.getByRole("link", { name: videoTaskId, exact: true }).click();
    await expect(admin.getByRole("heading", { name: "视频任务详情", exact: true })).toBeVisible();
    await expect(admin.getByRole("region", { name: "执行时间线", exact: true })
      .getByText("受理", { exact: true })).toBeVisible();
    await admin.getByRole("link", { name: "返回视频任务", exact: true }).click();
    await expect(admin.getByRole("heading", { name: "视频任务", exact: true })).toBeVisible();
    await expect(admin.getByLabel("任务 ID", { exact: true })).toHaveValue(videoTaskId);
    await admin.getByLabel("商家与账号").getByRole("link", { name: "商家空间", exact: true }).click();
    const spaces = admin.getByRole("region", { name: "空间列表", exact: true });
    await admin.getByLabel("空间名称或完整空间 ID").fill(f.workspaceId);
    await admin.getByRole("button", { name: "查询", exact: true }).click();
    await spaces.getByRole("button").first().click();
    const task = admin.getByRole("region", { name: "关联任务" })
      .getByRole("listitem").filter({ hasText: videoTaskId });
    await task.getByRole("button", { name: "补件与审核", exact: true }).click();
    await task.getByLabel("需要补充的资料").fill("请补上促销开始日期。");
    await task.getByRole("button", { name: "发起补件", exact: true }).click();
    await expect(task.getByText("等待商家补交", { exact: true })).toBeVisible();

    await page.getByRole("link", { name: "项目", exact: true }).click();
    const project = page.getByRole("listitem").filter({ has: page.getByRole("heading", { name: "浏览器主链目标项目", exact: true }) });
    await project.getByRole("link", { name: "打开分镜", exact: true }).click();
    const supplement = page.getByRole("region", { name: "任务补资料", exact: true });
    const selected = new URL(page.url());
    selected.searchParams.set("videoTaskId", videoTaskId);
    await page.goto(selected.href);
    const item = supplement.getByRole("article").filter({ hasText: videoTaskId });
    await expect(item.getByText("请补上促销开始日期。", { exact: false })).toBeVisible();
    const status = page.getByRole("region", { name: "原任务状态", exact: true });
    const statusLink = status.getByRole("link", { name: "补充原任务资料", exact: true });
    await expect(statusLink).toHaveAttribute("href", `#task-input-${videoTaskId}`);
    await statusLink.click();
    await expect(page).toHaveURL(new RegExp(`#task-input-${videoTaskId}$`));
    await item.getByLabel("补充资料", { exact: true }).fill("2026 年 12 月 19 日。");
    await item.getByRole("button", { name: "提交运营审核", exact: true }).click();
    await expect(item.getByText("已提交，等待运营审核。", { exact: true })).toBeVisible();
    await expect(item.getByRole("region", { name: "营销总报价" })).toHaveCount(0);

    await task.getByRole("button", { name: "刷新补件", exact: true }).click();
    await expect(task.getByText("2026 年 12 月 19 日。", { exact: false })).toBeVisible();
    await task.getByRole("button", { name: "审核通过", exact: true }).click();
    await expect(task.getByText("当前补件已通过", { exact: true })).toBeVisible();
    await status.getByRole("button", { name: "刷新任务状态", exact: true }).click();
    await expect(status.getByText("等待确认", { exact: true })).toBeVisible();
    await expect(statusLink).toHaveCount(0);
    await supplement.getByRole("button", { name: "刷新补件", exact: true }).click();
    const freshCard = item.getByRole("region", { name: "营销总报价" });
    const fresh = await issueQuote(freshCard);
    expect(fresh.quoteId).not.toBe(firstQuote.quoteId);
    expect(fresh.summary.videoTaskId).toBe(videoTaskId);
    const beforeConfirm = await facts();
    const confirmPath = `/marketing-requests/${videoTaskId}/total-quotes/${fresh.quoteId}/confirm`;
    const confirmations = observe(page);
    await page.route(`**${confirmPath}`, async route => {
      const committed = await route.fetch();
      expect(committed.status()).toBe(202);
      await route.abort("connectionreset");
    }, { times: 1 });
    await freshCard.getByRole("button", { name: `确认总报价并预占 ${fresh.maxCredits} Credits`, exact: true }).click();
    await expect(freshCard.getByRole("alert")).toContainText("本次结果暂时未知");
    const committed = await facts();
    expect(committed.reservations).toBe(beforeConfirm.reservations + 1);
    expect(committed.runs).toBe(beforeConfirm.runs + 1);
    await page.reload({ waitUntil: "domcontentloaded" });
    await freshCard.getByRole("button", { name: "恢复总报价确认结果", exact: true }).click();
    await expect(freshCard.getByText("总报价已确认或恢复，阶段命令已提交。", { exact: false })).toBeVisible();
    expect(confirmations).toHaveLength(2);
    expect(confirmations[1]).toEqual(confirmations[0]);
    expect(confirmations[0].path.endsWith(confirmPath)).toBe(true);
    expect(await facts()).toEqual(committed);
    await page.getByRole("link", { name: "返回项目", exact: true }).click();
    await expect(project.getByRole("link", { name: "打开分镜", exact: true })).toBeVisible();
  } finally {
    await adminContext.close();
  }
});

test("从原任务提交重生成并在刷新后恢复同一动作", async ({ page }) => {
  const f = fixture();
  await enter(page);
  await save(page, "合成商品：阶段重生成与原键恢复");
  await page.getByLabel("营销请求所属项目").selectOption(f.targetProjectId);
  await page.getByLabel("营销请求推广许可地域").fill("CN");
  const sent = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith("/marketing-requests"));
  await page.getByRole("button", { name: "发送营销请求", exact: true }).click();
  const admitted = await sent;
  expect(admitted.status()).toBe(202);
  const { videoTaskId } = await admitted.json();
  const quote = page.getByRole("region", { name: "营销总报价", exact: true });
  const quoted = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith("/total-quotes"));
  await quote.getByRole("button", { name: "已核对产出，获取总报价", exact: true }).click();
  expect((await quoted).status()).toBe(200);
  const confirmed = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith("/confirm"));
  await quote.getByRole("button", { name: /确认总报价并预占/ }).click();
  expect((await confirmed).status()).toBe(202);
  const published = await fetch(f.merchantBackend + "/__browser/publish-preview", {
    method: "POST",
    headers: { "X-Fixture-Key": f.controlKey, "Content-Type": "application/json" },
    body: JSON.stringify({ taskId: videoTaskId }),
  });
  expect(published.status).toBe(204);
  const project = page.getByRole("listitem").filter({ has: page.getByRole("heading", { name: "浏览器主链目标项目", exact: true }) });
  const storyboard = page.getByRole("link", { name: "前往项目分镜", exact: true });
  await expect(storyboard).toHaveAttribute("href", new RegExp(`videoTaskId=${videoTaskId}$`));
  await storyboard.click();
  const stage = page.getByRole("region", { name: "营销阶段产出", exact: true });
  const path = `/marketing-requests/${videoTaskId}/stage-preview/regenerations`;
  let original;
  await page.route(`**${path}`, async route => {
    const persisted = await route.fetch();
    expect(persisted.status()).toBe(202);
    original = await persisted.json();
    expect(original.videoTaskId).toBe(videoTaskId);
    await route.abort("connectionreset");
  }, { times: 1 });
  const before = await facts();
  await stage.getByRole("button", { name: "重新生成脚本与分镜", exact: true }).click();
  await expect(stage.getByRole("alert")).toContainText("提交结果待核对");
  const queued = await facts();
  expect(queued.jobs).toBe(before.jobs + 1);
  expect(queued.reservations).toBe(before.reservations);
  await page.reload();
  const replayed = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith(path));
  await stage.getByRole("button", { name: "恢复原重生成动作", exact: true }).click();
  const replay = await replayed;
  expect(replay.status()).toBe(202);
  expect(await replay.json()).toEqual(original);
  expect(await facts()).toEqual(queued);

  async function finishIncludedRegeneration() {
    const published = await fetch(f.merchantBackend + "/__browser/publish-preview", {
      method: "POST",
      headers: { "X-Fixture-Key": f.controlKey, "Content-Type": "application/json" },
      body: JSON.stringify({ taskId: videoTaskId, regeneration: true }),
    });
    expect(published.status).toBe(204);
    await stage.getByRole("button", { name: "刷新阶段产出", exact: true }).click();
  }
  const regenerate = stage.getByRole("button", { name: "重新生成脚本与分镜", exact: true });
  await finishIncludedRegeneration();
  const anotherIncluded = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith(path));
  await regenerate.click();
  expect((await anotherIncluded).status()).toBe(202);
  await expect(regenerate).toHaveCount(0);
  await finishIncludedRegeneration();
  const beforeQuote = await facts();
  const increment = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith("/stage-preview/regeneration-quotes"));
  await regenerate.click();
  const quotedIncrement = await increment;
  expect(quotedIncrement.status()).toBe(200);
  const priced = await quotedIncrement.json();
  await expect(stage.getByText(`本次最多预占 ${priced.maxCredits} 积分。`, { exact: false })).toBeVisible();
  const afterQuote = await facts();
  expect(afterQuote.reservations).toBe(beforeQuote.reservations);
  expect(afterQuote.jobs).toBe(beforeQuote.jobs);
  const confirmPath = `/marketing-requests/${videoTaskId}/stage-preview/regeneration-quotes/${priced.quoteId}/confirm`;
  let paidReceipt;
  await page.route(`**${confirmPath}`, async route => {
    const persisted = await route.fetch();
    expect(persisted.status()).toBe(202);
    paidReceipt = await persisted.json();
    await route.abort("connectionreset");
  }, { times: 1 });
  await stage.getByRole("button", { name: "确认报价并重新生成", exact: true }).click();
  await expect(stage.getByRole("alert")).toContainText("提交结果待核对");
  const afterConfirm = await facts();
  expect(afterConfirm.reservations).toBe(beforeQuote.reservations + 1);
  expect(afterConfirm.jobs).toBe(beforeQuote.jobs + 1);
  expect(paidReceipt.videoTaskId).toBe(videoTaskId);
  await page.reload();
  const confirmReplay = page.waitForResponse(r => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith(confirmPath));
  await stage.getByRole("button", { name: "恢复原重生成动作", exact: true }).click();
  const restored = await confirmReplay;
  expect(restored.status()).toBe(202);
  expect(await restored.json()).toEqual(paidReceipt);
  expect(await facts()).toEqual(afterConfirm);
  await page.getByRole("link", { name: "返回项目", exact: true }).click();
  await expect(project).toBeVisible();
});
