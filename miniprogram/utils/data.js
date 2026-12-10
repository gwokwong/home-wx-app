const recordTypes = [
  { key: "feeding", name: "喂养", symbol: "♧" },
  { key: "sleep", name: "睡眠", symbol: "☾" },
  { key: "diaper", name: "尿布", symbol: "◇" },
  { key: "temp", name: "体温", symbol: "♨" },
  { key: "food", name: "辅食", symbol: "♧" },
  { key: "other", name: "其他", symbol: "✎" },
];
const statusNames = {
  pending: "待完成",
  doing: "进行中",
  overdue: "已到期",
  done: "已完成",
  skipped: "已跳过",
  attended: "已上课",
  leave: "请假",
  absent: "缺勤",
};
const roleNames = { admin: "管理员", recorder: "记录者", viewer: "只读成员" };
const shifts = [
  { key: "", name: "最近一个已结束的班次" },
  { key: "night", name: "夜班 · 00:00–06:00" },
  { key: "morning", name: "早班 · 06:00–12:00" },
  { key: "noon", name: "中班 · 12:00–18:00" },
  { key: "evening", name: "晚班 · 18:00–24:00" },
];
const weekdays = ["周一", "周二", "周三", "周四", "周五", "周六", "周日"];
function pad(n) {
  return String(n).padStart(2, "0");
}
function parts(ms = Date.now()) {
  const d = new Date(ms + 8 * 3600000);
  return {
    y: d.getUTCFullYear(),
    m: pad(d.getUTCMonth() + 1),
    d: pad(d.getUTCDate()),
    h: pad(d.getUTCHours()),
    min: pad(d.getUTCMinutes()),
  };
}
function today() {
  const p = parts();
  return `${p.y}-${p.m}-${p.d}`;
}
function time(ms = Date.now()) {
  const p = parts(ms);
  return `${p.h}:${p.min}`;
}
function datetime(ms) {
  return todayOf(ms) + " " + time(ms);
}
function todayOf(ms) {
  const p = parts(ms);
  return `${p.y}-${p.m}-${p.d}`;
}
function uuid() {
  return "xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx".replace(/[xy]/g, (c) => {
    const r = (Math.random() * 16) | 0;
    return (c === "x" ? r : (r & 3) | 8).toString(16);
  });
}
function detail(r) {
  const p = r.params || {};
  switch (r.type) {
    case "feeding":
      return p.method === "bottle"
        ? `瓶喂 ${p.amount} ml`
        : `母乳 ${p.duration || 0} 分钟`;
    case "sleep":
      return `睡眠 ${Math.round((p.duration || 0) / 60)} 分钟 · 夜醒 ${p.awakeCount || 0} 次`;
    case "diaper":
      return { wet: "尿湿", stool: "排便", mixed: "混合" }[p.kind] || "";
    case "temp":
      return `${p.value} ℃`;
    case "food":
      return `${p.name || ""} ${p.amount || 0} g`;
    default:
      return p.text || "";
  }
}
function recordView(r) {
  const t = recordTypes.find((t) => t.key === r.type) || recordTypes[5];
  return {
    ...r,
    label: t.name,
    symbol: t.symbol,
    time: time(r.occurredAt),
    detail: detail(r),
  };
}
function theme() {
  const h = Number(parts().h);
  const preference = wx.getStorageSync("fh_theme") || "auto";
  return preference === "dark" || (preference === "auto" && (h >= 22 || h < 5))
    ? "theme-dark"
    : "";
}
function planView(p) {
  return {
    ...p,
    closed: p.status === "done" || p.status === "skipped",
    statusText: statusNames[p.status],
  };
}
module.exports = {
  recordTypes,
  statusNames,
  roleNames,
  shifts,
  weekdays,
  today,
  time,
  datetime,
  todayOf,
  uuid,
  recordView,
  theme,
  planView,
};
