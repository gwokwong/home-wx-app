const { load } = require("../../utils/page");
const { request, scope, toast, subscribe } = require("../../utils/api");
const { planView, today, theme } = require("../../utils/data");
Page({
  data: {
    theme: theme(),
    items: [],
    tab: "plans",
    logs: [],
    date: today(),
    today: today(),
  },
  onShow() {
    this.refresh();
  },
  onPullDownRefresh() {
    this.refresh();
  },
  async refresh() {
    if (!(await load(this))) return;
    try {
      if (!this.data.canWrite) return;
      const out = await request("/care-plans", "GET", scope());
      this.setData({
        items: out.items.map((p) => ({
          ...p,
          repeatText:
            p.repeatRule.type === "daily"
              ? "每天"
              : p.repeatRule.type === "interval"
                ? `每隔 ${p.repeatRule.every} 天`
                : "每周 " +
                  p.repeatRule.days
                    .map((d) => "一二三四五六日"[d - 1])
                    .join("、"),
        })),
      });
      if (this.data.tab === "history") await this.getLogs();
    } catch (err) {
      toast(err.message);
    }
  },
  newPlan() {
    wx.navigateTo({ url: "/pages/editor/index?kind=plan" });
  },
  edit(e) {
    wx.navigateTo({
      url: "/pages/editor/index?kind=plan&id=" + e.currentTarget.dataset.id,
    });
  },
  async toggle(e) {
    const p = this.data.items.find((p) => p.id === e.currentTarget.dataset.id);
    try {
      await request("/care-plans/" + p.id, "PUT", {
        ...scope(),
        ...p,
        enabled: !p.enabled,
      });
      toast(p.enabled ? "计划已暂停" : "计划已恢复");
      this.refresh();
    } catch (err) {
      toast(err.message);
    }
  },
  remove(e) {
    const id = e.currentTarget.dataset.id;
    wx.showModal({
      title: "删除这个计划？",
      content: "历史完成记录仍会保留。",
      success: async (r) => {
        if (!r.confirm) return;
        try {
          await request("/care-plans/" + id, "DELETE", scope());
          this.refresh();
        } catch (err) {
          toast(err.message);
        }
      },
    });
  },
  tab(e) {
    this.setData({ tab: e.currentTarget.dataset.tab });
    if (this.data.tab === "history") this.getLogs();
  },
  async getLogs() {
    try {
      const out = await request(
        "/care-plan-logs/today",
        "GET",
        scope({ date: this.data.date }),
      );
      this.setData({ logs: out.items.map(planView) });
    } catch (err) {
      toast(err.message);
    }
  },
  dateChange(e) {
    this.setData({ date: e.detail.value });
    this.getLogs();
  },
  async complete(e) {
    subscribe("plan");
    try {
      await request(
        "/care-plan-logs/" +
          e.currentTarget.dataset.id +
          "/" +
          e.currentTarget.dataset.action,
        "POST",
        scope(),
      );
      toast("执行情况已记录");
      this.getLogs();
    } catch (err) {
      toast(err.message);
    }
  },
});
