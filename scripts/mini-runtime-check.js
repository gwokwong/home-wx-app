// 在 Node 中使用 wx 的网络 / 存储适配器加载原生 App 与 Page，验证真实接口契约。
// 不替代微信渲染器与真机测试；不模拟页面响应数据。
const path = require("node:path"),
  assert = require("node:assert/strict");
const base = process.env.FH_CHECK_BASE || "http://127.0.0.1:18080";
const disk = new Map();
let app, lastPage;
const pending = new Set();
function track(p) {
  pending.add(p);
  p.finally(() => pending.delete(p));
  return p;
}
global.wx = {
  getStorageSync: (k) => disk.get(k),
  setStorageSync: (k, v) => disk.set(k, JSON.parse(JSON.stringify(v))),
  removeStorageSync: (k) => disk.delete(k),
  request: (o) => {
    const u = new URL(base + new URL(o.url).pathname);
    if (o.method === "GET")
      for (const [k, v] of Object.entries(o.data || {}))
        u.searchParams.set(k, v);
    track(
      fetch(u, {
        method: o.method,
        headers: o.header,
        body: o.method === "GET" ? undefined : JSON.stringify(o.data),
      })
        .then(async (res) =>
          o.success({ statusCode: res.status, data: await res.json() }),
        )
        .catch(() => o.fail()),
    );
  },
  onNetworkStatusChange: () => {},
  stopPullDownRefresh: () => {},
  showToast: () => {},
  reLaunch: () => {},
  switchTab: () => {},
  navigateTo: () => {},
  setNavigationBarTitle: () => {},
};
global.getApp = () => app;
global.App = (definition) => (app = definition);
global.Page = (definition) => (lastPage = definition);
function instance(definition) {
  const p = {
    ...definition,
    data: JSON.parse(JSON.stringify(definition.data || {})),
  };
  p.setData = (patch) => {
    for (const [key, value] of Object.entries(patch)) {
      const parts = key.split(".");
      let obj = p.data;
      for (const part of parts.slice(0, -1))
        obj = obj[part] || (obj[part] = {});
      obj[parts.at(-1)] = value;
    }
  };
  return p;
}
async function run() {
  for (let attempt = 0; attempt < 20; attempt++) {
    try {
      if ((await fetch(base + "/healthz")).ok) break;
    } catch {}
    await new Promise((r) => setTimeout(r, 250));
  }
  require("../miniprogram/app");
  app.onLaunch();
  await app.ready;
  assert(
    app.globalData.config.demo,
    "原生契约检查仅运行在显式开启的本地演示服务",
  );
  await app.login("mom");
  const boot = await app.load();
  assert(boot && boot.babies.length, "先在本地演示界面初始化妈妈家庭");
  for (const name of [
    "home",
    "timeline",
    "handover",
    "plans",
    "classes",
    "family",
    "profile",
  ]) {
    require("../miniprogram/pages/" + name + "/index");
    const p = instance(lastPage);
    await p.refresh();
    assert(!p.data.error, name + ": " + p.data.error);
    assert(p.data.boot?.family?.id, name + "缺少家庭数据");
    console.log("原生页面接口契约通过：" + name);
  }
  require("../miniprogram/pages/editor/index");
  const p = instance(lastPage);
  await p.onLoad({ kind: "plan" });
  assert(p.data.form.startDate);
  assert(p.data.assignees.length);
  console.log("原生编辑页初始化通过");
  app.globalData.queue.stop();
}
run().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
