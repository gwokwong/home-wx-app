const test = require("node:test"), assert = require("node:assert/strict");
const { request, subscribe } = require("../miniprogram/utils/api");
let app, pending, subscription;
global.getApp = () => app;
global.wx = {
  request: (o) => pending.push(o),
  getStorageSync: () => false,
  setStorageSync() {},
  requestSubscribeMessage: (o) => (subscription = o),
};
function setup() {
  pending = [];
  app = { globalData: { openid: "first", token: "first-token", boot: { subscribeTemplates: { record: "template" } } } };
}
function respond(o, status, data = {}) {
  o.success({ statusCode: status, data: { code: status >= 400 ? status : 0, data } });
}
test("late 401 from an old account cannot log in or retry under the new account", async () => {
  setup();
  let logins = 0;
  app.login = async () => logins++;
  const result = request("/records/batch", "POST", { familyId: "first-family" });
  app.globalData = { openid: "second", token: "second-token" };
  respond(pending[0], 401);
  await assert.rejects(result, /登录身份已变化/);
  assert.equal(logins, 0);
  assert.equal(pending.length, 1);
});
test("account change during token renewal prevents replay", async () => {
  setup();
  app.login = async () => { app.globalData.openid = "second"; };
  const result = request("/records/batch", "POST", {});
  respond(pending[0], 401);
  await assert.rejects(result, /登录身份已变化/);
  assert.equal(pending.length, 1);
});
test("successful response from an old account cannot populate new account state", async () => {
  setup();
  const result = request("/bootstrap");
  app.globalData = { openid: "second", token: "second-token" };
  respond(pending[0], 200, { family: "private" });
  await assert.rejects(result, /登录身份已变化/);
});
test("token renewal for the same account reuses the write request ID", async () => {
  setup();
  app.login = async () => { app.globalData.token = "renewed-token"; };
  const result = request("/records/batch", "POST", {});
  respond(pending[0], 401);
  await new Promise((r) => setImmediate(r));
  assert.equal(pending.length, 2);
  assert.equal(pending[0].data.requestId, pending[1].data.requestId);
  assert.equal(pending[1].header.Authorization, "Bearer renewed-token");
  respond(pending[1], 200, { success: true });
  assert.deepEqual(await result, { success: true });
});
test("late subscription callback cannot grant quota to a different account", () => {
  setup();
  subscribe("record");
  app.globalData = { openid: "second", token: "second-token" };
  subscription.success({ template: "accept" });
  assert.equal(pending.length, 0);
});

test("pre-family subscription uses public templates and deduplicates at most three template IDs", async () => {
  setup();
  app.globalData.boot = null;
  app.globalData.config = { subscribeTemplates: { join_result: "join", plan: "daily", class: "daily", todo: "todo", handover: "handover" } };
  const result = subscribe(["join_result", "plan", "class", "todo", "handover"]);
  assert.deepEqual(subscription.tmplIds, ["join", "daily", "todo"]);
  subscription.success({ join: "accept", daily: "reject", todo: "accept" });
  await new Promise((r) => setImmediate(r));
  assert.equal(pending.length, 3);
  for (const o of pending) respond(o, 200);
  assert.equal((await result).accepted, 2);
});

test("subscription failure resolves without preventing the user's main action", async () => {
  setup();
  const result = subscribe("record");
  subscription.fail({ errMsg: "denied" });
  assert.equal((await result).accepted, 0);
});
