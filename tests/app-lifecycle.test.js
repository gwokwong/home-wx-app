const test = require("node:test"),
  assert = require("node:assert/strict");
const disk = new Map();
let definition, current, responder, network;
function wxRequest(o) {
  Promise.resolve().then(() => responder(o));
}
global.wx = {
  getStorageSync: (k) => disk.get(k),
  setStorageSync: (k, v) => disk.set(k, v),
  removeStorageSync: (k) => disk.delete(k),
  request: wxRequest,
  onNetworkStatusChange: (fn) => (network = fn),
  reLaunch: () => {},
};
global.getApp = () => current;
global.App = (d) => (definition = d);
require("../miniprogram/app");
function fresh() {
  disk.clear();
  current = {
    ...definition,
    globalData: {
      token: "token",
      openid: "user",
      familyId: "family",
      babyId: "baby",
      boot: null,
      config: { demo: true },
      queue: null,
    },
    ready: Promise.resolve(),
  };
  return current;
}
const boot = {
  family: { id: "family" },
  date: require("../miniprogram/utils/data").today(),
  babies: [{ id: "baby" }],
  canWrite: true,
};
test("cold launch loads config after the app instance becomes available", async () => {
  const app = fresh();
  current = undefined;
  let requests = 0;
  responder = (o) => {
    requests++;
    assert.ok(o.url.endsWith("/config"));
    o.success({ statusCode: 200, data: { code: 0, data: { demo: true } } });
  };
  app.onLaunch();
  current = app;
  await app.ready;
  assert.equal(requests, 1);
  assert.equal(app.globalData.config.demo, true);
  assert.equal(disk.get("fh_config").demo, true);
});
test("online permission rejection does not fall back to a stale family cache", async () => {
  const app = fresh();
  disk.set("fh_boot_user", boot);
  responder = (o) => {
    if (o.url.endsWith("/me"))
      o.success({
        statusCode: 200,
        data: { code: 0, data: { families: [{ id: "family" }] } },
      });
    else
      o.success({
        statusCode: 403,
        data: { code: 40301, message: "成员资格已撤销" },
      });
  };
  await assert.rejects(app.load(), /成员资格已撤销/);
  assert.equal(disk.has("fh_boot_user"), false);
  assert.equal(app.globalData.boot, null);
});
test("re-login for the same identity retains the existing sync queue", async () => {
  const app = fresh();
  const queue = {
    stop() {
      throw new Error("must not replace queue during refresh");
    },
  };
  app.globalData.queue = queue;
  responder = (o) =>
    o.success({
      statusCode: 200,
      data: { code: 0, data: { token: "new-token", me: { openid: "user" } } },
    });
  await app.login("mom");
  assert.equal(app.globalData.queue, queue);
  assert.equal(app.globalData.token, "new-token");
});
test("network listener uses the currently logged-in account after logout", async () => {
  const app = fresh();
  responder = (o) =>
    o.success({ statusCode: 200, data: { code: 0, data: { demo: true } } });
  app.onLaunch();
  await app.ready;
  app.logout();
  let writes = 0,
    pulls = 0;
  app.globalData.familyId = "second-family";
  app.globalData.boot = { canWrite: true };
  app.globalData.queue = {
    flush: async () => writes++,
    pull: async (f) => {
      assert.equal(f, "second-family");
      pulls++;
    },
  };
  network({ isConnected: true });
  await new Promise((r) => setImmediate(r));
  assert.equal(writes, 1);
  assert.equal(pulls, 1);
});
test("old queue cannot transmit records under a new account", async () => {
  const app = fresh();
  app.initQueue();
  const queue = app.globalData.queue;
  queue.put({
    id: "local",
    familyId: "family",
    babyId: "baby",
    type: "other",
    params: { text: "draft" },
    occurredAt: Date.now(),
  });
  app.globalData.openid = "another-user";
  await assert.rejects(queue.flush(), /登录身份已变化/);
  queue.stop();
});

test("offline after midnight clears yesterday checklist while retaining record access", async () => {
  const app = fresh();
  disk.set("fh_boot_user", {
    ...boot,
    date: "2020-01-01",
    today: { baby: { planItems: [{ title: "Yesterday" }] } },
  });
  responder = (o) => o.fail();
  const out = await app.load();
  assert.equal(out.date, require("../miniprogram/utils/data").today());
  assert.equal(out.canWrite, true);
  assert.equal(out.today.baby.planItems.length, 0);
});

test("page clears previously rendered private data after access is revoked", async () => {
  const app = fresh();
  app.load = async () => {
    throw Object.assign(new Error("无权限"), { status: 403 });
  };
  wx.stopPullDownRefresh = () => {};
  const page = {
    data: { boot, items: [{ id: "private" }], canWrite: true },
    setData(p) {
      Object.assign(this.data, p);
    },
  };
  await require("../miniprogram/utils/page").load(page);
  assert.equal(page.data.boot, null);
  assert.deepEqual(page.data.items, []);
  assert.equal(page.data.canWrite, false);
});

test("logout during login cannot restore the cancelled login session", async () => {
  const app = fresh();
  let respond;
  responder = (o) => (respond = o);
  const login = app.login("mom");
  await new Promise((r) => setImmediate(r));
  app.logout();
  respond.success({ statusCode: 200, data: { code: 0, data: { token: "late-token", me: { openid: "user" } } } });
  await assert.rejects(login, /登录身份已变化|登录已取消/);
  assert.equal(app.globalData.token, "");
  assert.equal(app.globalData.queue, null);
  assert.equal(disk.has("fh_token"), false);
});
