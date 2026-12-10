const { load } = require("../../utils/page");
const { request, scope, toast, subscribe } = require("../../utils/api");
const { theme, datetime } = require("../../utils/data");
Page({
  data: { theme: theme(), report: null },
  onShow() {
    this.refresh();
  },
  onPullDownRefresh() {
    this.refresh();
  },
  async refresh() {
    if (!(await load(this))) return;
    try {
      if (this.data.canWrite) {
        const r = await request("/report/weekly", "GET", scope());
        this.setData({
          report: r,
          rates: [
            { label: "照护计划闭环", value: Math.round(r.carePlanRate) },
            { label: "课时记录率", value: Math.round(r.sessionRate) },
            { label: "接送认领率", value: Math.round(r.pickupRate) },
            { label: "待办按时完成率", value: Math.round(r.todoRate) },
          ],
        });
      }
    } catch (err) {
      toast(err.message);
    }
  },
  export(e) {
    wx.navigateTo({
      url:
        "/pages/editor/index?kind=export&type=" + e.currentTarget.dataset.type,
    });
  },
  async enableReminders(e) {
    const kinds = e.currentTarget.dataset.kind === "family"
      ? ["handover", "join_request", "join_result"] : ["plan", "class", "todo"];
    const out = await subscribe(kinds, true);
    toast(out.accepted ? "已授权 " + out.accepted + " 项一次性提醒" : out.configured ? "未获得授权，仍可查看小程序内清单" : "提醒模板尚未配置");
  },
  theme() {
    wx.showActionSheet({
      itemList: ["跟随时间（22:00–05:00 夜间）", "日间外观", "夜间外观"],
      success: (r) => {
        wx.setStorageSync("fh_theme", ["auto", "light", "dark"][r.tapIndex]);
        this.setData({ theme: theme() });
      },
    });
  },
  large() {
    wx.setStorageSync("fh_large", !wx.getStorageSync("fh_large"));
    this.setData({ large: wx.getStorageSync("fh_large") ? "large" : "" });
  },
  legal(e) {
    wx.navigateTo({
      url: "/pages/editor/index?kind=" + e.currentTarget.dataset.kind,
    });
  },
  async webCode() {
    try {
      const out = await request("/auth/web-code", "POST", {});
      this.setData({ code: out.code });
    } catch (err) {
      toast(err.message);
    }
  },
  copyCode() {
    wx.setClipboardData({ data: this.data.code });
  },
  closeCode() {
    this.setData({ code: "" });
  },
  dissolve() {
    wx.showModal({
      title: "解散这个家庭？",
      content: "家庭进入 30 天回收站，期间可由创建者恢复。",
      success: async (r) => {
        if (!r.confirm) return;
        try {
          await request(
            "/families/" + getApp().globalData.familyId,
            "DELETE",
            scope(),
          );
          getApp().globalData.familyId = "";
          wx.reLaunch({ url: "/pages/setup/index" });
        } catch (err) {
          toast(err.message);
        }
      },
    });
  },
  leave() {
    wx.showModal({
      title: "退出家庭？",
      content: "退出后将无法查看此家庭，已有记录仍为家庭保留。",
      success: async (r) => {
        if (!r.confirm) return;
        try {
          await request(
            "/families/" + getApp().globalData.familyId + "/leave",
            "POST",
            scope(),
          );
          getApp().globalData.familyId = "";
          wx.reLaunch({ url: "/pages/setup/index" });
        } catch (err) {
          toast(err.message);
        }
      },
    });
  },
  async trash() {
    try {
      const t = await request("/privacy/trash");
      const r = await request("/privacy/receipts");
      this.setData({
        trash: t.families.map((f) => ({ ...f, at: datetime(f.dissolveAt) })),
        receipts: r.items.map((r) => ({ ...r, at: datetime(r.deletedAt) })),
        showTrash: true,
      });
    } catch (err) {
      toast(err.message);
    }
  },
  closeTrash() {
    this.setData({ showTrash: false });
  },
  async restore(e) {
    try {
      await request(
        "/families/" + e.currentTarget.dataset.id + "/restore",
        "POST",
        {},
      );
      getApp().globalData.familyId = e.currentTarget.dataset.id;
      this.setData({ showTrash: false });
      this.refresh();
    } catch (err) {
      toast(err.message);
    }
  },
  logout() {
    getApp().logout();
  },
});
