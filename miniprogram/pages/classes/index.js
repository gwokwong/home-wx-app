const { load } = require("../../utils/page");
const { request, scope, toast } = require("../../utils/api");
const { weekdays, statusNames, theme } = require("../../utils/data");
Page({
  data: { theme: theme(), items: [], sessions: [], tab: "classes", weekdays },
  onShow() {
    this.refresh();
  },
  onPullDownRefresh() {
    this.refresh();
  },
  async refresh() {
    if (!(await load(this))) return;
    if (!this.data.canWrite) return;
    try {
      const [c, s] = await Promise.all([
        request("/interest-classes", "GET", scope()),
        request("/class-sessions", "GET", scope()),
      ]);
      this.setData({
        items: c.items.map((x) => ({
          ...x,
          weekdayText: weekdays[x.weekday - 1],
          feeYuan: x.fee / 100,
        })),
        sessions: s.items.map((x) => ({
          ...x,
          statusText: statusNames[x.status],
        })),
      });
    } catch (err) {
      toast(err.message);
    }
  },
  tab(e) {
    this.setData({ tab: e.currentTarget.dataset.tab });
  },
  newClass() {
    wx.navigateTo({ url: "/pages/editor/index?kind=class" });
  },
  edit(e) {
    wx.navigateTo({
      url: "/pages/editor/index?kind=class&id=" + e.currentTarget.dataset.id,
    });
  },
  record(e) {
    wx.navigateTo({
      url: "/pages/editor/index?kind=session&id=" + e.currentTarget.dataset.id,
    });
  },
  async toggle(e) {
    const c = this.data.items.find((c) => c.id === e.currentTarget.dataset.id);
    try {
      await request("/interest-classes/" + c.id, "PUT", {
        ...scope(),
        ...c,
        enabled: !c.enabled,
      });
      this.refresh();
    } catch (err) {
      toast(err.message);
    }
  },
  remove(e) {
    wx.showModal({
      title: "删除这门课程？",
      content: "历史课时与成长记录仍会保留。",
      success: async (r) => {
        if (!r.confirm) return;
        try {
          await request(
            "/interest-classes/" + e.currentTarget.dataset.id,
            "DELETE",
            scope(),
          );
          this.refresh();
        } catch (err) {
          toast(err.message);
        }
      },
    });
  },
  preview(e) {
    wx.previewImage({
      current: e.currentTarget.dataset.url,
      urls: e.currentTarget.dataset.urls,
    });
  },
});
