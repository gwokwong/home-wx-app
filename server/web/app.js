"use strict";
const $ = (s, root = document) => root.querySelector(s);
const escapeHTML = (v) =>
  String(v ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
const e = escapeHTML;
const paths = {
  home: '<path d="m3 10 9-7 9 7v10a1 1 0 0 1-1 1h-5v-7H9v7H4a1 1 0 0 1-1-1z"/>',
  record:
    '<path d="M9 3h6m-5 0v5L5 19a1 1 0 0 0 1 2h12a1 1 0 0 0 1-2L14 8V3M8 13h8"/>',
  plans:
    '<rect x="4" y="4" width="16" height="17" rx="3"/><path d="M8 2v4m8-4v4M8 11h8m-8 5h5"/>',
  classes: '<path d="m3 9 9-5 9 5-9 5zM6 11v6c3 3 9 3 12 0v-6m3-2v8"/>',
  handover:
    '<rect x="5" y="3" width="14" height="18" rx="2"/><path d="M9 8h6m-6 4h6m-6 4h3M9 1v4m6-4v4"/>',
  family:
    '<circle cx="9" cy="8" r="3"/><path d="M3 21v-3a6 6 0 0 1 12 0v3m1-16a3 3 0 0 1 0 6m2 3a5 5 0 0 1 3 5v2"/>',
  settings:
    '<circle cx="12" cy="12" r="3"/><path d="m9 3-1 3-3 1v4l-2 1 2 2v4l3 1 1 2h6l1-2 3-1v-4l2-2-2-1V7l-3-1-1-3z"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  arrow: '<path d="M5 12h14m-5-5 5 5-5 5"/>',
  chevron: '<path d="m9 5 7 7-7 7"/>',
  check: '<path d="m5 12 4 4L19 6"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  sleep: '<path d="M20 14A8 8 0 0 1 10 4a9 9 0 1 0 10 10z"/>',
  diaper: '<path d="M3 6h18l-2 11-5 4h-4l-5-4zM4 11l6 3m10-3-6 3"/>',
  temp: '<path d="M9 14V5a3 3 0 0 1 6 0v9a5 5 0 1 1-6 0m3-7v10"/>',
  food: '<path d="M5 3v6m3-6v6m-6-6v6a3 3 0 0 0 6 0m-3 3v9M17 3v18m0-18c6 3 5 9 0 9"/>',
  other: '<path d="M6 3h12v18H6zM9 8h6m-6 4h6m-6 4h3"/>',
  logout: '<path d="M9 3H4v18h5m5-5 4-4-4-4m-6 4h13"/>',
  leaf: '<path d="M5 19C-1 8 9 3 21 3c0 14-9 20-16 16zm0 0L16 8"/>',
  shield: '<path d="m12 2 8 4v6c0 6-8 10-8 10S4 18 4 12V6zM8 12l3 3 5-6"/>',
  download: '<path d="M12 3v12m-5-5 5 5 5-5M4 17v4h16v-4"/>',
  refresh:
    '<path d="M20 4v6h-6M4 20v-6h6M5 8a8 8 0 0 1 14-3m0 11A8 8 0 0 1 5 19"/>',
  bell: '<path d="M4 17h16l-2-3V9a6 6 0 0 0-12 0v5zm5 4h6"/>',
  heart: '<path d="M20 5c-4-4-8 2-8 2S8 1 4 5s0 9 8 15c8-6 12-11 8-15z"/>',
};
const icon = (name, cls = "") =>
  `<svg class="icon ${cls}" viewBox="0 0 24 24" aria-hidden="true">${paths[name] || paths.other}</svg>`;
const names = {
  feeding: "喂养",
  sleep: "睡眠",
  diaper: "尿布",
  temp: "体温",
  food: "辅食",
  other: "其他",
};
const iconNames = {
  feeding: "record",
  sleep: "sleep",
  diaper: "diaper",
  temp: "temp",
  food: "food",
  other: "other",
};
const statuses = {
  pending: "待完成",
  overdue: "已到期",
  done: "已完成",
  skipped: "已跳过",
  doing: "进行中",
  attended: "已上课",
  leave: "已请假",
  absent: "缺勤",
};
const roles = { admin: "管理员", recorder: "记录者", viewer: "只读成员" };
const shifts = {
  night: "夜班",
  morning: "早班",
  noon: "中班",
  evening: "晚班",
  custom: "自定义交班",
};
const nav = [
  ["home", "今日概览"],
  ["plans", "照护计划"],
  ["classes", "兴趣班日程"],
  ["handover", "交班与待办"],
  ["record", "照护时间轴"],
  ["family", "我的家庭"],
  ["settings", "档案与设置"],
];
const state = {
  token: localStorage.getItem("fh_token") || "",
  me: null,
  boot: null,
  babyId: localStorage.getItem("fh_baby") || "",
  familyId: localStorage.getItem("fh_family") || "",
  page: "home",
  date: "",
  config: {},
  items: [],
  extra: null,
  loading: false,
  filter: "all",
  demoUser: "mom",
};
const uuid = () => crypto.randomUUID();
const time = (v) =>
  v
    ? new Intl.DateTimeFormat("zh-CN", {
        timeZone: "Asia/Shanghai",
        hour: "2-digit",
        minute: "2-digit",
        hour12: false,
      }).format(new Date(v))
    : "";
const today = () =>
  new Intl.DateTimeFormat("en-CA", {
    timeZone: "Asia/Shanghai",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(new Date());
const dateLabel = (v) =>
  new Intl.DateTimeFormat("zh-CN", {
    timeZone: "Asia/Shanghai",
    month: "long",
    day: "numeric",
    weekday: "long",
  }).format(new Date((v || today()) + "T12:00:00+08:00"));
const money = (n) =>
  (Number(n || 0) / 100).toLocaleString("zh-CN", { maximumFractionDigits: 2 });
function toast(msg, undo) {
  const node = $("#toast");
  node.textContent = msg;
  if (undo) {
    const b = document.createElement("button");
    b.textContent = "撤销";
    b.onclick = () => {
      undo();
      node.classList.remove("show");
    };
    node.append(b);
  }
  node.classList.add("show");
  clearTimeout(toast.timer);
  toast.timer = setTimeout(
    () => node.classList.remove("show"),
    undo ? 5000 : 3500,
  );
}
async function api(path, method = "GET", data, opts = {}) {
  const owner = state.me?.openid, token = state.token;
  const headers = { "Content-Type": "application/json" };
  if (state.token) headers.Authorization = "Bearer " + state.token;
  let body;
  if (method !== "GET") {
    const payload = { ...(data || {}) };
    if (!payload.requestId) payload.requestId = uuid();
    body = JSON.stringify(payload);
  }
  const res = await fetch("/api" + path, {
    method,
    headers,
    body,
    signal: AbortSignal.timeout(20000),
  });
  const out = await res.json();
  if (state.me?.openid !== owner || state.token !== token)
    throw Object.assign(new Error("登录身份已变化，请重新操作"), { status: 401 });
  if (!res.ok || out.code !== 0) {
    if (res.status === 401 && !opts.login) {
      state.token = "";
      localStorage.removeItem("fh_token");
      renderLogin();
    }
    throw Object.assign(new Error(out.message || "操作失败"), {
      status: res.status,
    });
  }
  return out.data;
}
const context = () => ({ familyId: state.familyId, babyId: state.babyId });
const qs = (extra = {}) =>
  "?" + new URLSearchParams({ ...context(), ...extra });
const baby = () => state.boot?.babies.find((b) => b.id === state.babyId);
const day = () =>
  state.boot?.today[state.babyId] || {
    planItems: [],
    planStats: { total: 0, done: 0, skipped: 0, rate: 0 },
    sessions: [],
    todos: [],
    summary: {},
    feeReminders: [],
  };
const writable = () => !!state.boot?.canWrite;
const admin = () => state.boot?.family.role === "admin";
const memberName = (id) =>
  state.boot?.members.find((m) => m.openid === id)?.nickname || "家人";
const field = (name, label, type = "text", value = "", extra = "") =>
  `<label class="field"><span>${label}</span><input name="${name}" type="${type}" value="${e(value)}" ${extra}></label>`;
const select = (name, label, options, value = "") =>
  `<label class="field"><span>${label}</span><select name="${name}">${options.map(([v, t]) => `<option value="${e(v)}" ${String(v) === String(value) ? "selected" : ""}>${e(t)}</option>`).join("")}</select></label>`;
const note = (name, label, value = "", placeholder = "填写备注（选填）") =>
  `<label class="field"><span>${label}</span><textarea name="${name}" placeholder="${e(placeholder)}" maxlength="512">${e(value)}</textarea></label>`;
const personOptions = () =>
  state.boot.members
    .filter((m) => m.role !== "viewer")
    .map((m) => [m.openid, m.nickname]);
function modal(title, body, onSubmit, button = "保存") {
  const node = $("#modal");
  node.innerHTML = `<form id="modal-form"><div class="dialog-head"><h3>${e(title)}</h3><button type="button" aria-label="关闭" data-close>${icon("plus")}</button></div><div class="dialog-body">${body}<div class="form-error" role="alert"></div></div><div class="dialog-foot"><button type="button" class="button secondary" data-close>取消</button>${onSubmit ? `<button type="submit" class="button primary">${button}</button>` : ""}</div></form>`;
  node
    .querySelectorAll("[data-close]")
    .forEach((b) => (b.onclick = () => node.close()));
  $("#modal-form").onsubmit = async (event) => {
    event.preventDefault();
    const submit = $("[type=submit]", node);
    submit.disabled = true;
    $(".form-error", node).textContent = "";
    try {
      const fd = new FormData(event.currentTarget);
      await onSubmit(Object.fromEntries(fd), fd);
      node.close();
      await refresh();
    } catch (err) {
      $(".form-error", node).textContent = err.message;
    } finally {
      submit.disabled = false;
    }
  };
  if (!node.open) node.showModal();
}
async function refresh() {
  if (!state.familyId) {
    await loadMe();
    if (!state.familyId) {
      renderSetup();
      return;
    }
  }
  try {
    state.boot = await api("/bootstrap?familyId=" + state.familyId);
  } catch (err) {
    if ([403, 404].includes(err.status)) {
      localStorage.removeItem("fh_cache_" + state.me.openid);
      state.boot = null;
      state.familyId = "";
      state.babyId = "";
      renderSetup();
    }
    throw err;
  }
  if (!state.boot.babies.some((b) => b.id === state.babyId))
    state.babyId = state.boot.babies[0]?.id || "";
  localStorage.setItem("fh_baby", state.babyId);
  localStorage.setItem("fh_family", state.familyId);
  localStorage.setItem(
    "fh_cache_" + state.me.openid,
    JSON.stringify(state.boot),
  );
  if (!state.babyId) {
    renderSetup(true);
    return;
  }
  await loadPage();
  render();
}
async function loadMe() {
  state.me = await api("/me");
  const fs = state.me.families;
  if (!fs.some((f) => f.id === state.familyId))
    state.familyId = fs[0]?.id || "";
}
async function loadPage() {
  state.items = [];
  state.extra = null;
  switch (state.page) {
    case "plans":
      state.items = (await api("/care-plans" + qs())).items;
      break;
    case "classes":
      state.items = (await api("/interest-classes" + qs())).items;
      state.extra = (await api("/class-sessions" + qs())).items;
      break;
    case "handover":
      state.items = (await api("/handovers" + qs())).items;
      state.extra = (await api("/todos" + qs())).items;
      break;
    case "record":
      state.date = state.date || today();
      try {
        state.items = (await api("/records" + qs({ date: state.date }))).items;
      } catch (err) {
        if (err.status) throw err;
      }
      state.items = withPendingRecords(state.items);
      break;
    case "family":
      if (admin()) state.extra = (await api("/op-logs" + qs())).items;
      break;
    case "settings":
      if (writable()) {
        state.extra = await api("/report/weekly" + qs());
      }
      break;
  }
}
async function navigate(page) {
  if (
    !writable() &&
    ["plans", "classes", "record", "settings"].includes(page)
  ) {
    toast("只读成员可查看今日安排与摘要");
    return;
  }
  state.page = page;
  if (page === "record") state.recordPage = 1;
  try {
    await loadPage();
    render();
  } catch (err) {
    toast(err.message);
  }
}
function renderLogin() {
  const demo = state.config.demo;
  $("#app").innerHTML =
    `<div class="login-screen"><section class="login-story"><div class="brand"><div class="brand-mark"></div><div><h1>共育</h1><small>CARE, TOGETHER.</small></div></div><h1>一起照顾，<br>安心交接。</h1><p>把脑子里的叮嘱，变成看得见的默契。<br>每一件小事，都有人记得。</p></section><section class="login-form"><div class="login-box"><div class="eyebrow">FAMILY WORKSPACE</div><h2>欢迎回家</h2><p>${demo ? "选择一个身份，体验家人之间的照护协作。<br>体验数据仅用于本地演示。" : "在小程序「我的」生成网页登录码，<br>在这里继续管理家庭照护安排。"}</p>${
      demo
        ? `<div class="demo-users">${[
            ["mom", "妈妈", "管理员"],
            ["dad", "爸爸", "记录者"],
            ["grandma", "奶奶", "只读成员"],
          ]
            .map(
              ([k, n, r]) =>
                `<button data-user="${k}" class="${state.demoUser === k ? "selected" : ""}">${n}<small>${r}</small></button>`,
            )
            .join("")}</div>`
        : `${field("code", "一次性登录码", "text", "", 'id="web-code" placeholder="填写 8 位登录码" inputmode="numeric" maxlength="8"')}`
    }<label class="check-label"><input id="login-consent" type="checkbox"><span>我已阅读并同意 <a href="#" data-legal="terms">用户协议</a> 和 <a href="#" data-legal="privacy">隐私政策</a></span></label><button class="button primary" id="login">${demo ? "进入演示家庭" : "打开家庭工作台"}${icon("arrow")}</button><p class="legal">${icon("shield")} 家庭信息仅对获准加入的成员可见</p></div></section></div>`;
  document.querySelectorAll("[data-user]").forEach(
    (b) =>
      (b.onclick = () => {
        state.demoUser = b.dataset.user;
        renderLogin();
      }),
  );
  $("#login").onclick = async () => {
    if (!$("#login-consent").checked) {
      toast("请先阅读并同意协议");
      return;
    }
    $("#login").disabled = true;
    try {
      const login = demo
        ? await api(
            "/auth/login",
            "POST",
            { code: "dev:" + state.demoUser },
            { login: true },
          )
        : await api(
            "/auth/web-exchange",
            "POST",
            { code: $("#web-code").value },
            { login: true },
          );
      state.token = login.token;
      localStorage.setItem("fh_token", state.token);
      state.familyId = "";
      state.babyId = "";
      await loadMe();
      if (demo && !state.familyId && state.demoUser === "mom") {
        await api("/demo/setup", "POST", {});
        await loadMe();
      }
      await refresh();
    } catch (err) {
      toast(err.message);
      if ($("#login")) $("#login").disabled = false;
    }
  };
  bindLegal();
}
function renderSetup(addBaby = false) {
  $("#app").innerHTML =
    `<div class="login-screen"><section class="login-story"><div class="brand"><div class="brand-mark"></div><h1>共育</h1></div><h1>从一个家，<br>开始一起照顾。</h1><p>所有照护事项和课程安排，都由家人自己填写。</p></section><section class="login-form"><div class="login-box"><h2>${addBaby ? "建立宝宝档案" : "建立你的家庭"}</h2><p>还没有可用的宝宝档案。${state.me?.pending?.length ? "你的加入申请正在等待管理员审批。" : ""}</p><button class="button primary" id="create-family">${addBaby ? "新增宝宝" : "创建家庭"}</button>${!addBaby ? '<button class="button secondary" id="join-family">输入宝宝码加入</button>' : ""}<button class="button secondary" id="setup-refresh">刷新审批状态</button><button class="button secondary" id="setup-trash">回收站与删除回执</button><button class="button" id="setup-logout">退出登录</button></div></section></div>`;
  $("#create-family").onclick = () => (addBaby ? babyForm() : familyForm());
  $("#join-family")?.addEventListener("click", joinForm);
  $("#setup-refresh").onclick = () =>
    refresh().catch((err) => toast(err.message));
  $("#setup-trash").onclick = () =>
    action("trash").catch((err) => toast(err.message));
  $("#setup-logout").onclick = logout;
}
function render() {
  const b = baby(),
    d = day();
  const role = state.boot.family.role;
  const label = nav.find((x) => x[0] === state.page)?.[1] || "今日概览";
  const my = state.boot.members.find((m) => m.openid === state.me.openid);
  $("#app").innerHTML =
    `<aside class="sidebar"><div class="brand"><div class="brand-mark"></div><div><h1>共育</h1><small>CARE, TOGETHER.</small></div></div><div class="nav-caption">家庭工作台</div><nav class="nav">${nav
      .filter(([k]) => writable() || ["home", "handover", "family"].includes(k))
      .map(
        ([k, t]) =>
          `<button data-nav="${k}" class="${state.page === k ? "active" : ""}">${icon(k)}${t}</button>`,
      )
      .join(
        "",
      )}</nav><div class="side-note">${icon("leaf")}<b>照顾，是一群人的事。</b>把小事放在这里，<br>把时间留给彼此。</div><div class="side-user"><span class="avatar">${e(my?.nickname?.slice(0, 1) || "家")}</span><div class="grow">${e(my?.nickname || "家人")}<div class="small" style="margin-top:5px">${roles[role]}</div></div><button data-act="logout" title="退出登录">${icon("logout")}</button></div></aside><main class="main"><header class="topbar"><div class="breadcrumb">${icon("home")}<span>${e(state.boot.family.name)}</span><span>/</span><b>${label}</b></div><div class="top-tools"><span class="subtle"><i class="status-dot"></i>${navigator.onLine ? "已连接家庭" : "离线记录中"}</span><button data-act="theme" title="切换外观">${icon("sleep")}</button><button data-act="refresh" title="刷新">${icon("refresh")}</button><span class="avatar">${e(my?.nickname?.slice(0, 1) || "家")}</span></div></header><div class="content"><div class="page-title"><div><div class="eyebrow">${state.page === "home" ? "TODAY, TOGETHER." : "FAMILY, IN SYNC."}</div><h2>${state.page === "home" ? `${e(my?.nickname || "家人")}，${Number(time(Date.now()).slice(0, 2)) < 5 ? "夜深了" : Number(time(Date.now()).slice(0, 2)) < 12 ? "早上好" : "你好"} ${state.config.demo ? "" : "☀"}` : label}</h2><p>${state.page === "home" ? dateLabel(state.boot.date) + " · 每一份照顾，都被看见。" : pageDesc(state.page)}</p></div><div class="actions"><select id="baby-select" class="control" style="width:auto;max-width:140px;font-size:11px">${state.boot.babies.map((x) => `<option value="${x.id}" ${b.id === x.id ? "selected" : ""}>${e(x.name)} · ${x.ageMonths}月龄</option>`).join("")}</select>${writable() ? `<button class="button primary" data-act="record">${icon("plus")}记一笔</button>` : ""}</div></div>${({ home: homeView, plans: plansView, classes: classesView, handover: handoverView, record: timelineView, family: familyView, settings: settingsView }[state.page] || homeView)()}</div></main><nav class="mobile-nav">${[
      ["home", "今日"],
      ["classes", "课程"],
      ["handover", "交班"],
      ["record", "时间轴"],
      ["family", "家庭"],
    ]
      .filter(([k]) => writable() || ["home", "handover", "family"].includes(k))
      .map(
        ([k, t]) =>
          `<button data-nav="${k}" class="${state.page === k ? "active" : ""}">${icon(k)}${t}</button>`,
      )
      .join("")}</nav>`;
  bindEvents();
}
function pageDesc(p) {
  return (
    {
      plans: "把每天的小事，交给共同的清单。",
      classes: "上什么课、谁去接，一起安排清楚。",
      handover: "照护信息不遗漏，每件待办有回音。",
      record: "记录每一天，也看见家人的付出。",
      family: "不同的角色，同一份牵挂。",
      settings: "自己的家庭数据，由自己管理。",
    }[p] || ""
  );
}
const empty = (text) => `<div class="empty">${icon("leaf")}${text}</div>`;
const art = `<svg class="hero-art" viewBox="0 0 180 170" fill="none"><ellipse cx="98" cy="146" rx="64" ry="10" fill="#dce5cf"/><path d="M74 97c-10-35-46-31-46-31s-3 40 36 45" fill="#c4d0ad"/><path d="M92 102c30-6 35-40 35-40s-40-6-43 25" fill="#a6bb91"/><path d="M84 132C77 95 60 71 45 63m36 47c12-34 32-54 35-58" stroke="#899f77" stroke-width="2" stroke-linecap="round"/><path d="M53 112h59l-7 32H60z" fill="#f7f7ed"/><path d="M47 113h70v9H47z" fill="#fcfcf2"/><circle cx="137" cy="48" r="23" fill="#e2e9d5"/><path d="M132 49c-12-8-8-20 2-14 10-10 20 6-2 14z" fill="#d4ae75"/><path d="m133 71-6 8m25-57 4-7m-39 10-6-5" stroke="#becba9" stroke-width="2" stroke-linecap="round"/><path d="M130 111c0-9 16-12 19-1s-10 20-10 20-10-10-9-19z" fill="#d6dfc5"/></svg>`;
function planRows(plans) {
  return plans
    .map(
      (p) =>
        `<div class="plan-row ${["done", "skipped"].includes(p.status) ? "done" : ""}"><button class="check" data-act="complete-plan" data-id="${p.logId}" ${!writable() || ["done", "skipped"].includes(p.status) ? "disabled" : ""} aria-label="完成 ${e(p.title)}">${["done", "skipped"].includes(p.status) ? icon("check") : ""}</button><span class="plan-time">${e(p.timeOfDay)}</span><div class="grow"><div class="plan-name">${e(p.title)}</div><div class="plan-meta">${e(p.planNote || p.note || "家人自定义的照护事项")}${p.doneByName ? " · " + e(p.doneByName) + " 已记录" : ""}</div></div><span class="person-pill">${e(p.assigneeName || "家人协作")}</span>${p.status === "overdue" ? '<span class="pill orange">待完成</span>' : ""}${writable() && !["done", "skipped"].includes(p.status) ? `<button class="text-button" data-act="skip-plan" data-id="${p.logId}">跳过</button>` : ""}</div>`,
    )
    .join("");
}
function sessionCard(s) {
  return `<div class="class-card"><div class="row"><div class="class-icon">${icon("classes")}</div><div class="grow"><div class="class-name">${e(s.name)}</div><div class="class-place">${e(s.startTime)}–${e(s.endTime)} · ${e(s.location || "地点未填写")}</div></div><span class="pill ${s.status === "pending" ? "orange" : ""}">${s.status === "pending" ? "今日课程" : statuses[s.status]}</span></div><div class="pickup"><button data-act="pickup" data-id="${s.sessionId}" data-type="send" class="${s.senderOpenid ? "" : "unclaimed"}" ${!writable() ? "disabled" : ""}>${s.senderOpenid ? "送 · " + e(s.senderName || memberName(s.senderOpenid)) : "+ 认领送课"}</button><button data-act="pickup" data-id="${s.sessionId}" data-type="pick" class="${s.pickerOpenid ? "" : "unclaimed"}" ${!writable() ? "disabled" : ""}>${s.pickerOpenid ? "接 · " + e(s.pickerName || memberName(s.pickerOpenid)) : "+ 认领接课"}</button>${writable() ? `<button data-act="session" data-id="${s.sessionId}">记课时 ${icon("chevron")}</button>` : ""}</div>${s.note ? `<p class="small" style="line-height:1.9">${e(s.note)}</p>` : ""}</div>`;
}
function homeView() {
  const d = day(),
    s = d.summary,
    p = d.planStats,
    ratio = Math.round(p.rate || 0);
  const agenda = [
    ...d.planItems
      .filter((x) => !["done", "skipped"].includes(x.status))
      .map((x) => ({
        at: x.timeOfDay,
        title: x.title,
        note: x.assigneeName || "家人协作",
      })),
    ...d.sessions.map((x) => ({
      at: x.startTime,
      title: x.name,
      note: x.location || "兴趣班安排",
    })),
  ]
    .sort((a, b) => a.at.localeCompare(b.at))
    .slice(0, 4);
  const start = new Date(state.boot.date + "T12:00:00+08:00");
  start.setDate(start.getDate() - ((start.getDay() + 6) % 7));
  const week = Array.from({ length: 7 }, (_, i) => {
    const t = new Date(start);
    t.setDate(t.getDate() + i);
    return t;
  });
  return `<div class="dashboard"><div><section class="hero"><div><span class="tag">${icon("heart")} ${e(baby().name)}的每一天</span><h3>一起分担，<br>让照顾更有默契。</h3><p>${p.total ? `今天的 ${p.total} 件小事，已经一起完成了 ${p.done + p.skipped} 件。` : "今天想一起完成什么？从添加一个照护计划开始。"}</p></div>${art}</section><div class="stats">${[
    [
      "record",
      "喂养记录",
      s.totalAmount || 0,
      "ml",
      `${s.feedingCount || 0} 次喂养`,
    ],
    [
      "sleep",
      "睡眠时长",
      ((s.sleepMinutes || 0) / 60).toFixed(1),
      "小时",
      "按实际记录统计",
    ],
    ["diaper", "更换尿布", s.diaperCount || 0, "次", "今日更换记录"],
    [
      "plans",
      "照护计划",
      `${p.done + p.skipped}/${p.total}`,
      "项",
      `${ratio}% 已完成或跳过`,
    ],
  ]
    .map(
      ([i, t, v, u, l]) =>
        `<div class="stat"><div class="stat-top">${icon(i)}${t}</div><div class="stat-value">${v}<small>${u}</small></div><div class="stat-label">${l}</div></div>`,
    )
    .join(
      "",
    )}</div><section class="panel"><div class="panel-head"><h3>今日照护计划 <span class="count">${p.total} 项</span></h3>${writable() ? '<button class="text-button" data-act="new-plan">添加计划 ＋</button>' : '<span class="pill gray">只读视图</span>'}</div><div class="spread small"><span>每一件小事，都有回音</span><span>${p.done + p.skipped} / ${p.total}</span></div><div class="progress-track"><i style="width:${ratio}%"></i></div>${d.planItems.length ? planRows(d.planItems) : empty("今天还没有照护计划<br>填写你想提醒家人的事")}</section><section class="panel"><div class="panel-head"><h3>今日兴趣班 <span class="count">${d.sessions.length} 节</span></h3>${writable() ? '<button class="text-button" data-nav="classes">查看课程表 →</button>' : ""}</div>${d.sessions.length ? d.sessions.map(sessionCard).join("") : empty("今天没有课程安排<br>留点时间，和孩子一起玩")}</section>${d.todos.length ? `<section class="panel"><div class="panel-head"><h3>待办小事</h3><button class="text-button" data-nav="handover">全部待办 →</button></div>${todoRows(d.todos)}</section>` : ""}</div><aside class="rail"><section class="panel"><div class="spread calendar-head"><h3>家庭日程</h3><span class="small">${state.boot.date.slice(0, 7).replace("-", " / ")}</span></div><div class="week">${week.map((t, i) => `<div class="${t.getDate() === new Date(state.boot.date + "T12:00:00+08:00").getDate() ? "selected" : ""}"><span>${["一", "二", "三", "四", "五", "六", "日"][i]}</span><b>${t.getDate()}</b></div>`).join("")}</div><div class="small">${dateLabel(state.boot.date)}</div>${agenda.length ? agenda.map((a) => `<div class="agenda-entry"><div><small>${e(a.at)}</small><div class="line">${e(a.title)}</div><small>${e(a.note)}</small></div></div>`).join("") : empty("今日暂无待办安排")}<div class="rail-footer">${icon("bell")} 以打开小程序查看今日清单为主</div></section><section class="handover-preview"><div class="eyebrow">A LITTLE PEACE OF MIND</div><div class="spread"><h3>交接的事，<br>我们帮你理清楚。</h3>${icon("handover")}</div><p>照护记录自动汇总成卡片。<br>下一位接手的家人，一看就明白。</p><button data-act="generate-handover">${writable() ? "生成一张交班卡" : "查看今日交班卡"} →</button></section>${d.feeReminders.length ? `<section class="panel"><h3>费用日期提醒</h3>${d.feeReminders.map((f) => `<div class="agenda-entry"><div><div class="line">${e(f.name)}</div><small>${e(f.nextPayDate)} · ¥${money(f.fee)}</small></div></div>`).join("")}<div class="rail-footer">仅整理家庭填写的缴费日期</div></section>` : ""}<div class="rail-note">${icon("shield")} 只属于你们的家庭空间<br>一起记录，一起安心。</div></aside></div>`;
}
function repeatLabel(r) {
  if (r.type === "weekly")
    return (
      "每周 " + (r.days || []).map((d) => "一二三四五六日"[d - 1]).join("、")
    );
  if (r.type === "interval") return `每隔 ${r.every} 天`;
  return "每天";
}
function plansView() {
  return `<section class="panel"><div class="panel-head"><h3>周期照护计划 <span class="count">${state.items.length} 项</span></h3><div class="actions"><button class="button secondary small" data-act="yesterday">补记昨天</button><button class="button primary small" data-act="new-plan">${icon("plus")}新建计划</button></div></div>${state.items.length ? `<table class="table"><thead><tr><th>事项名称</th><th>执行时间</th><th class="secondary-cell">重复规则 / 责任人</th><th>状态</th><th>管理</th></tr></thead><tbody>${state.items.map((p) => `<tr><td><b>${e(p.title)}</b><p class="small">${e(p.note || "")}</p></td><td>${e(p.timeOfDay)}</td><td class="secondary-cell">${e(repeatLabel(p.repeatRule))}<p class="small">${e(p.assigneeName || "未指定责任人")}</p></td><td><span class="pill ${p.enabled ? "" : "gray"}">${p.enabled ? "执行中" : "已暂停"}</span></td><td>${p.canManage ? `<div class="actions"><button class="text-button" data-act="edit-plan" data-id="${p.id}">编辑</button><button class="text-button" data-act="toggle-plan" data-id="${p.id}">${p.enabled ? "暂停" : "恢复"}</button><button class="text-button" data-act="delete-plan" data-id="${p.id}">删除</button></div>` : '<span class="small">由负责的家人管理</span>'}</td></tr>`).join("")}</tbody></table>` : empty("把你想提醒的事，添加为照护计划<br>所有事项内容均由家人自己填写")}</section>`;
}
function classesView() {
  return `<div class="panel-head"><h3>家庭课程表 <span class="count">${state.items.length} 门</span></h3><button class="button primary small" data-act="new-class">${icon("plus")}添加课程</button></div><div class="cards">${state.items.map((c) => `<section class="panel"><div class="row"><div class="class-icon">${icon("classes")}</div><div class="grow"><h3>${e(c.name)}</h3><p class="small">每周${"一二三四五六日"[c.weekday - 1]} · ${e(c.startTime)}–${e(c.endTime)}</p></div><span class="pill ${c.enabled ? "" : "gray"}">${c.enabled ? "进行中" : "已暂停"}</span></div><div class="setting-option"><p>${e(c.location || "地点未填写")}<br>${e(c.teacher || "老师未填写")}${c.contact ? " · " + e(c.contact) : ""}</p></div><div class="spread setting-option"><span class="small">下次缴费 ${e(c.nextPayDate || "尚未填写")}</span><span>¥${money(c.fee)}</span></div>${c.canManage ? `<div class="actions" style="margin-top:15px"><button class="button secondary small" data-act="edit-class" data-id="${c.id}">编辑</button><button class="button soft small" data-act="toggle-class" data-id="${c.id}">${c.enabled ? "暂停" : "恢复"}</button><button class="text-button" data-act="delete-class" data-id="${c.id}">删除</button></div>` : ""}</section>`).join("") || empty("添加家人自己填写的课程安排")}</div><section class="panel" style="margin-top:25px"><div class="panel-head"><h3>课时与成长记录</h3><span class="small">近 31 天</span></div>${state.extra?.length ? state.extra.map((s) => `<div class="list-row"><div class="spread"><div><h4>${e(s.name)} <span class="pill">${statuses[s.status]}</span></h4><span class="small">${e(s.dueDate)} · ${e(s.startTime)}–${e(s.endTime)}</span></div><button class="button secondary small" data-act="session" data-id="${s.sessionId}">记课时</button></div><p class="small" style="line-height:2">${e(s.note || "还没有记录这节课的内容")}</p>${s.workImageUrls?.length ? `<div class="images">${s.workImageUrls.map((u) => `<a href="${e(u)}" target="_blank" rel="noreferrer"><img src="${e(u)}" alt="家人上传的作品图"></a>`).join("")}</div>` : ""}<div class="small">送：${e(s.senderName || "待认领")}　接：${e(s.pickerName || "待认领")}</div></div>`).join("") : empty("课程当天会自动生成课时，记录本节课学了什么")}</section>`;
}
function todoRows(items) {
  return items
    .map(
      (t) =>
        `<div class="plan-row ${t.status === "done" ? "done" : ""}"><button class="check" data-act="complete-todo" data-id="${t.id}" ${!writable() || t.status === "done" ? "disabled" : ""} aria-label="完成待办">${t.status === "done" ? icon("check") : ""}</button><div class="grow"><div class="plan-name">${e(t.content)}</div><div class="plan-meta">${e(t.assigneeName)} · ${formatDateTime(t.dueAt)} 截止</div></div><span class="pill ${t.status === "overdue" ? "orange" : "gray"}">${statuses[t.status]}</span>${writable() && t.status === "pending" ? `<button class="text-button" data-act="claim-todo" data-id="${t.id}">认领</button>` : ""}</div>`,
    )
    .join("");
}
function handoverView() {
  return `<section class="panel"><div class="panel-head"><h3>家庭待办</h3>${writable() ? '<button class="button primary small" data-act="new-todo">＋ 指派待办</button>' : ""}</div>${state.extra?.length ? todoRows(state.extra) : empty("还没有一次性待办<br>重要的小事，指派给具体的家人")}</section><div class="panel-head"><h3>交班卡片</h3>${writable() ? '<button class="button primary small" data-act="generate-handover">生成交班卡</button>' : ""}</div><div class="cards">${state.items.map((h) => `<section class="panel"><div class="spread"><h3>${icon("handover")}${shifts[h.shift]}交接</h3><span class="pill gray">${e(h.createdByName || "系统生成")}</span></div><p class="small">${formatDateTime(h.windowStart)}–${time(h.windowEnd)}</p><div class="hand-stats"><div><b>${h.summary.totalAmount}</b><span>奶量 ml</span></div><div><b>${h.summary.sleepMinutes}</b><span>睡眠 分钟</span></div><div><b>${h.summary.diaperCount}</b><span>尿布 次</span></div></div><p class="small">照护计划 ${h.summary.carePlanDone}/${h.summary.carePlanTotal} · 未闭环待办 ${h.summary.openTodos} 项</p>${h.risks.map((r) => `<div class="risk">${e(r.text)}</div>`).join("")}${h.summary.planItems.map((p) => `<p class="small">${e(p.timeOfDay)} ${e(p.title)} · ${statuses[p.status]}</p>`).join("")}${h.summary.sessions.map((s) => `<p class="small">${e(s.name)} · 送：${e(s.sender || "待认领")} / 接：${e(s.picker || "待认领")}</p>`).join("")}</section>`).join("") || empty("还没有交班卡，选择一个班次生成摘要")}</div>`;
}
function recordDetail(r) {
  const p = r.params || {};
  switch (r.type) {
    case "feeding":
      return p.method === "bottle"
        ? `瓶喂 ${p.amount} ml`
        : `母乳 ${p.duration || 0} 分钟 · ${{ L: "左侧", R: "右侧", LR: "双侧" }[p.side] || "未标记侧别"}`;
    case "sleep":
      return `${Math.round((p.duration || 0) / 60)} 分钟 · 夜醒 ${p.awakeCount || 0} 次`;
    case "diaper":
      return { wet: "尿湿", stool: "排便", mixed: "混合" }[p.kind];
    case "temp":
      return `${p.value} ℃`;
    case "food":
      return `${p.name || ""} ${p.amount || 0} g ${p.reaction || ""}`;
    default:
      return p.text || "";
  }
}
function formatDateTime(t) {
  return new Intl.DateTimeFormat("zh-CN", {
    timeZone: "Asia/Shanghai",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(new Date(t));
}
function timelineView() {
  return `<section class="panel"><div class="panel-head"><h3>照护时间轴</h3><input type="date" class="control" id="timeline-date" style="width:auto" value="${state.date}" max="${today()}"></div><div class="chips">${[["all", "全部"], ...Object.entries(names)].map(([k, n]) => `<button data-filter="${k}" class="${state.filter === k ? "active" : ""}">${n}</button>`).join("")}</div>${
    state.items
      .filter((r) => state.filter === "all" || r.type === state.filter)
      .map(
        (r) =>
          `<div class="timeline-item"><span class="timeline-time">${time(r.occurredAt)}</span><div class="record-icon">${icon(iconNames[r.type])}</div><div class="grow"><h4>${names[r.type]}${r.pending ? ' · 待同步' : ''}</h4><p>${e(recordDetail(r))}</p>${r.syncError ? `<p class="small">${e(r.syncError)}；请编辑后重试或删除本地记录。</p>` : ''}<p style="margin-top:7px">${e(memberName(r.createdBy))}记录${r.updatedBy && r.updatedBy !== r.createdBy ? " · 家人已修改" : ""}</p></div><div class="actions">${r.createdBy === state.me.openid || admin() ? `<button class="text-button" data-act="edit-record" data-id="${r.id}">编辑</button><button class="text-button" data-act="delete-record" data-id="${r.id}">删除</button>` : ""}${r.pending ? '' : `<button class="text-button" data-act="revisions" data-id="${r.id}">留痕</button>`}</div></div>`,
      )
      .join("") || empty("这一天还没有照护记录")
  }<button class="button secondary small" data-act="more-records" style="margin-top:18px">加载更早记录</button></section>`;
}
function familyView() {
  const b = state.boot;
  return `<div class="settings-grid"><section class="panel"><div class="panel-head"><h3>${e(b.family.name)}</h3><div class="actions">${admin() ? '<button class="text-button" data-act="rename-family">重命名</button>' : ""}<button class="text-button" data-act="switch-family">切换家庭</button></div></div><div class="list-row"><div class="row"><span class="avatar">${e(baby().name[0])}</span><div class="grow"><h4>${e(baby().name)}</h4><span class="small">${e(baby().birthday)} 出生 · ${baby().ageMonths} 月龄</span></div>${writable() ? '<button class="text-button" data-act="edit-baby">编辑</button>' : ""}</div></div>${writable() ? '<button class="button secondary small" data-act="new-baby" style="margin-top:17px">＋ 新增宝宝</button>' : ""}</section><section class="panel"><div class="panel-head"><h3>家庭成员 <span class="count">${b.members.length}/${b.family.memberLimit}</span></h3>${admin() ? '<button class="button primary small" data-act="invite">邀请家人</button>' : ""}</div>${b.members.map((m) => `<div class="list-row"><div class="row"><span class="avatar">${e(m.nickname[0] || "家")}</span><div class="grow"><h4>${e(m.nickname)}${m.openid === state.me.openid ? ' <span class="pill gray">我</span>' : ""}</h4><span class="small">${roles[m.role]}</span></div>${admin() && m.openid !== state.me.openid ? `<button class="text-button" data-act="member-role" data-id="${m.id}">管理</button>` : ""}</div></div>`).join("")}<button class="text-button" data-act="nickname" style="margin-top:12px">修改我的家庭称呼</button></section>${
    admin()
      ? `<section class="panel"><div class="panel-head"><h3>加入申请 <span class="count">${b.pendingMembers.length}</span></h3></div>${b.pendingMembers.map((m) => `<div class="list-row spread"><span>${e(m.nickname)} <small>${roles[m.role]}</small></span><div class="actions"><button class="button primary small" data-act="approve" data-id="${m.id}">通过</button><button class="text-button" data-act="reject" data-id="${m.id}">拒绝</button></div></div>`).join("") || empty("暂时没有待处理的申请")}</section><section class="panel"><div class="panel-head"><h3>最近操作留痕</h3></div>${
          state.extra
            ?.slice(0, 10)
            .map(
              (l) =>
                `<div class="list-row"><span class="small">${e(l.actorName || "家人")} · ${formatDateTime(l.at)}</span><p class="small">${e(actionLabel(l.action))}</p></div>`,
            )
            .join("") || empty("操作日志会记录家庭内的重要变更")
        }</section>`
      : ""
  }</div>`;
}
function actionLabel(a) {
  if (a.includes("care-plan-logs")) return "记录了照护计划的执行情况";
  if (a.includes("care-plans")) return "更新了照护计划";
  if (a.includes("class-sessions")) return "更新了课时或接送安排";
  if (a.includes("interest-classes")) return "更新了课程安排";
  if (a.includes("records")) return "更新了照护记录";
  if (a.includes("handover")) return "生成了交班卡";
  if (a.includes("todo")) return "更新了家庭待办";
  if (a.includes("member")) return "更新了成员权限";
  if (a.includes("family") || a.includes("families")) return "更新了家庭信息";
  return "完成了一次家庭操作";
}
function settingsView() {
  const r = state.extra;
  return `<div class="settings-grid"><section class="panel"><div class="panel-head"><h3>近 7 天，一起做的小事</h3><span class="small">仅统计家庭数据</span></div>${
    r
      ? [
          ["照护计划闭环", r.carePlanRate],
          ["课时记录率", r.sessionRate],
          ["接送认领率", r.pickupRate],
          ["待办按时完成率", r.todoRate],
        ]
          .map(
            ([t, n]) =>
              `<div class="setting-option"><div class="spread"><span>${t}</span><b>${Math.round(n)}%</b></div><div class="progress-track"><i style="width:${Math.min(n, 100)}%"></i></div></div>`,
          )
          .join("")
      : empty("积累记录后可以查看协作统计")
  }</section><section class="panel"><div class="panel-head"><h3>家庭档案导出</h3></div><p class="small" style="line-height:2">整理家人自己填写的数据，可保存 CSV、打印为 PDF。<br>仅管理员可以导出。</p>${admin() ? `<div class="setting-option spread"><span>近 7 天照护摘要</span><button class="button secondary small" data-act="export" data-type="medical">${icon("download")}生成</button></div><div class="setting-option spread"><span>近 30 天完整档案</span><button class="button secondary small" data-act="export" data-type="archive">生成</button></div><div class="setting-option spread"><span>近 30 天兴趣班成长册</span><button class="button secondary small" data-act="export" data-type="growth">生成</button></div>` : ""}</section><section class="panel"><h3>阅读与显示</h3><div class="setting-option spread"><span>夜间外观</span><button class="button secondary small" data-act="theme">切换</button></div><div class="setting-option spread"><span>大字模式</span><button class="button secondary small" data-act="large">切换</button></div><div class="setting-option"><h4>一次性订阅消息</h4><p>请在微信小程序内授权。提醒依赖剩余额度，以打开小程序查看今日清单为主。</p></div></section><section class="panel"><h3>隐私与家庭数据</h3><div class="setting-option"><p><a href="#" data-legal="privacy">隐私政策</a>　<a href="#" data-legal="terms">用户协议</a></p><p>家庭解散后进入 30 天回收站，期间可恢复。期满自动清理；彻底删除提供回执。</p></div><div class="setting-option actions">${state.boot.family.isOwner ? '<button class="button danger small" data-act="dissolve">解散家庭</button>' : '<button class="button danger small" data-act="leave">退出家庭</button>'}<button class="button secondary small" data-act="trash">查看回收站与回执</button></div></section></div>`;
}
function planForm(p) {
  const v = p || {
    timeOfDay: "09:00",
    startDate: today(),
    repeatRule: { type: "daily" },
    assigneeOpenid: "",
    title: "",
    note: "",
  };
  modal(
    p ? "编辑照护计划" : "新建照护计划",
    `${field("title", "提醒事项", "text", v.title, 'required maxlength="64" placeholder="填写要提醒的事"')}${note("note", "事项备注", v.note)}<div class="form-grid">${field("timeOfDay", "执行时间", "time", v.timeOfDay, "required")}${select("assigneeOpenid", "责任人", [["", "家人协作"], ...personOptions()], v.assigneeOpenid)}${field("startDate", "开始日期", "date", v.startDate, "required")}${field("endDate", "结束日期（选填）", "date", v.endDate || "")}</div>${select(
      "repeatType",
      "重复规则",
      [
        ["daily", "每天"],
        ["weekly", "每周指定星期"],
        ["interval", "每隔 N 天"],
      ],
      v.repeatRule.type,
    )}<div id="repeat-details"></div><p class="help">事项名称与备注由你填写。系统只整理时间和执行记录。</p>`,
    async (data, fd) => {
      const rule = { type: data.repeatType };
      if (rule.type === "weekly") {
        rule.days = fd.getAll("days").map(Number);
        if (!rule.days.length) throw new Error("请选择重复星期");
      }
      if (rule.type === "interval") {
        rule.every = Number(data.every);
        rule.anchorDate = data.anchorDate || data.startDate;
      }
      await api("/care-plans" + (p ? "/" + p.id : ""), p ? "PUT" : "POST", {
        ...context(),
        ...data,
        repeatRule: rule,
        enabled: p ? p.enabled : true,
      });
      toast("照护计划已保存");
    },
  );
  const update = () => {
    $("#repeat-details").innerHTML =
      $("[name=repeatType]").value === "weekly"
        ? `<div class="chips">${[1, 2, 3, 4, 5, 6, 7].map((d) => `<label><input type="checkbox" name="days" value="${d}" ${(v.repeatRule.days || []).includes(d) ? "checked" : ""}>${"一二三四五六日"[d - 1]}</label>`).join("")}</div>`
        : $("[name=repeatType]").value === "interval"
          ? `<div class="form-grid">${field("every", "间隔天数", "number", v.repeatRule.every || 2, 'min="1" max="365" required')}${field("anchorDate", "起算日期", "date", v.repeatRule.anchorDate || v.startDate, "required")}</div>`
          : "";
  };
  $("[name=repeatType]").onchange = update;
  update();
}
function classForm(c) {
  const v = c || {
    name: "",
    weekday: 1,
    startTime: "10:00",
    endTime: "11:00",
    startDate: today(),
  };
  modal(
    c ? "编辑课程" : "添加兴趣班",
    `${field("name", "课程名称", "text", v.name, 'required maxlength="64" placeholder="填写课程名称"')}<div class="form-grid">${select(
      "weekday",
      "上课星期",
      [1, 2, 3, 4, 5, 6, 7].map((d) => [d, "周" + "一二三四五六日"[d - 1]]),
      v.weekday,
    )}${field("location", "上课地点", "text", v.location || "", 'maxlength="128" placeholder="填写地点（选填）"')}${field("startTime", "开始时间", "time", v.startTime, "required")}${field("endTime", "结束时间", "time", v.endTime, "required")}${field("teacher", "老师（选填）", "text", v.teacher || "")}${field("contact", "联系方式（选填）", "text", v.contact || "")}${field("feeYuan", "费用（元，选填）", "number", v.fee ? Number(v.fee) / 100 : "", 'min="0" step="0.01"')}${select(
      "feeCycle",
      "缴费周期",
      [
        ["", "尚未填写"],
        ["month", "每月"],
        ["term", "每学期"],
        ["once", "一次性"],
      ],
      v.feeCycle || "",
    )}${field("nextPayDate", "下次缴费日（选填）", "date", v.nextPayDate || "")}${field("startDate", "开始日期", "date", v.startDate, "required")}${field("endDate", "结束日期（选填）", "date", v.endDate || "")}</div><p class="help">课程资料由家人自己填写。费用日期仅作提醒。</p>`,
    async (data) => {
      await api(
        "/interest-classes" + (c ? "/" + c.id : ""),
        c ? "PUT" : "POST",
        {
          ...context(),
          ...data,
          fee: Math.round(Number(data.feeYuan || 0) * 100),
          weekday: Number(data.weekday),
          enabled: c ? c.enabled : true,
        },
      );
      toast("课程安排已保存");
    },
  );
}
function recordForm(r) {
  const defaultType = r?.type || "feeding";
  modal(
    r ? "编辑照护记录" : "记下这一刻",
    `<div class="chips" id="record-types">${Object.entries(names)
      .map(
        ([k, t]) =>
          `<button type="button" data-type="${k}" class="${k === defaultType ? "active" : ""}" ${r ? "disabled" : ""}>${icon(iconNames[k])} ${t}</button>`,
      )
      .join(
        "",
      )}</div><input type="hidden" name="type" value="${defaultType}"><div id="record-fields"></div><div class="form-grid">${field("date", "记录日期", "date", r ? new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Shanghai" }).format(new Date(r.occurredAt)) : today(), `required max="${today()}"`)}${field("at", "记录时间", "time", r ? time(r.occurredAt) : time(Date.now()), "required")}</div><p class="help">新记录会先保存在本机，联网后同步给家人。</p>`,
    async (data) => {
      const type = data.type;
      let params = {};
      if (type === "feeding")
        params =
          data.method === "bottle"
            ? { method: "bottle", amount: Number(data.amount) }
            : {
                method: "breast",
                side: data.side,
                duration: Number(data.duration),
              };
      if (type === "sleep")
        params = {
          duration: Number(data.duration) * 60,
          awakeCount: Number(data.awakeCount || 0),
        };
      if (type === "diaper") params = { kind: data.kind };
      if (type === "temp")
        params = { value: Number(data.value), method: data.method };
      if (type === "food")
        params = {
          name: data.name,
          amount: Number(data.amount || 0),
          reaction: data.reaction,
        };
      if (type === "other") params = { text: data.text };
      const at = new Date(`${data.date}T${data.at}:00+08:00`).getTime();
      if (at > Date.now() + 60000) throw new Error("记录时间不能晚于现在");
      if (r && !r.pending) {
        await api("/records/" + r.id, "PUT", {
          ...context(),
          params,
          occurredAt: at,
          updatedAt: Math.max(Date.now(), r.updatedAt + 1),
        });
        toast("记录已更新");
      } else {
        const record = {
          id: r?.id || uuid(),
          ...context(),
          type,
          params,
          occurredAt: at,
          createdAt: r?.createdAt || Date.now(),
          updatedAt: Date.now(),
          createdBy: state.me.openid,
        };
        enqueueRecord(record);
        toast("已保存在本机", () => undoRecord(record));
      }
    },
  );
  const paint = (type) => {
    const p = r?.params || {};
    const fields = {
      feeding: `${select(
        "method",
        "喂养方式",
        [
          ["bottle", "瓶喂"],
          ["breast", "母乳"],
        ],
        p.method || "bottle",
      )}<div id="feeding-fields"></div>`,
      sleep: `<div class="form-grid">${field("duration", "睡眠时长（分钟）", "number", p.duration ? p.duration / 60 : 60, 'min="1" max="1440" required')}${field("awakeCount", "夜醒次数", "number", p.awakeCount || 0, 'min="0" max="50"')}</div>`,
      diaper: select(
        "kind",
        "尿布类型",
        [
          ["wet", "尿湿"],
          ["stool", "排便"],
          ["mixed", "混合"],
        ],
        p.kind || "wet",
      ),
      temp: `${field("value", "体温读数（℃）", "number", p.value || "", 'min="30" max="45" step="0.1" required placeholder="填写实际读数"')}${select(
        "method",
        "测量方式",
        [
          ["axillary", "腋温"],
          ["ear", "耳温"],
          ["forehead", "额温"],
        ],
        p.method || "axillary",
      )}`,
      food: `${field("name", "辅食名称", "text", p.name || "", 'required placeholder="填写本次辅食名称"')}${field("amount", "数量（g，选填）", "number", p.amount || "", 'min="0" max="2000"')}${note("reaction", "备注", p.reaction || "")}`,
      other: note("text", "照护记录", p.text || "", "填写想记下的事"),
    };
    $("#record-fields").innerHTML = fields[type];
    $("[name=type]").value = type;
    $("#record-types")
      .querySelectorAll("button")
      .forEach((b) => b.classList.toggle("active", b.dataset.type === type));
    if (type === "feeding") {
      const feeding = () => {
        $("#feeding-fields").innerHTML =
          $("[name=method]").value === "bottle"
            ? field(
                "amount",
                "本次奶量（ml）",
                "number",
                p.amount || 120,
                'min="1" max="2000" required',
              )
            : `<div class="form-grid">${field("duration", "时长（分钟）", "number", p.duration || 15, 'min="1" max="600" required')}${select(
                "side",
                "哺乳侧",
                [
                  ["L", "左侧"],
                  ["R", "右侧"],
                  ["LR", "双侧"],
                ],
                p.side || "L",
              )}</div>`;
      };
      $("[name=method]").onchange = feeding;
      feeding();
    }
  };
  $("#record-types")
    .querySelectorAll("button")
    .forEach((b) => (b.onclick = () => paint(b.dataset.type)));
  paint(defaultType);
}
function queueKey() {
  return "fh_queue_" + state.me.openid;
}
function pendingRecords() {
  try {
    return JSON.parse(localStorage.getItem(queueKey()) || "[]");
  } catch {
    return [];
  }
}
function withPendingRecords(records) {
  const merged = new Map(records.map((r) => [r.id, r]));
  for (const item of pendingRecords()) {
    const r = item.record;
    if (r.familyId !== state.familyId || r.babyId !== state.babyId) continue;
    merged.delete(r.id);
    if (!r.isDeleted && new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Shanghai" }).format(new Date(r.occurredAt)) === state.date)
      merged.set(r.id, { ...r, pending: true, syncError: item.syncError || "" });
  }
  return [...merged.values()].sort((a, b) => b.occurredAt - a.occurredAt);
}
function enqueueRecord(record) {
  const rows = pendingRecords().filter((x) =>
    x.record.id !== record.id || flush.activeIds?.has(record.id),
  );
  rows.push({ requestId: uuid(), record });
  localStorage.setItem(queueKey(), JSON.stringify(rows));
  clearTimeout(flush.timer);
  flush.timer = setTimeout(flush, 1500);
}
async function undoRecord(record) {
  const items = pendingRecords();
  const pending = items.find((x) => x.record.id === record.id);
  if (pending && !flush.activeIds?.has(record.id)) {
    localStorage.setItem(
      queueKey(),
      JSON.stringify(items.filter((x) => x.record.id !== record.id)),
    );
    toast("已撤销记录");
    return;
  }
  enqueueRecord({ ...record, isDeleted: true, updatedAt: Date.now() });
  toast("已撤销，将同步删除状态");
  flush();
}
async function flush() {
  if (flush.busy || !state.token || !state.me || !navigator.onLine) return;
  flush.busy = true;
  let changed = false;
  const owner = state.me.openid,
    token = state.token,
    key = queueKey();
  const stillCurrent = () =>
    state.me?.openid === owner && state.token === token;
  try {
    for (const item of JSON.parse(localStorage.getItem(key) || "[]")) {
      if (!stillCurrent()) break;
      if (!JSON.parse(localStorage.getItem(key) || "[]").some((x) => x.requestId === item.requestId)) continue;
      if (item.syncError) continue;
      flush.activeIds = new Set([item.record.id]);
      let out;
      try {
        out = await api("/records/batch", "POST", {
          familyId: item.record.familyId,
          babyId: item.record.babyId,
          requestId: item.requestId,
          records: [item.record],
        });
      } catch (err) {
        if (![400, 403, 404, 409, 422].includes(err.status)) throw err;
        const rows = JSON.parse(localStorage.getItem(key) || "[]");
        const rejected = rows.find((x) => x.requestId === item.requestId);
        if (rejected) rejected.syncError = err.message;
        localStorage.setItem(key, JSON.stringify(rows));
        if (stillCurrent()) toast(err.message + "；记录仍保留在本机");
        continue;
      }
      const list = JSON.parse(localStorage.getItem(key) || "[]").filter(
        (x) => x.requestId !== item.requestId,
      );
      localStorage.setItem(key, JSON.stringify(list));
      changed = true;
      if (out.skippedIds?.length) toast("相近时间已有同类记录，已自动合并");
      if (out.rejectedIds?.length) toast("记录同步被拒绝，请核对家庭权限");
    }
  } catch (err) {
    flush.retry = (flush.retry || 0) + 1;
    if (stillCurrent() && flush.retry <= 5)
      flush.timer = setTimeout(flush, Math.min(2 ** flush.retry * 1000, 30000));
  } finally {
    flush.busy = false;
    flush.activeIds = null;
    if (changed && stillCurrent()) {
      flush.retry = 0;
      try {
        await refresh();
      } catch {}
    }
  }
}
function familyForm() {
  modal(
    "创建一个家庭",
    `${field("name", "家庭名称", "text", "", 'required placeholder="填写家庭名称"')}${field("nickname", "你的家庭称呼", "text", "", 'required placeholder="家人怎样称呼你"')}${field("babyName", "宝宝称呼", "text", "", 'required placeholder="填写宝宝称呼"')}${field("birthday", "宝宝生日", "date", "", `required max="${today()}"`)}<label class="check-label"><input name="consent" type="checkbox" required><span>我同意为家庭协作保存宝宝称呼与生日，并向获准加入的家人展示。</span></label>`,
    async (data) => {
      const out = await api("/families", "POST", {
        name: data.name,
        nickname: data.nickname,
        baby: { name: data.babyName, birthday: data.birthday },
        consent: true,
      });
      state.familyId = out.familyId;
      state.babyId = out.babyId;
      await loadMe();
      toast("家庭已建立");
    },
    "建立家庭",
  );
}
function babyForm(edit = false) {
  const b = edit ? baby() : null;
  modal(
    edit ? "编辑宝宝档案" : "新增宝宝",
    `${field("name", "宝宝称呼", "text", b?.name || "", 'required placeholder="填写宝宝称呼"')}${field("birthday", "宝宝生日", "date", b?.birthday || "", `required max="${today()}"`)}<label class="check-label"><input type="checkbox" name="consent" required><span>同意保存宝宝称呼与生日，用于家庭协作。</span></label>`,
    async (data) => {
      const out = await api(
        "/babies" + (b ? "/" + b.id : ""),
        b ? "PUT" : "POST",
        { familyId: state.familyId, ...data, consent: true },
      );
      if (!b) state.babyId = out.id;
      toast("档案已保存");
    },
  );
}
function joinForm() {
  modal(
    "用宝宝码加入家庭",
    `${field("code", "6 位宝宝码", "text", "", 'required maxlength="6" pattern="[0-9]{6}" placeholder="填写管理员发来的宝宝码"')}${field("nickname", "你的家庭称呼", "text", "", 'required placeholder="家人怎样称呼你"')}<p class="help">提交申请后，需要管理员审批才能查看家庭内容。</p>`,
    async (data) => {
      const preview = await api("/invites/preview?code=" + data.code);
      await api("/families/join", "POST", {
        ...data,
        familyId: preview.familyId,
      });
      toast("加入申请已提交");
      await loadMe();
    },
    "申请加入",
  );
}
function todoForm() {
  modal(
    "指派一件待办",
    `${field("content", "要交代的事", "text", "", 'required maxlength="200" placeholder="填写这次要完成的事"')}${select("assigneeOpenid", "责任人", personOptions(), state.me.openid)}<div class="form-grid">${field("dueDate", "截止日期", "date", today(), "required")}${field("dueTime", "截止时间", "time", time(Date.now() + 3600000), "required")}</div>`,
    async (data) => {
      await api("/todos/assign", "POST", {
        ...context(),
        content: data.content,
        assigneeOpenid: data.assigneeOpenid,
        dueAt: new Date(`${data.dueDate}T${data.dueTime}:00+08:00`).getTime(),
      });
      toast("待办已指派");
    },
  );
}
function allSessions() {
  return [
    ...day().sessions,
    ...(state.page === "classes" && Array.isArray(state.extra)
      ? state.extra
      : []),
  ];
}
function sessionForm(s) {
  modal(
    "记录这一节课",
    `<div class="class-card" style="margin-bottom:22px"><b>${e(s.name)}</b><p class="small">${e(s.dueDate)} · ${e(s.startTime)}–${e(s.endTime)}</p></div>${select(
      "status",
      "到课情况",
      [
        ["attended", "已上课"],
        ["leave", "请假"],
        ["absent", "缺勤"],
      ],
      s.status === "pending" ? "attended" : s.status,
    )}${note("note", "本节课学了什么", s.note || "", "填写课堂内容或孩子的客观表现（选填）")}<label class="field"><span>作品图（选填，JPG / PNG）</span><input type="file" name="images" accept="image/jpeg,image/png" multiple></label>${s.workImageUrls?.length ? `<div class="images">${s.workImageUrls.map((u) => `<img src="${e(u)}" alt="已有作品图">`).join("")}</div>` : ""}<p class="help">记录只对家庭成员可见，不对表现打分。</p>`,
    async (data, fd) => {
      const files = fd.getAll("images").filter((f) => f.size > 0);
      if (files.length + (s.workImageUrls || []).length > 9)
        throw new Error("最多保存 9 张作品图");
      const urls = [...(s.workImageUrls || [])];
      for (const file of files) {
        if (file.size > 5 * 1024 * 1024) throw new Error("图片需小于 5 MB");
        const form = new FormData();
        form.append("familyId", state.familyId);
        form.append("file", file);
        const res = await fetch("/api/uploads", {
          method: "POST",
          headers: { Authorization: "Bearer " + state.token },
          body: form,
        });
        const out = await res.json();
        if (out.code !== 0) throw new Error(out.message);
        urls.push(out.data.path);
      }
      await api("/class-sessions/" + s.sessionId + "/record", "POST", {
        ...context(),
        status: data.status,
        note: data.note,
        workImageUrls: urls,
      });
      toast("课时记录已保存");
    },
  );
}
async function generateHandover() {
  if (!writable()) {
    navigate("handover");
    return;
  }
  modal(
    "生成交班卡",
    `${select("shift", "选择班次", [
      ["", "最近一个已结束的班次"],
      ["night", "夜班 · 00:00–06:00"],
      ["morning", "早班 · 06:00–12:00"],
      ["noon", "中班 · 12:00–18:00"],
      ["evening", "晚班 · 18:00–24:00"],
      ["custom", "自定义时间窗"],
    ])}<div id="custom-window"></div><p class="help">按记录自动汇总奶量、睡眠、尿布与照护事项。提示仅反映已记录的数据。</p>`,
    async (data) => {
      const payload = { ...context(), shift: data.shift };
      if (data.shift === "custom") {
        payload.windowStart = new Date(data.windowStart + "+08:00").getTime();
        payload.windowEnd = new Date(data.windowEnd + "+08:00").getTime();
      }
      await api("/handovers/generate", "POST", payload);
      state.page = "handover";
      toast("交班卡已生成");
    },
    "生成卡片",
  );
  $("[name=shift]").onchange = () => {
    $("#custom-window").innerHTML =
      $("[name=shift]").value === "custom"
        ? `${field("windowStart", "开始时间", "datetime-local", "", "required")}${field("windowEnd", "结束时间", "datetime-local", "", "required")}`
        : "";
  };
}
function confirmAction(title, text, fn) {
  modal(
    title,
    `<p style="line-height:2;font-size:13px">${e(text)}</p>`,
    async () => {
      await fn();
      toast("操作已完成");
    },
    "确认",
  );
}
function bindEvents() {
  document
    .querySelectorAll("[data-nav]")
    .forEach((b) => (b.onclick = () => navigate(b.dataset.nav)));
  document
    .querySelectorAll("[data-act]")
    .forEach(
      (b) =>
        (b.onclick = () =>
          action(b.dataset.act, b.dataset).catch((err) => toast(err.message))),
    );
  $("#baby-select").onchange = async (ev) => {
    state.babyId = ev.target.value;
    await refresh();
  };
  $("#timeline-date")?.addEventListener("change", async (ev) => {
    state.date = ev.target.value;
    await navigate("record");
  });
  document.querySelectorAll("[data-filter]").forEach(
    (b) =>
      (b.onclick = () => {
        state.filter = b.dataset.filter;
        render();
      }),
  );
  bindLegal();
}
async function action(a, d = {}) {
  const p = state.items.find((x) => x.id === d.id);
  switch (a) {
    case "record":
      recordForm();
      break;
    case "refresh":
      await refresh();
      toast("已更新家庭数据");
      break;
    case "theme":
      document.body.classList.toggle("dark");
      localStorage.setItem("fh_dark", document.body.classList.contains("dark"));
      break;
    case "large":
      document.body.classList.toggle("large");
      break;
    case "logout":
      logout();
      break;
    case "new-plan":
      planForm();
      break;
    case "edit-plan":
      planForm(p);
      break;
    case "toggle-plan":
      await api("/care-plans/" + p.id, "PUT", {
        ...context(),
        ...p,
        enabled: !p.enabled,
      });
      await refresh();
      break;
    case "delete-plan":
      confirmAction(
        "删除这个计划？",
        "历史完成记录会保留，今天的待完成清单不再显示。",
        () => api("/care-plans/" + p.id + qs(), "DELETE"),
      );
      break;
    case "complete-plan":
    case "skip-plan":
      await api(
        "/care-plan-logs/" +
          d.id +
          "/" +
          (a === "complete-plan" ? "complete" : "skip"),
        "POST",
        context(),
      );
      toast(a === "complete-plan" ? "这件小事，完成了" : "已记录跳过");
      await refresh();
      break;
    case "yesterday": {
      const t = new Date(today() + "T12:00:00+08:00");
      t.setDate(t.getDate() - 1);
      const date = new Intl.DateTimeFormat("en-CA", {
        timeZone: "Asia/Shanghai",
      }).format(t);
      const out = await api("/care-plan-logs/today" + qs({ date }));
      modal("补记昨天的照护事项", planRows(out.items), null);
      $("#modal")
        .querySelectorAll("[data-act]")
        .forEach(
          (b) =>
            (b.onclick = async () => {
              try {
                await api(
                  "/care-plan-logs/" +
                    b.dataset.id +
                    "/" +
                    (b.dataset.act === "complete-plan" ? "complete" : "skip"),
                  "POST",
                  context(),
                );
                $("#modal").close();
                toast("已补记");
                await refresh();
              } catch (err) {
                toast(err.message);
              }
            }),
        );
      break;
    }
    case "new-class":
      classForm();
      break;
    case "edit-class":
      classForm(p);
      break;
    case "toggle-class":
      await api("/interest-classes/" + p.id, "PUT", {
        ...context(),
        ...p,
        enabled: !p.enabled,
      });
      await refresh();
      break;
    case "delete-class":
      confirmAction("删除这门课程？", "历史课时与成长记录会保留。", () =>
        api("/interest-classes/" + p.id + qs(), "DELETE"),
      );
      break;
    case "pickup": {
      const s = allSessions().find((x) => x.sessionId === d.id);
      const who = d.type === "send" ? s.senderOpenid : s.pickerOpenid;
      if (who && who !== state.me.openid)
        throw new Error("已有家人认领，请先和对方确认");
      await api("/class-sessions/" + d.id + "/pickup", "POST", {
        ...context(),
        type: d.type,
        cancel: who === state.me.openid,
      });
      toast(who ? "已取消认领" : "接送责任已认领");
      await refresh();
      break;
    }
    case "session":
      sessionForm(allSessions().find((x) => x.sessionId === d.id));
      break;
    case "generate-handover":
      generateHandover();
      break;
    case "new-todo":
      todoForm();
      break;
    case "claim-todo":
    case "complete-todo":
      await api(
        "/todos/" + d.id + "/" + (a === "claim-todo" ? "claim" : "complete"),
        "POST",
        context(),
      );
      await refresh();
      toast("待办状态已更新");
      break;
    case "edit-record":
      recordForm(p);
      break;
    case "delete-record":
      confirmAction(
        "删除这条记录？",
        "删除状态会同步给家人，操作留痕将保留。",
        () => p.pending ? undoRecord(p) :
          api("/records/" + p.id, "PUT", {
            ...context(),
            isDeleted: true,
            updatedAt: Math.max(Date.now(), p.updatedAt + 1),
          }),
      );
      break;
    case "revisions": {
      const rows = (await api("/records/" + d.id + "/revisions" + qs())).items;
      modal(
        "最近修改留痕",
        rows.length
          ? rows
              .map(
                (r) =>
                  `<div class="list-row"><b>${e(r.changedByName || "家人")}</b><p class="small">${formatDateTime(r.at)}</p><pre class="export-pre">${e(JSON.stringify(r.diff, null, 2))}</pre></div>`,
              )
              .join("")
          : empty("这条记录还没有修改"),
        null,
      );
      break;
    }
    case "more-records": {
      state.recordPage = (state.recordPage || 1) + 1;
      const rows = (
        await api("/records" + qs({ date: state.date, page: state.recordPage }))
      ).items;
      state.items.push(...rows);
      render();
      if (!rows.length) toast("没有更早的记录了");
      break;
    }
    case "new-baby":
      babyForm();
      break;
    case "edit-baby":
      babyForm(true);
      break;
    case "invite":
      modal(
        "邀请家人一起照顾",
        `${select("role", "邀请角色", [
          ["recorder", "记录者 · 可记录与协作"],
          ["viewer", "只读成员 · 查看今日安排"],
        ])}<p class="help">宝宝码有效期 24 小时，加入申请需经管理员审批。生成新码会使旧码失效。</p>`,
        async (data) => {
          const out = await api(
            "/families/" + state.familyId + "/invite",
            "POST",
            { familyId: state.familyId, ...data },
          );
          setTimeout(
            () =>
              modal(
                "把宝宝码交给家人",
                `<p class="small">${e(state.boot.family.name)} · ${roles[out.role]}</p><div class="code">${e(out.code)}</div><p class="help">有效期 24 小时。对方在小程序输入宝宝码申请加入。</p>`,
                null,
              ),
            50,
          );
        },
        "生成宝宝码",
      );
      break;
    case "approve":
    case "reject": {
      const m = state.boot.pendingMembers.find((m) => m.id === d.id);
      await api("/members/" + d.id + "/approve", "POST", {
        familyId: state.familyId,
        approve: a === "approve",
        role: m.role,
      });
      await refresh();
      toast("申请已处理");
      break;
    }
    case "member-role": {
      const m = state.boot.members.find((m) => m.id === d.id);
      modal(
        "管理 " + m.nickname,
        `${select(
          "role",
          "家庭权限",
          [
            ["recorder", "记录者"],
            ["viewer", "只读成员"],
          ],
          m.role,
        )}<label class="check-label"><input type="checkbox" name="remove"><span>移除此成员的家庭访问权限</span></label>${state.boot.family.isOwner ? '<label class="check-label"><input type="checkbox" name="transfer"><span>将家庭创建者身份转让给此成员</span></label>' : ""}`,
        async (data) => {
          if (data.transfer) {
            await api("/families/" + state.familyId + "/transfer", "POST", {
              familyId: state.familyId,
              memberId: m.id,
            });
          } else {
            await api("/members/" + m.id + "/role", "PUT", {
              familyId: state.familyId,
              role: data.role,
              remove: !!data.remove,
            });
          }
          toast("成员权限已更新");
        },
      );
      break;
    }
    case "nickname":
      modal(
        "修改家庭称呼",
        field(
          "nickname",
          "家人怎样称呼你",
          "text",
          memberName(state.me.openid),
          'required maxlength="32"',
        ),
        async (data) => {
          await api("/me/nickname", "PUT", {
            familyId: state.familyId,
            ...data,
          });
          toast("称呼已更新");
        },
      );
      break;
    case "rename-family":
      modal(
        "修改家庭名称",
        field(
          "name",
          "家庭名称",
          "text",
          state.boot.family.name,
          'required maxlength="64"',
        ),
        (data) =>
          api("/families/" + state.familyId, "PUT", {
            familyId: state.familyId,
            ...data,
          }),
      );
      break;
    case "switch-family":
      await loadMe();
      modal(
        "切换家庭",
        select(
          "family",
          "选择家庭",
          state.me.families.map((f) => [f.id, f.name]),
          state.familyId,
        ),
        async (data) => {
          state.familyId = data.family;
          state.babyId = "";
          state.page = "home";
        },
      );
      break;
    case "export": {
      const out = await api("/export/build", "POST", {
        ...context(),
        type: d.type,
      });
      modal(
        out.title,
        `<pre class="export-pre">${e(out.plain)}</pre>${
          out.sections.flatMap((s) => s.images || []).length
            ? `<div class="images">${out.sections
                .flatMap((s) => s.images || [])
                .map((u) => `<img src="${e(u)}" alt="作品图">`)
                .join("")}</div>`
            : ""
        }<div class="actions"><button type="button" class="button secondary" id="csv-download">下载 CSV</button><button type="button" class="button secondary" id="print-export">打印 / 保存 PDF</button></div>`,
        null,
      );
      $("#csv-download").onclick = () =>
        download(out.title + ".csv", out.csv, "text/csv;charset=utf-8");
      $("#print-export").onclick = () => window.print();
      break;
    }
    case "dissolve":
      confirmAction(
        "解散这个家庭？",
        "家庭将进入 30 天回收站，成员暂时无法访问。期间可由创建者恢复。",
        async () => {
          await api("/families/" + state.familyId + qs(), "DELETE");
          state.familyId = "";
          await loadMe();
        },
      );
      break;
    case "leave":
      confirmAction(
        "退出这个家庭？",
        "退出后将无法查看家庭记录，已有照护记录仍为家庭保留。",
        async () => {
          await api("/families/" + state.familyId + "/leave", "POST", {
            familyId: state.familyId,
          });
          state.familyId = "";
          await loadMe();
        },
      );
      break;
    case "trash": {
      const trash = await api("/privacy/trash");
      const receipts = (await api("/privacy/receipts")).items;
      modal(
        "回收站与删除回执",
        `${trash.families.map((f) => `<div class="list-row spread"><div>${e(f.name)}<p class="small">解散于 ${formatDateTime(f.dissolveAt)}</p></div><button type="button" class="button soft small" data-restore="${f.id}">恢复</button></div>`).join("") || empty("回收站是空的")}${receipts.map((r) => `<p class="small">${e(r.familyName)} · ${formatDateTime(r.deletedAt)} 已彻底删除</p>`).join("")}`,
        null,
      );
      document.querySelectorAll("[data-restore]").forEach(
        (b) =>
          (b.onclick = async () => {
            await api(
              "/families/" + b.dataset.restore + "/restore",
              "POST",
              {},
            );
            state.familyId = b.dataset.restore;
            $("#modal").close();
            await loadMe();
            await refresh();
          }),
      );
      break;
    }
  }
}
function download(name, content, type) {
  const u = URL.createObjectURL(new Blob([content], { type }));
  const a = document.createElement("a");
  a.href = u;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(u), 1000);
}
function logout() {
  state.token = "";
  state.boot = null;
  state.familyId = "";
  state.babyId = "";
  state.me = null;
  localStorage.removeItem("fh_token");
  localStorage.removeItem("fh_family");
  localStorage.removeItem("fh_baby");
  renderLogin();
}
function bindLegal() {
  document.querySelectorAll("[data-legal]").forEach(
    (a) =>
      (a.onclick = (event) => {
        event.preventDefault();
        const privacy = a.dataset.legal === "privacy";
        modal(
          privacy ? "隐私政策" : "用户协议",
          `<div class="export-pre">${e(
            privacy
              ? `我们仅为家庭照护协作处理你主动填写的信息：微信身份标识、家庭成员称呼、宝宝称呼和生日、照护记录、计划、课程及作品图。\n\n若配置微信流量主，微信小程序的时间轴和我的页面展示官方 Banner 广告，不将宝宝资料、照护记录或联系人作为广告定向参数提交。

信息仅对经审批加入的家庭成员开放。记录者可以新增记录和协作，只读成员仅查看今日安排与摘要。照片及宝宝资料的填写由你主动确认，不默认授权。\n\n服务使用微信登录、内容安全与一次性订阅消息能力，相关数据会为完成这些功能提交给微信平台。不出售家庭数据，不提供公开社区。\n\n家庭解散后保存 30 天供创建者恢复，期满清理并提供删除回执。你可在家庭页面退出家庭，在档案设置查看回收站。\n\n部署者应在上线前填写服务主体、联系方式、服务器所在地、留存政策和第三方能力清单。当前为本地开发版本。`
              : `共育提供家庭自行填写的照护计划、照护记录、交班摘要、课程日程与接送协作。请确保你有权为宝宝建立档案并邀请家庭成员。\n\n所有事项、课程资料与课堂描述由家庭自行填写。系统按确定性规则整理数据，不提供诊疗、用药、课程购买、机构排名或能力评分。\n\n提醒依赖用户的一次性订阅授权与剩余额度，不保证送达。请以主动查看今日清单为主。\n\n请妥善保管邀请宝宝码，及时审批和撤销成员权限。你可以导出自己的家庭数据，家庭解散后提供 30 天恢复期。\n\n本版本为开发与验证用途，上线前由实际服务运营者完善服务主体与联系信息。`,
          )}</div>`,
          null,
        );
      }),
  );
}
async function start() {
  if (localStorage.getItem("fh_dark") === "true")
    document.body.classList.add("dark");
  try {
    state.config = await api("/config", "GET", undefined, { login: true });
    if (!state.token) {
      renderLogin();
      return;
    }
    await loadMe();
    await refresh();
    flush();
  } catch (err) {
    if (!state.token) {
      renderLogin();
    } else {
      toast(err.message);
      const cached = localStorage.getItem("fh_cache_" + state.me?.openid);
      if (cached && !err.status && JSON.parse(cached).date === today()) {
        state.boot = JSON.parse(cached);
        state.page = "home";
        render();
      } else {
        $("#app").innerHTML =
          '<div class="loading">服务暂时无法连接。请刷新重试。</div>';
      }
    }
  }
}
window.addEventListener("online", () => {
  flush();
  toast("网络已恢复，正在同步");
});
window.addEventListener("offline", () =>
  toast("暂时离线，新记录仍可保存到本机"),
);
start();
