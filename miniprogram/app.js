const { request } = require("./utils/api");
const { uuid } = require("./utils/data");
const { createQueue } = require("./utils/queue");
App({
  globalData: {
    token: "",
    openid: "",
    familyId: "",
    babyId: "",
    boot: null,
    config: {},
    queue: null,
  },
  onLaunch() {
    const g = this.globalData;
    g.token = wx.getStorageSync("fh_token") || "";
    g.familyId = wx.getStorageSync("fh_family") || "";
    g.babyId = wx.getStorageSync("fh_baby") || "";
    g.openid = wx.getStorageSync("fh_openid") || "";
    if (g.openid) this.initQueue();
    this.ready = Promise.resolve()
      .then(() => request("/config"))
      .then((c) => {
        g.config = c;
        wx.setStorageSync("fh_config", c);
      })
      .catch(() => {
        g.config = wx.getStorageSync("fh_config") || {};
      });
    wx.onNetworkStatusChange((res) => {
      const current = this.globalData;
      if (
        res.isConnected &&
        current.queue &&
        current.familyId &&
        current.boot?.canWrite
      )
        current.queue
          .flush()
          .then(() => current.queue.pull(current.familyId))
          .catch(() => {});
    });
  },
  async login(demoUser) {
    if (this.logging) return this.logging;
    const session = this.globalData;
    this.logging = (async () => {
      await this.ready;
      let code;
      if (this.globalData.config.demo) {
        const user = demoUser || wx.getStorageSync("fh_demo_user") || "mom";
        wx.setStorageSync("fh_demo_user", user);
        code = "dev:" + user;
      } else {
        code = await new Promise((resolve, reject) =>
          wx.login({
            success: (r) =>
              r.code ? resolve(r.code) : reject(new Error("微信登录失败")),
            fail: reject,
          }),
        );
      }
      const out = await request("/auth/login", "POST", { code }, false);
      if (this.globalData !== session)
        throw Object.assign(new Error("登录已取消，请重新操作"), { status: 401 });
      const g = this.globalData;
      const identityChanged = g.openid !== out.me.openid;
      g.token = out.token;
      g.openid = out.me.openid;
      wx.setStorageSync("fh_token", g.token);
      wx.setStorageSync("fh_openid", g.openid);
      if (identityChanged || !g.queue) this.initQueue();
      return out;
    })();
    try {
      return await this.logging;
    } finally {
      this.logging = null;
    }
  },
  initQueue() {
    const g = this.globalData;
    if (g.queue) g.queue.stop();
    const key = "fh_records_" + g.openid;
    const owner = g.openid;
    const queue = createQueue({
      storage: {
        get: () => wx.getStorageSync(key) || null,
        set: (v) => wx.setStorageSync(key, v),
      },
      transport: (...args) => {
        if (this.globalData.openid !== owner || this.globalData.queue !== queue)
          return Promise.reject(new Error("登录身份已变化，请重新同步"));
        return request(...args);
      },
      uuid,
    });
    g.queue = queue;
  },
  async load() {
    await this.ready;
    const g = this.globalData;
    if (!g.token) {
      wx.reLaunch({ url: "/pages/setup/index" });
      return null;
    }
    let families;
    try {
      families = await request("/me");
    } catch (err) {
      const cached = this.offlineBoot(err);
      if (cached) return cached;
      throw err;
    }
    if (!families.families.some((f) => f.id === g.familyId))
      g.familyId = families.families[0]?.id || "";
    if (!g.familyId) {
      g.pending = families.pending;
      wx.reLaunch({ url: "/pages/setup/index" });
      return null;
    }
    try {
      g.boot = await request("/bootstrap", "GET", { familyId: g.familyId });
      wx.setStorageSync("fh_boot_" + g.openid, g.boot);
    } catch (err) {
      if (!this.offlineBoot(err)) {
        if ([401, 403, 404].includes(err.status)) {
          wx.removeStorageSync("fh_boot_" + g.openid);
          g.boot = null;
        }
        throw err;
      }
    }
    if (!g.boot.babies.some((b) => b.id === g.babyId))
      g.babyId = g.boot.babies[0]?.id || "";
    wx.setStorageSync("fh_family", g.familyId);
    wx.setStorageSync("fh_baby", g.babyId);
    if (!g.babyId) {
      wx.reLaunch({ url: "/pages/setup/index?baby=1" });
      return null;
    }
    if (g.boot.canWrite) g.queue.flush().catch(() => {});
    return g.boot;
  },
  offlineBoot(err) {
    const g = this.globalData;
    if (err.status) return null;
    const cached = wx.getStorageSync("fh_boot_" + g.openid);
    if (!cached || cached.family.id !== g.familyId) return null;
    const date = require("./utils/data").today();
    let boot = cached;
    if (cached.date !== date) {
      const today = {};
      for (const baby of cached.babies)
        today[baby.id] = {
          planItems: [],
          planStats: { total: 0, done: 0, skipped: 0, rate: 0 },
          sessions: [],
          feeReminders: [],
          todos: [],
          summary: {},
        };
      boot = { ...cached, date, today };
    }
    g.boot = boot;
    if (!boot.babies.some((b) => b.id === g.babyId))
      g.babyId = boot.babies[0]?.id || "";
    return boot;
  },
  logout() {
    this.globalData.queue?.stop();
    this.globalData = {
      token: "",
      openid: "",
      familyId: "",
      babyId: "",
      boot: null,
      config: this.globalData.config,
      queue: null,
    };
    ["fh_token", "fh_openid", "fh_family", "fh_baby"].forEach((k) =>
      wx.removeStorageSync(k),
    );
    wx.reLaunch({ url: "/pages/setup/index" });
  },
});
