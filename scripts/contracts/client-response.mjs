import assert from "node:assert/strict";
import { createAPIClient } from "../../packages/api-client/src/index.ts";

assert.equal(process.versions.node.split(".")[0], "24", "contract integration requires the project's Node 24");
const baseUrl = process.env.TEST_HTTP_CONTRACT_BASE;
assert.ok(baseUrl?.startsWith("http://127.0.0.1:"));

// Test-only cookie jars connect the real shared client to the real loopback API.
// Cookie values and authentication responses never enter the result report.
function client(domain) {
  const cookies = new Map();
  return createAPIClient({
    baseUrl: `${baseUrl}/api/v1`,
    fetch: async (request) => {
      assert.equal(new URL(request.url).origin, baseUrl);
      assert.equal(request.cache, "no-store");
      assert.equal(request.credentials, "same-origin");
      const headers = new Headers(request.headers);
      headers.set("Origin", `https://${domain}.test`);
      if (cookies.size) headers.set("Cookie", [...cookies].map(([key, value]) => `${key}=${value}`).join("; "));
      const response = await fetch(new Request(request, { headers, signal: AbortSignal.timeout(10_000) }));
      for (const value of response.headers.getSetCookie()) {
        const pair = value.split(";", 1)[0];
        const split = pair.indexOf("=");
        cookies.set(pair.slice(0, split), pair.slice(split + 1));
      }
      return response;
    },
  });
}

const merchant = client("merchant");
const csrf = await merchant.GET("/auth/csrf");
assert.equal(csrf.response.status, 200);
const token = csrf.data.csrfToken;
const login = await merchant.POST("/auth/login", {
  headers: { "X-CSRF-Token": token },
  body: { email: "owner@example.test", password: "a-local-test-passphrase" },
});
assert.equal(login.response.status, 200);
assert.equal((await merchant.GET("/auth/session")).data.identityDomain, "merchant");

const created = await merchant.POST("/workspaces", {
  headers: { "X-CSRF-Token": token, "Idempotency-Key": "synthetic:contract-workspace" },
  body: { name: "合成契约空间" },
});
assert.equal(created.response.status, 201);
const first = await merchant.GET("/workspaces", { params: { query: { limit: 1 } } });
assert.equal(first.response.status, 200);
assert.equal(first.data.items.length, 1);
assert.equal(typeof first.data.pageInfo.nextCursor, "string");
const second = await merchant.GET("/workspaces", { params: { query: { limit: 1, cursor: first.data.pageInfo.nextCursor } } });
assert.equal(second.response.status, 200);
assert.equal(second.data.pageInfo.nextCursor, null);
assert.ok(Object.hasOwn(second.data.pageInfo, "nextCursor"));

const current = first.data.items[0];
const changed = await merchant.PATCH("/workspaces/{workspaceId}", {
  params: { path: { workspaceId: current.id } }, headers: { "X-CSRF-Token": token },
  body: { name: "合成新名称", expectedRevision: current.revision },
});
assert.equal(changed.response.status, 200);
const conflict = await merchant.PATCH("/workspaces/{workspaceId}", {
  params: { path: { workspaceId: current.id } }, headers: { "X-CSRF-Token": token },
  body: { name: "合成旧修订", expectedRevision: current.revision },
});
assert.equal(conflict.response.status, 409);
assert.equal(conflict.error.code, "CONFLICT");
assert.equal(conflict.error.requestId, conflict.response.headers.get("X-Request-ID"));

const admin = client("admin");
const adminCsrf = (await admin.GET("/admin/auth/csrf")).data.csrfToken;
const adminLogin = await admin.POST("/admin/auth/login", {
  headers: { "X-CSRF-Token": adminCsrf },
  body: { email: "http-contract-client-admin@example.test", password: "a-local-test-passphrase", code: process.env.TEST_HTTP_CONTRACT_TOTP },
});
assert.equal(adminLogin.response.status, 200);
const draft = {
  code: "contract_exact", currency: "CNY", amountMinor: "9007199254740993", credits: "9007199254740993",
  exchangeRateCny: "1", channelFeeRatio: "0.0025", evidenceRef: "synthetic:http-contract",
};
const price = await admin.POST("/admin/catalog/package-prices", {
  headers: { "X-CSRF-Token": adminCsrf }, body: { draft },
});
assert.equal(price.response.status, 201);
assert.equal(price.data.draft.amountMinor, draft.amountMinor);
assert.equal(price.data.draft.credits, draft.credits);
assert.equal(typeof price.data.draft.channelFeeRatio, "string");
const normalize = (value) => value.replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "");
assert.equal(normalize(price.data.draft.channelFeeRatio), draft.channelFeeRatio);
assert.ok(price.data.createdAt.endsWith("Z"));
assert.equal(price.data.publishedAt, null);
const history = await admin.GET("/admin/catalog/package-prices");
assert.equal(history.response.status, 200);
assert.equal(history.data[0].draft.credits, draft.credits);
const refused = await admin.POST("/admin/catalog/package-prices", { headers: { "X-CSRF-Token": "synthetic-wrong-csrf" }, body: { draft } });
assert.equal(refused.response.status, 403);
assert.equal(refused.error.code, "CSRF_REJECTED");

const anonymous = client("merchant");
const missing = await anonymous.GET("/auth/session");
assert.equal(missing.response.status, 401);
assert.equal(missing.error.code, "UNAUTHENTICATED");
assert.equal(missing.error.requestId, missing.response.headers.get("X-Request-ID"));
assert.deepEqual(missing.error.details, []);
assert.deepEqual(missing.error.params, {});
console.log("SHARED_CLIENT_CONTRACT_PASS " + JSON.stringify({ statuses: [200, 201, 401, 403, 409], exactCredits: true, exactDecimal: true, cursorStringAndNull: true, utc: true }));
