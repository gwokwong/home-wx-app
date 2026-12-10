const test = require("node:test"), assert = require("node:assert/strict");
const { invitationCode } = require("../miniprogram/utils/invite");
const disk = new Map();
let definition, current, calls, switched, responder, subscriptions;
global.getApp = () => current;
global.Page = (d) => (definition = d);
global.wx = {
  getStorageSync: (k) => disk.get(k),
  setStorageSync: (k, v) => disk.set(k, v),
  removeStorageSync: (k) => disk.delete(k),
  showToast() {},
  switchTab: (o) => switched.push(o.url),
  request: (o) => {
    calls.push(new URL(o.url).pathname);
    Promise.resolve().then(() => responder(o));
  },
  requestSubscribeMessage: (o) => {
    subscriptions.push(o.tmplIds);
    o.success(Object.fromEntries(o.tmplIds.map((id) => [id, "accept"])));
  },
};
require("../miniprogram/pages/setup/index");
const setupPage = definition;
require("../miniprogram/pages/family/index");
const familyPage = definition;
function page(def = setupPage) {
  return { ...def, data: JSON.parse(JSON.stringify(def.data)), setData(p) { Object.assign(this.data, p); } };
}
function fresh(loggedIn = true) {
  disk.clear(); calls = []; switched = []; subscriptions = [];
  current = {
    ready: Promise.resolve(),
    globalData: { openid: loggedIn ? "user" : "", token: loggedIn ? "token" : "", familyId: "existing-family", config: { subscribeTemplates: { join_result: "result-template" } } },
    login: async () => { current.globalData.openid = "user"; current.globalData.token = "token"; },
    load: async () => { calls.push("load"); return {}; },
  };
  responder = (o) => {
    const path = new URL(o.url).pathname;
    const data = path === "/api/invites/preview" ? { familyId: "invited-family", familyName: "受邀家庭", role: "viewer" }
      : path === "/api/families/join" ? { status: "pending" }
      : path === "/api/families/join-status" ? { status: "active" } : {};
    o.success({ statusCode: 200, data: { code: 0, data } });
  };
}
test("invitation parser handles shared links, encoded scene and scan paths without accepting malformed codes", () => {
  for (const options of [{ code: "123456" }, { scene: "c%3D123456" }, { scene: "c%253D123456" }, { path: "pages/setup/index?scene=c%3D123456" }, { q: "https%3A%2F%2Fexample.com%2F%3Fcode%3D123456" }, { result: "123456" }])
    assert.equal(invitationCode(options), "123456");
  for (const options of [{ code: "12345" }, { scene: "c=1234567" }, { result: "%malformed" }, { result: "unrelated123456" }])
    assert.equal(invitationCode(options), "");
});
test("shared invitation for a logged-in member previews the target without entering their old family", async () => {
  fresh(); const p = page();
  await p.onLoad({ code: "123456" });
  assert.equal(p.data.mode, "join");
  assert.equal(p.data.preview.familyName, "受邀家庭");
  assert.equal(p.data.preview.roleName, "只读成员");
  assert.deepEqual(switched, []);
  assert.equal(calls.includes("load"), false);
});
test("invitation survives login and still requires an explicit application", async () => {
  fresh(false); const p = page();
  await p.onLoad({ scene: "c%3D123456" });
  assert.equal(p.data.mode, "login");
  assert.equal(calls.length, 0);
  p.data.consent = true;
  await p.login();
  assert.equal(p.data.mode, "join");
  assert.equal(p.data.preview.code, "123456");
  assert.equal(calls.includes("/api/families/join"), false);
});
test("first submit previews the family; confirmed submit waits for subscription grant before applying", async () => {
  fresh(); const p = page();
  p.data.mode = "join"; p.data.code = "123456"; p.data.nickname = "家人";
  await p.save();
  assert.equal(calls.includes("/api/families/join"), false);
  await p.save();
  assert.deepEqual(subscriptions, [["result-template"]]);
  assert(calls.indexOf("/api/subscribe/grant") < calls.indexOf("/api/families/join"));
  assert.match(p.data.joinStatus, /等待管理员审批/);
  assert.equal(disk.get("fh_join_user").familyId, "invited-family");
});
test("editing the invite code clears the old family confirmation", async () => {
  fresh(); const p = page(); await p.onLoad({ code: "123456" });
  p.input({ currentTarget: { dataset: { field: "code" } }, detail: { value: "654321" } });
  assert.equal(p.data.preview, null);
});
test("approval result opens the approved family rather than an existing family", async () => {
  fresh(); const p = page();
  await p.onLoad({ familyId: "approved-family", notice: "join_result" });
  assert.equal(current.globalData.familyId, "approved-family");
  assert.deepEqual(switched, ["/pages/home/index"]);
});
test("family sharing contains only the invite code and a registered landing page", () => {
  fresh(); const p = page(familyPage);
  p.data.inviteCode = "123456";
  assert.equal(p.onShareAppMessage().path, "/pages/setup/index?code=123456");
  p.closeCode();
  assert.equal(p.onShareAppMessage().path, "/pages/setup/index");
});
