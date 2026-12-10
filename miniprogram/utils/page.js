const { toast, request, scope } = require("./api");
const { theme, planView, statusNames } = require("./data");
async function load(page) {
  try {
    const boot = await getApp().load();
    if (!boot) return null;
    const g = getApp().globalData;
    const baby = boot.babies.find((b) => b.id === g.babyId);
    page.setData({
      theme: theme(),
      large: wx.getStorageSync("fh_large") ? "large" : "",
      boot,
      adUnits: getApp().globalData.config.adUnits || {},
      baby,
      canWrite: boot.canWrite,
      isAdmin: boot.family.role === "admin",
      day: {
        ...boot.today[baby.id],
        planItems: boot.today[baby.id].planItems.map(planView),
      },
      error: "",
    });
    return boot;
  } catch (err) {
    const reset = [401, 403, 404].includes(err.status)
      ? {
          boot: null,
          baby: null,
          canWrite: false,
          isAdmin: false,
          items: [],
          sessions: [],
          todos: [],
          handovers: [],
          members: [],
          pending: [],
          logs: [],
          report: null,
          day: {
            planItems: [],
            sessions: [],
            todos: [],
            feeReminders: [],
            summary: {},
            planStats: {},
          },
        }
      : {};
    page.setData({ ...reset, error: err.message, theme: theme() });
    return null;
  } finally {
    wx.stopPullDownRefresh();
  }
}
async function complete(page, id, skip = false) {
  try {
    await request(
      "/care-plan-logs/" + id + "/" + (skip ? "skip" : "complete"),
      "POST",
      scope(),
    );
    toast(skip ? "已记录跳过" : "这件小事，完成了");
    await load(page);
  } catch (err) {
    toast(err.message);
  }
}
function navigate(url) {
  wx.navigateTo({ url });
}
module.exports = { load, complete, navigate, statusNames };
