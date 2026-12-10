const { load } = require("../../utils/page");
const { request, scope, toast } = require("../../utils/api");
const { today, recordView, theme } = require("../../utils/data");
Page({
  data: {
    theme: theme(),
    date: today(),
    today: today(),
    items: [],
    showRecord: false,
    filter: "all",
    types: [
      { key: "all", name: "全部" },
      ...require("../../utils/data").recordTypes,
    ],
    page: 1,
  },
  onShow() {
    this.refresh();
  },
  onPullDownRefresh() {
    this.refresh();
  },
  async refresh() {
    const boot = await load(this);
    if (!boot) return;
    if (!boot.canWrite) {
      this.setData({ items: [] });
      return;
    }
    this.setData({ page: 1 });
    try {
      const g = getApp().globalData;
      await g.queue.flush();
      await g.queue.pull(g.familyId);
    } catch (err) {
      toast(err.message);
    }
    this.draw();
  },
  draw() {
    const g = getApp().globalData;
    const items = g.queue
      .list(g.familyId, g.babyId, this.data.date)
      .filter((r) => this.data.filter === "all" || r.type === this.data.filter)
      .map(recordView);
    this.setData({ items });
  },
  dateChange(e) {
    this.setData({ date: e.detail.value });
    this.draw();
  },
  filter(e) {
    this.setData({ filter: e.currentTarget.dataset.type });
    this.draw();
  },
  openRecord() {
    this.setData({ record: null, showRecord: true });
  },
  closeRecord() {
    this.setData({ showRecord: false });
  },
  async saved() {
    await this.refresh();
  },
  more() {
    this.draw();
  },
  async manage(e) {
    const r = this.data.items.find((x) => x.id === e.currentTarget.dataset.id);
    const g = getApp().globalData;
    const canEdit = this.data.isAdmin || r.createdBy === g.openid;
    const opts = canEdit
      ? ["编辑记录", "删除记录", "查看修改留痕"]
      : ["查看修改留痕"];
    wx.showActionSheet({
      itemList: opts,
      success: async (out) => {
        const action = opts[out.tapIndex];
        if (action === "编辑记录") {
          this.setData({ record: r, showRecord: true });
          return;
        }
        if (action === "删除记录") {
          wx.showModal({
            title: "删除记录？",
            content: "删除状态将同步给家庭成员。",
            success: async (m) => {
              if (!m.confirm) return;
              try {
                g.queue.put({ ...r, isDeleted: true });
                this.draw();
                await g.queue.flush();
                toast("已删除");
              } catch (err) {
                toast(err.message);
              }
            },
          });
          return;
        }
        try {
          const out = await request(
            "/records/" + r.id + "/revisions",
            "GET",
            scope(),
          );
          wx.showModal({
            title: "最近修改留痕",
            content: out.items.length
              ? out.items
                  .map(
                    (x) =>
                      `${x.changedByName || "家人"}\n${JSON.stringify(x.diff)}`,
                  )
                  .join("\n\n")
              : "这条记录还没有修改",
            showCancel: false,
          });
        } catch (err) {
          toast(err.message);
        }
      },
    });
  },
});
