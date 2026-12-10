const { load } = require("../../utils/page");
const { request, scope, subscribe, toast } = require("../../utils/api");
const { shifts, statusNames, datetime, theme } = require("../../utils/data");
Page({
  data: { theme: theme(), handovers: [], todos: [] },
  onShow() {
    this.refresh();
  },
  onPullDownRefresh() {
    this.refresh();
  },
  async refresh() {
    if (!(await load(this))) return;
    try {
      const [h, t] = await Promise.all([
        request("/handovers", "GET", scope()),
        request("/todos", "GET", scope()),
      ]);
      const labels = {
        night: "夜班",
        morning: "早班",
        noon: "中班",
        evening: "晚班",
        custom: "自定义交班",
      };
      this.setData({
        handovers: h.items.map((x) => ({
          ...x,
          shiftLabel: labels[x.shift],
          start: datetime(x.windowStart),
          end: require("../../utils/data").time(x.windowEnd),
        })),
        todos: t.items.map((x) => ({
          ...x,
          statusText: statusNames[x.status],
          due: datetime(x.dueAt),
        })),
      });
    } catch (err) {
      toast(err.message);
    }
  },
  generate() {
    subscribe("handover");
    wx.showActionSheet({
      itemList: shifts.map((s) => s.name),
      success: async (res) => {
        try {
          await request(
            "/handovers/generate",
            "POST",
            scope({ shift: shifts[res.tapIndex].key }),
          );
          toast("交班卡已生成");
          this.refresh();
        } catch (err) {
          toast(err.message);
        }
      },
    });
  },
  custom() {
    wx.navigateTo({ url: "/pages/editor/index?kind=handover" });
  },
  newTodo() {
    wx.navigateTo({ url: "/pages/editor/index?kind=todo" });
  },
  async todo(e) {
    try {
      await request(
        "/todos/" +
          e.currentTarget.dataset.id +
          "/" +
          e.currentTarget.dataset.action,
        "POST",
        scope(),
      );
      toast("待办状态已更新");
      this.refresh();
    } catch (err) {
      toast(err.message);
    }
  },
  detail(e) {
    request("/handovers/" + e.currentTarget.dataset.id, "GET", scope())
      .then(() =>
        request(
          "/events",
          "POST",
          scope({
            event: "handover_view",
            params: { handoverId: e.currentTarget.dataset.id },
          }),
        ),
      )
      .catch(() => {});
  },
});
