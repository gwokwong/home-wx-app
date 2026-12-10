const { request, toast, subscribe } = require("../../utils/api");
const { theme, today, roleNames } = require("../../utils/data");
const { invitationCode } = require("../../utils/invite");
Page({
  data: {
    theme: theme(),
    mode: "login",
    consent: false,
    name: "",
    nickname: "",
    babyName: "",
    birthday: "",
    code: "",
    demoUser: "mom",
    today: today(),
    error: "",
    busy: false,
    preview: null,
    joinStatus: "",
  },
  async onLoad(options) {
    const code = invitationCode(options);
    this.noticeFamily = options.familyId || "";
    this.noticeKind = options.notice || "";
    await getApp().ready;
    const g = getApp().globalData;
    this.setData({
      demo: g.config.demo,
      code,
      mode: !g.token ? "login" : code ? "join" : options.baby
        ? "baby"
        : options.join
          ? "join"
          : "family",
      pending: getApp().globalData.pending || [],
    });
    if (g.token && code) await this.previewInvite();
    else if (g.token && this.noticeFamily) await this.refresh();
  },
  input(e) {
    const field = e.currentTarget.dataset.field;
    this.setData({ [field]: e.detail.value, ...(field === "code" ? { preview: null, joinStatus: "" } : {}) });
  },
  changeConsent(e) {
    this.setData({ consent: e.detail.value.length > 0 });
  },
  mode(e) {
    this.setData({
      mode: e.currentTarget.dataset.mode,
      error: "",
      consent: false,
    });
  },
  user(e) {
    this.setData({ demoUser: e.currentTarget.dataset.user });
  },
  async login() {
    if (this.data.busy) return;
    if (!this.data.consent) {
      toast("请先阅读并同意协议");
      return;
    }
    this.setData({ busy: true, error: "" });
    try {
      const app = getApp();
      await app.login(this.data.demoUser);
      if (this.data.code) {
        this.setData({ mode: "join" });
        await this.previewInvite();
        return;
      }
      if (this.noticeFamily) {
        await this.refresh();
        return;
      }
      if (this.data.demo && this.data.demoUser === "mom") {
        const me = await request("/me");
        if (!me.families.length) await request("/demo/setup", "POST", {});
      }
      const boot = await app.load();
      if (boot) wx.switchTab({ url: "/pages/home/index" });
      else this.setData({ mode: "family" });
    } catch (err) {
      this.setData({ error: err.message });
    } finally {
      this.setData({ busy: false });
    }
  },
  async save() {
    if (this.data.busy) return;
    this.setData({ busy: true, error: "" });
    try {
      const d = this.data,
        g = getApp().globalData;
      if (d.mode === "join") {
        if (!d.preview || d.preview.code !== d.code) {
          await this.previewInvite();
          return;
        }
        if (!d.nickname.trim()) throw new Error("请填写家庭称呼");
        const code = d.code, preview = d.preview, nickname = d.nickname, owner = g.openid;
        await subscribe("join_result");
        if (getApp().globalData !== g || g.openid !== owner || this.data.code !== code)
          throw new Error("登录身份或邀请已变化，请重新确认");
        const result = await request("/families/join", "POST", {
          familyId: preview.familyId,
          code,
          nickname,
        });
        this.noticeFamily = preview.familyId;
        wx.setStorageSync("fh_join_" + g.openid, { familyId: this.noticeFamily });
        this.setData({ joinStatus: result.status === "active" ? "你已经是该家庭成员，可以刷新进入。" : "申请已提交，等待管理员审批。可在下方开启审批结果提醒。" });
        toast(result.status === "active" ? "你已经是该家庭成员" : "申请已提交，等待审批");
        return;
      }
      if (!d.consent) throw new Error("请确认宝宝信息授权");
      if (!d.babyName.trim() || !d.birthday)
        throw new Error("请填写宝宝称呼与生日");
      if (d.mode === "baby") {
        const b = await request("/babies", "POST", {
          familyId: g.familyId,
          name: d.babyName,
          birthday: d.birthday,
          consent: true,
        });
        g.babyId = b.id;
      } else {
        if (!d.name.trim()) throw new Error("请填写家庭名称");
        const out = await request("/families", "POST", {
          name: d.name,
          nickname: d.nickname,
          baby: { name: d.babyName, birthday: d.birthday },
          consent: true,
        });
        g.familyId = out.familyId;
        g.babyId = out.babyId;
      }
      wx.switchTab({ url: "/pages/home/index" });
    } catch (err) {
      this.setData({ error: err.message });
    } finally {
      this.setData({ busy: false });
    }
  },
  async refresh() {
    try {
      const g = getApp().globalData;
      if (!g.token) return;
      const family = this.noticeFamily || wx.getStorageSync("fh_join_" + g.openid)?.familyId;
      if (family) {
        const out = await request("/families/join-status", "GET", { familyId: family });
        if (out.status === "active") {
          g.familyId = family;
          g.babyId = "";
          wx.removeStorageSync("fh_join_" + g.openid);
          if (await getApp().load()) wx.switchTab({ url: this.noticeKind === "join_request" ? "/pages/family/index" : "/pages/home/index" });
          return;
        }
        const me = await request("/me");
        this.setData({ mode: "join", pending: me.pending, joinStatus: out.status === "pending" ? "申请正在等待管理员审批。" : "申请未通过或成员资格已撤销，请联系管理员。" });
        return;
      }
      if (await getApp().load()) wx.switchTab({ url: "/pages/home/index" });
      else toast("尚无已审批的家庭");
    } catch (err) {
      toast(err.message);
    }
  },
  async previewInvite() {
    try {
      const code = this.data.code;
      if (!/^\d{6}$/.test(code)) throw new Error("请输入 6 位宝宝码");
      const preview = await request("/invites/preview", "GET", { code });
      if (this.data.code !== code) return;
      this.setData({ preview: { ...preview, code, roleName: roleNames[preview.role] }, error: "" });
    } catch (err) { this.setData({ preview: null, error: err.message }); }
  },
  scan() {
    wx.scanCode({
      scanType: ["wxCode", "qrCode"],
      success: async (out) => {
        const code = invitationCode(out);
        if (!code) return toast("未识别到有效宝宝码，请扫描共育邀请小程序码");
        this.setData({ code, mode: "join", preview: null, joinStatus: "" });
        await this.previewInvite();
      },
      fail: () => {},
    });
  },
  async enableJoinNotice() {
    const out = await subscribe("join_result", true);
    toast(out.accepted ? "已开启一次审批结果提醒" : out.configured ? "未获得授权，请主动刷新审批状态" : "审批结果提醒尚未配置");
  },
  legal(e) {
    wx.navigateTo({
      url: "/pages/editor/index?kind=" + e.currentTarget.dataset.kind,
    });
  },
  async trash() {
    try {
      const out = await request("/privacy/trash");
      if (out.families.length) {
        wx.showActionSheet({
          itemList: out.families.map((f) => "恢复 " + f.name),
          success: async (r) => {
            try {
              const f = out.families[r.tapIndex];
              await request("/families/" + f.id + "/restore", "POST", {});
              getApp().globalData.familyId = f.id;
              wx.switchTab({ url: "/pages/home/index" });
            } catch (err) {
              toast(err.message);
            }
          },
        });
      } else {
        const receipts = await request("/privacy/receipts");
        wx.showModal({
          title: "回收站与删除回执",
          content: receipts.items.length
            ? receipts.items.map((r) => r.familyName + " 已彻底删除").join("\n")
            : "回收站是空的",
          showCancel: false,
        });
      }
    } catch (err) {
      toast(err.message);
    }
  },
  logout() {
    getApp().logout();
  },
});
