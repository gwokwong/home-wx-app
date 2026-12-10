const { load, complete } = require("../../utils/page");
const { request, scope, subscribe, toast } = require("../../utils/api");
const { theme } = require("../../utils/data");
Page({
  data: {
    theme: theme(),
    day: { planItems: [], sessions: [], todos: [], summary: {}, planStats: {} },
    showRecord: false,
    error: "",
    undoId: "",
  },
  onShow() {
    this.refresh();
  },
  onPullDownRefresh() {
    this.refresh();
  },
  async refresh() {
    const boot = await load(this);
    if (boot) {
      this.setData({
        sleepHours: ((this.data.day.summary.sleepMinutes || 0) / 60).toFixed(1),
        progress: Math.round(this.data.day.planStats.rate || 0),
        babyIndex: boot.babies.findIndex(
          (b) => b.id === getApp().globalData.babyId,
        ),
      });
    }
  },
  babyChange(e) {
    const g = getApp().globalData;
    g.babyId = this.data.boot.babies[Number(e.detail.value)].id;
    this.refresh();
  },
  openRecord() {
    this.setData({ showRecord: true });
  },
  closeRecord() {
    this.setData({ showRecord: false });
  },
  saved(e) {
    const r = e.detail.record;
    if (r) {
      this.setData({ undoId: r.id });
      clearTimeout(this.undoTimer);
      this.undoTimer = setTimeout(() => this.setData({ undoId: "" }), 5000);
    }
    this.refresh();
  },
  undo() {
    getApp().globalData.queue.undo(this.data.undoId);
    this.setData({ undoId: "" });
    toast("已撤销");
    this.refresh();
  },
  done(e) {
    subscribe("plan");
    complete(this, e.currentTarget.dataset.id);
  },
  skip(e) {
    complete(this, e.currentTarget.dataset.id, true);
  },
  plans() {
    wx.navigateTo({ url: "/pages/plans/index" });
  },
  classes() {
    wx.navigateTo({ url: "/pages/classes/index" });
  },
  async pickup(e) {
    const { id, type } = e.currentTarget.dataset;
    const s = this.data.day.sessions.find((s) => s.sessionId === id);
    const who = type === "send" ? s.senderOpenid : s.pickerOpenid;
    if (who && who !== getApp().globalData.openid) {
      toast("已有家人认领，请先和对方确认");
      return;
    }
    try {
      await request(
        "/class-sessions/" + id + "/pickup",
        "POST",
        scope({ type, cancel: !!who }),
      );
      toast(who ? "已取消认领" : "接送责任已认领");
      this.refresh();
    } catch (err) {
      toast(err.message);
    }
  },
  session(e) {
    wx.navigateTo({
      url: "/pages/editor/index?kind=session&id=" + e.currentTarget.dataset.id,
    });
  },
  async todoDone(e) {
    try {
      await request(
        "/todos/" + e.currentTarget.dataset.id + "/complete",
        "POST",
        scope(),
      );
      this.refresh();
    } catch (err) {
      toast(err.message);
    }
  },
  handover() {
    wx.switchTab({ url: "/pages/handover/index" });
  },
});
