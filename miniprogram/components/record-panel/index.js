const { recordTypes, today, time, uuid } = require("../../utils/data");
const { request, scope, subscribe, toast } = require("../../utils/api");
Component({
  properties: { visible: Boolean, record: { type: Object, value: null } },
  observers: {
    visible(v) {
      if (v) {
        const r = this.data.record;
        const p = r?.params || {};
        this.setData({
          types: recordTypes,
          type: r?.type || "feeding",
          method: p.method || "bottle",
          amount: p.amount || 120,
          duration: p.duration
            ? r?.type === "sleep"
              ? p.duration / 60
              : p.duration
            : 15,
          side: p.side || "L",
          kind: p.kind || "wet",
          value: p.value || "",
          name: p.name || "",
          text: p.text || p.reaction || "",
          awakeCount: p.awakeCount || 0,
          date: r ? require("../../utils/data").todayOf(r.occurredAt) : today(),
          today: today(),
          at: time(r?.occurredAt),
          saving: false,
          sleepTimer: wx.getStorageSync(this.timerKey()) || 0,
          sleepStart: p.start || 0,
          sleepEnd: p.end || 0,
        });
      }
    },
  },
  data: {
    types: recordTypes,
    type: "feeding",
    method: "bottle",
    side: "L",
    kind: "wet",
    date: today(),
    at: time(),
    today: today(),
  },
  methods: {
    timerKey() {
      const g = getApp().globalData;
      return "fh_sleep_" + g.familyId + "_" + g.babyId;
    },
    toggleSleep() {
      const start = this.data.sleepTimer;
      if (!start) {
        const at = Date.now();
        wx.setStorageSync(this.timerKey(), at);
        this.setData({ sleepTimer: at });
        toast("已开始睡眠计时，可以关闭面板");
      } else {
        const end = Date.now();
        if (end - start > 86400000) {
          toast("计时超过 24 小时，请先取消并补记");
          return;
        }
        this.setData({
          sleepTimer: 0,
          sleepStart: start,
          sleepEnd: end,
          date: require("../../utils/data").todayOf(end),
          at: time(end),
          duration: Math.max(1, Math.round((end - start) / 60000)),
        });
        wx.removeStorageSync(this.timerKey());
        toast("计时已结束，请确认并保存记录");
      }
    },
    cancelSleep() {
      wx.removeStorageSync(this.timerKey());
      this.setData({ sleepTimer: 0, sleepStart: 0, sleepEnd: 0 });
      toast("已取消本次计时");
    },
    noop() {},
    close() {
      this.triggerEvent("close");
    },
    typeTap(e) {
      if (this.data.record) return;
      this.setData({ type: e.currentTarget.dataset.type });
    },
    choice(e) {
      this.setData({
        [e.currentTarget.dataset.field]: e.currentTarget.dataset.value,
      });
    },
    input(e) {
      const field = e.currentTarget.dataset.field;
      const resetSleep = ["date", "at", "duration"].includes(field)
        ? { sleepStart: 0, sleepEnd: 0 } : {};
      this.setData({ ...resetSleep, [field]: e.detail.value });
    },
    async save() {
      subscribe("record");
      if (this.data.saving) return;
      this.setData({ saving: true });
      try {
        const d = this.data;
        let p = {};
        if (d.type === "feeding")
          p =
            d.method === "bottle"
              ? { method: d.method, amount: Number(d.amount) }
              : {
                  method: d.method,
                  side: d.side,
                  duration: Number(d.duration),
                };
        if (d.type === "sleep")
          p = {
            duration: Number(d.duration) * 60,
            awakeCount: Number(d.awakeCount),
          };
        if (d.type === "sleep" && d.sleepStart && d.sleepEnd) {
          p.start = d.sleepStart;
          p.end = d.sleepEnd;
          p.duration = Math.max(
            1,
            Math.round((d.sleepEnd - d.sleepStart) / 1000),
          );
        }
        if (d.type === "diaper") p = { kind: d.kind };
        if (d.type === "temp")
          p = { value: Number(d.value), method: "axillary" };
        if (d.type === "food")
          p = { name: d.name, amount: Number(d.amount), reaction: d.text };
        if (d.type === "other") p = { text: d.text };
        const at = new Date(d.date + "T" + d.at + ":00+08:00").getTime();
        if (!at || at > Date.now() + 60000) throw new Error("记录时间无效");
        if (
          d.type === "feeding" &&
          d.method === "bottle" &&
          (!(p.amount > 0) || p.amount > 2000)
        )
          throw new Error("请填写有效奶量");
        if (d.type === "sleep" && (!(p.duration > 0) || p.duration > 86400))
          throw new Error("请填写有效睡眠时长");
        if (d.type === "temp" && (!(p.value >= 30) || p.value > 45))
          throw new Error("请核对体温读数");
        if (d.type === "food" && !d.name.trim())
          throw new Error("请填写辅食名称");
        if (d.type === "other" && !d.text.trim())
          throw new Error("请填写记录内容");
        const app = getApp();
        if (d.record?.dirty) {
          app.globalData.queue.put({ ...d.record, params: p, occurredAt: at });
          this.triggerEvent("saved", { edited: true });
        } else if (d.record) {
          await request("/records/" + d.record.id, "PUT", {
            ...scope(),
            params: p,
            occurredAt: at,
            updatedAt: Math.max(Date.now(), d.record.updatedAt + 1),
          });
          this.triggerEvent("saved", { edited: true });
        } else {
          const r = app.globalData.queue.put({
            id: uuid(),
            ...scope(),
            type: d.type,
            params: p,
            occurredAt: at,
            createdAt: Date.now(),
            createdBy: app.globalData.openid,
          });
          this.triggerEvent("saved", { record: r });
        }
        this.close();
        toast("记录已保存");
      } catch (err) {
        toast(err.message);
      } finally {
        this.setData({ saving: false });
      }
    },
  },
});
