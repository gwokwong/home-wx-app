const { request, scope, subscribe, upload, toast } = require("../../utils/api");
const { today, time, weekdays, theme, uuid } = require("../../utils/data");
const { load } = require("../../utils/page");
const titles = {
  plan: "照护计划",
  class: "课程安排",
  session: "记录课时",
  todo: "指派待办",
  baby: "宝宝档案",
  handover: "自定义交班",
  export: "家庭档案",
  privacy: "隐私政策",
  terms: "用户协议",
};
Page({
  data: {
    theme: theme(),
    kind: "plan",
    id: "",
    form: {},
    weekdays,
    days: [],
    repeatLabels: ["每天", "每周指定星期", "每隔 N 天"],
    repeatKeys: ["daily", "weekly", "interval"],
    repeatIndex: 0,
    assignees: [],
    assigneeIndex: 0,
    weekdayIndex: 0,
    statusLabels: ["已上课", "请假", "缺勤"],
    statusIndex: 0,
    feeLabels: ["尚未填写", "每月", "每学期", "一次性"],
    feeIndex: 0,
    images: [],
    consent: false,
    busy: false,
    today: today(),
    error: "",
  },
  async onLoad(options) {
    this.options = options;
    const kind = options.kind || "plan";
    this.setData({
      kind,
      id: options.id || "",
      title: titles[kind] || "编辑",
      theme: theme(),
    });
    wx.setNavigationBarTitle({ title: titles[kind] || "共育" });
    if (kind === "privacy" || kind === "terms") {
      this.setData({ legal: kind === "privacy" ? privacy : terms });
      return;
    }
    if (!(await load(this))) return;
    const g = getApp().globalData;
    const people = [
      { openid: "", nickname: "家人协作" },
      ...g.boot.members.filter((m) => m.role !== "viewer"),
    ];
    this.setData({ assignees: people });
    let form = {
      startDate: today(),
      timeOfDay: "09:00",
      repeatRule: { type: "daily" },
      every: 2,
      anchorDate: today(),
      startTime: "10:00",
      endTime: "11:00",
      weekday: 1,
      dueDate: today(),
      dueTime: time(Date.now() + 3600000),
      windowStartDate: today(),
      windowStartTime: "00:00",
      windowEndDate: today(),
      windowEndTime: time(),
    };
    try {
      if (kind === "plan" && options.id) {
        const out = await request("/care-plans", "GET", scope());
        const p = out.items.find((x) => x.id === options.id);
        if (!p) throw new Error("计划不存在");
        form = {
          ...p,
          every: p.repeatRule.every || 2,
          anchorDate: p.repeatRule.anchorDate || p.startDate,
        };
        this.setData({
          repeatIndex: this.data.repeatKeys.indexOf(p.repeatRule.type),
          assigneeIndex: Math.max(
            people.findIndex((x) => x.openid === p.assigneeOpenid),
            0,
          ),
          days: p.repeatRule.days || [],
        });
      }
      if (kind === "class" && options.id) {
        const out = await request("/interest-classes", "GET", scope());
        const c = out.items.find((x) => x.id === options.id);
        if (!c) throw new Error("课程不存在");
        form = { ...c, feeYuan: (c.fee || 0) / 100 };
        this.setData({
          weekdayIndex: c.weekday - 1,
          feeIndex: Math.max(
            ["", "month", "term", "once"].indexOf(c.feeCycle || ""),
            0,
          ),
        });
      }
      if (kind === "session") {
        const out = await request("/class-sessions", "GET", scope());
        let s = out.items.find((x) => x.sessionId === options.id);
        if (!s)
          s = g.boot.today[g.babyId].sessions.find(
            (x) => x.sessionId === options.id,
          );
        if (!s) throw new Error("课时不存在");
        form = { ...s };
        this.setData({
          statusIndex: Math.max(
            ["attended", "leave", "absent"].indexOf(s.status),
            0,
          ),
          images: s.workImageUrls || [],
        });
      }
      if (kind === "baby" && options.id)
        form = { ...g.boot.babies.find((b) => b.id === options.id) };
      if (kind === "export") {
        const doc = await request(
          "/export/build",
          "POST",
          scope({ type: options.type || "medical" }),
        );
        this.setData({ doc });
        return;
      }
      this.setData({
        form,
        daysView: [1, 2, 3, 4, 5, 6, 7].map((n) => ({
          n,
          label: weekdays[n - 1],
          checked: this.data.days.includes(n),
        })),
      });
    } catch (err) {
      this.setData({ error: err.message });
    }
  },
  input(e) {
    this.setData({ ["form." + e.currentTarget.dataset.field]: e.detail.value });
  },
  picker(e) {
    this.setData({ [e.currentTarget.dataset.field]: Number(e.detail.value) });
  },
  dayChange(e) {
    const days = e.detail.value.map(Number);
    this.setData({
      days,
      daysView: this.data.daysView.map((x) => ({
        ...x,
        checked: days.includes(x.n),
      })),
    });
  },
  consent(e) {
    this.setData({ consent: e.detail.value.length > 0 });
  },
  async image() {
    try {
      const result = await new Promise((resolve, reject) =>
        wx.chooseMedia({
          count: 9 - this.data.images.length,
          mediaType: ["image"],
          sizeType: ["compressed"],
          success: resolve,
          fail: reject,
        }),
      );
      const images = [...this.data.images];
      this.setData({ busy: true });
      for (const file of result.tempFiles) {
        if (file.size > 5 * 1024 * 1024) throw new Error("单张图片需小于 5 MB");
        const out = await upload(file.tempFilePath);
        images.push(out.url);
      }
      this.setData({ images });
    } catch (err) {
      toast(err.message || "图片选择已取消");
    } finally {
      this.setData({ busy: false });
    }
  },
  removeImage(e) {
    this.setData({
      images: this.data.images.filter(
        (_, i) => i !== Number(e.currentTarget.dataset.index),
      ),
    });
  },
  async save() {
    if (this.data.kind === "session") subscribe("class");
    if (this.data.kind === "handover") subscribe("handover");
    if (this.data.busy) return;
    this.setData({ busy: true, error: "" });
    try {
      const d = this.data,
        f = d.form,
        g = getApp().globalData;
      let path = "",
        method = "POST",
        data = scope();
      if (d.kind === "plan") {
        if (!f.title?.trim()) throw new Error("请填写提醒事项");
        const rule = { type: d.repeatKeys[d.repeatIndex] };
        if (rule.type === "weekly") {
          if (!d.days.length) throw new Error("请选择重复星期");
          rule.days = d.days;
        }
        if (rule.type === "interval") {
          rule.every = Number(f.every);
          rule.anchorDate = f.anchorDate;
        }
        data = {
          ...data,
          ...f,
          repeatRule: rule,
          assigneeOpenid: d.assignees[d.assigneeIndex].openid,
        };
        path = "/care-plans" + (d.id ? "/" + d.id : "");
        method = d.id ? "PUT" : "POST";
      }
      if (d.kind === "class") {
        if (!f.name?.trim()) throw new Error("请填写课程名称");
        data = {
          ...data,
          ...f,
          weekday: d.weekdayIndex + 1,
          fee: Math.round(Number(f.feeYuan || 0) * 100),
          feeCycle: ["", "month", "term", "once"][d.feeIndex],
        };
        path = "/interest-classes" + (d.id ? "/" + d.id : "");
        method = d.id ? "PUT" : "POST";
      }
      if (d.kind === "session") {
        path = "/class-sessions/" + d.id + "/record";
        data = {
          ...data,
          status: ["attended", "leave", "absent"][d.statusIndex],
          note: f.note || "",
          workImageUrls: d.images,
        };
      }
      if (d.kind === "todo") {
        if (!f.content?.trim()) throw new Error("请填写要交代的事");
        if (!d.assignees[d.assigneeIndex].openid)
          throw new Error("请选择具体责任人");
        path = "/todos/assign";
        data = {
          ...data,
          ...f,
          assigneeOpenid: d.assignees[d.assigneeIndex].openid,
          dueAt: new Date(f.dueDate + "T" + f.dueTime + ":00+08:00").getTime(),
        };
      }
      if (d.kind === "baby") {
        if (!d.consent) throw new Error("请确认宝宝信息授权");
        path = "/babies" + (d.id ? "/" + d.id : "");
        method = d.id ? "PUT" : "POST";
        data = { ...data, ...f, consent: true };
      }
      if (d.kind === "handover") {
        path = "/handovers/generate";
        data = {
          ...data,
          shift: "custom",
          windowStart: new Date(
            f.windowStartDate + "T" + f.windowStartTime + ":00+08:00",
          ).getTime(),
          windowEnd: new Date(
            f.windowEndDate + "T" + f.windowEndTime + ":00+08:00",
          ).getTime(),
        };
      }
      await request(path, method, data);
      toast("已保存");
      wx.navigateBack();
    } catch (err) {
      this.setData({ error: err.message });
    } finally {
      this.setData({ busy: false });
    }
  },
  copyExport() {
    wx.setClipboardData({ data: this.data.doc.plain });
  },
  saveCSV() {
    const fs = wx.getFileSystemManager(),
      filePath = wx.env.USER_DATA_PATH + "/family-" + Date.now() + ".csv";
    fs.writeFile({
      filePath,
      data: this.data.doc.csv,
      encoding: "utf8",
      success: () => {
        if (wx.shareFileMessage)
          wx.shareFileMessage({
            filePath,
            fileName: "家庭照护档案.csv",
            fail: () => toast("可返回并复制档案内容"),
          });
        else toast("文件已保存到小程序目录");
      },
      fail: () => toast("文件保存失败"),
    });
  },
  close() {
    wx.navigateBack();
  },
});
const privacy =
  "我们仅为家庭照护协作处理你主动填写的信息：微信身份标识、家庭成员称呼、宝宝称呼和生日、照护记录、计划、课程及作品图。\n\n信息仅对经审批加入的家庭成员开放。只读成员仅查看今日安排与摘要。宝宝资料与作品图由你主动确认填写，不默认授权。\n\n为完成登录、文本及图片内容检查、一次性订阅消息，会向微信平台提交对应的必要信息。我们不出售家庭数据，不提供公开社区。若配置微信流量主广告位，时间轴和我的页面会展示微信官方 Banner 广告，由微信按其广告规则处理必要信息。本服务不把宝宝资料、家庭记录或联系人作为广告定向参数提交。\n\n家庭解散后进入 30 天回收站，由创建者恢复；期满自动清理并提供回执。成员可主动退出家庭。\n\n部署者上线前须填写实际服务主体、联系方式、服务器所在地、第三方能力清单及留存政策。本版本为本地开发版本。";
const terms =
  "共育提供家庭自行填写的照护记录、计划、交班摘要、课程日程与接送协作。请确认你有权为宝宝建立档案并邀请家人。\n\n所有照护事项、课程信息与课堂描述由家庭自己填写，系统只整理时间和执行记录。不提供诊疗、用药指导、课程购买、机构排名或能力评分。\n\n一次性订阅提醒取决于用户授权与额度，不保证送达，请以主动查看今日清单为主。\n\n请妥善保管宝宝码，及时审批并撤销成员访问权限。家庭创建者可解散家庭，在 30 天内恢复。\n\n本版本用于开发与验证，上线前由实际运营者完善服务主体与联系信息。";
