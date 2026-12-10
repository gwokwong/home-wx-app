const { load } = require("../../utils/page");
const { request, scope, toast, subscribe, inviteQRCode } = require("../../utils/api");
const { roleNames, theme, datetime } = require("../../utils/data");
Page({
  data: { theme: theme(), members: [], pending: [], logs: [] },
  onShow() {
    this.refresh();
  },
  onPullDownRefresh() {
    this.refresh();
  },
  async refresh() {
    const boot = await load(this);
    if (!boot) return;
    this.setData({
      members: boot.members.map((m) => ({
        ...m,
        roleName: roleNames[m.role],
        initial: m.nickname[0] || "家",
      })),
      pending: boot.pendingMembers.map((m) => ({
        ...m,
        roleName: roleNames[m.role],
      })),
    });
    if (this.data.isAdmin) {
      try {
        const out = await request("/op-logs", "GET", scope());
        this.setData({
          logs: out.items.slice(0, 12).map((l) => ({
            ...l,
            atText: datetime(l.at),
            actionText: actionText(l.action),
          })),
        });
      } catch (err) {
        toast(err.message);
      }
    }
  },
  invite() {
    wx.showActionSheet({
      itemList: ["记录者 · 可记录与协作", "只读成员 · 查看今日安排"],
      success: async (res) => {
        try {
          const g = getApp().globalData;
          const out = await request(
            "/families/" + g.familyId + "/invite",
            "POST",
            scope({ role: res.tapIndex === 0 ? "recorder" : "viewer" }),
          );
          this.setData({
            inviteCode: out.code,
            inviteRole: roleNames[out.role],
          });
        } catch (err) {
          toast(err.message);
        }
      },
    });
  },
  onShareAppMessage() {
    const code = this.data.inviteCode;
    return {
      title: code ? "邀请你加入家庭，一起照顾与交接" : "共育 · 家庭照护协作",
      path: "/pages/setup/index" + (code ? "?code=" + encodeURIComponent(code) : ""),
    };
  },
  async qrCode() {
    if (!this.data.inviteCode || this.data.qrBusy) return;
    this.setData({ qrBusy: true });
    try {
      const file = await inviteQRCode(this.data.inviteCode);
      wx.previewImage({ current: file, urls: [file] });
    } catch (err) { toast(err.message); }
    finally { this.setData({ qrBusy: false }); }
  },
  async enableJoinNotice() {
    const out = await subscribe("join_request", true);
    toast(out.accepted ? "已开启一次加入申请提醒" : out.configured ? "未获得提醒授权，可在家庭页查看申请" : "加入申请提醒尚未配置");
  },
  copy() {
    wx.setClipboardData({ data: this.data.inviteCode });
  },
  closeCode() {
    this.setData({ inviteCode: "" });
  },
  approve(e) {
    const m = this.data.pending.find(
      (x) => x.id === e.currentTarget.dataset.id,
    );
    request(
      "/members/" + m.id + "/approve",
      "POST",
      scope({
        approve: e.currentTarget.dataset.approve === "yes",
        role: m.role,
      }),
    )
      .then(() => {
        toast("申请已处理");
        this.refresh();
      })
      .catch((err) => toast(err.message));
  },
  manage(e) {
    const m = this.data.members.find(
      (x) => x.id === e.currentTarget.dataset.id,
    );
    const self = m.openid === getApp().globalData.openid;
    if (self) {
      this.nickname();
      return;
    }
    if (!this.data.isAdmin) return;
    const choices = ["设为记录者", "设为只读成员", "移除此成员"];
    if (this.data.boot.family.isOwner) choices.push("转让家庭创建者");
    wx.showActionSheet({
      itemList: choices,
      success: (res) => {
        const run = async () => {
          if (res.tapIndex === 3) {
            await request(
              "/families/" + getApp().globalData.familyId + "/transfer",
              "POST",
              scope({ memberId: m.id }),
            );
          } else {
            await request(
              "/members/" + m.id + "/role",
              "PUT",
              scope({
                role: res.tapIndex === 1 ? "viewer" : "recorder",
                remove: res.tapIndex === 2,
              }),
            );
          }
          this.refresh();
        };
        if (res.tapIndex >= 2) {
          wx.showModal({
            title: choices[res.tapIndex] + "？",
            content: "此操作会改变家庭访问权限。",
            success: (r) => {
              if (r.confirm) run().catch((err) => toast(err.message));
            },
          });
        } else run().catch((err) => toast(err.message));
      },
    });
  },
  nickname() {
    wx.showModal({
      title: "修改家庭称呼",
      editable: true,
      placeholderText: "家人怎样称呼你",
      success: async (r) => {
        if (!r.confirm) return;
        try {
          await request("/me/nickname", "PUT", scope({ nickname: r.content }));
          this.refresh();
        } catch (err) {
          toast(err.message);
        }
      },
    });
  },
  newBaby() {
    wx.navigateTo({ url: "/pages/editor/index?kind=baby" });
  },
  editBaby() {
    wx.navigateTo({
      url: "/pages/editor/index?kind=baby&id=" + this.data.baby.id,
    });
  },
  join() {
    wx.navigateTo({ url: "/pages/setup/index?join=1" });
  },
  async switchFamily() {
    try {
      const out = await request("/me");
      wx.showActionSheet({
        itemList: out.families.map((f) => f.name),
        success: (r) => {
          getApp().globalData.familyId = out.families[r.tapIndex].id;
          getApp().globalData.babyId = "";
          this.refresh();
        },
      });
    } catch (err) {
      toast(err.message);
    }
  },
  rename() {
    wx.showModal({
      title: "修改家庭名称",
      editable: true,
      placeholderText: "填写家庭名称",
      success: async (r) => {
        if (!r.confirm) return;
        try {
          await request(
            "/families/" + getApp().globalData.familyId,
            "PUT",
            scope({ name: r.content }),
          );
          this.refresh();
        } catch (err) {
          toast(err.message);
        }
      },
    });
  },
});
function actionText(a) {
  if (a.includes("care-plan")) return "更新了照护计划";
  if (a.includes("class-session")) return "更新了接送或课时";
  if (a.includes("interest-class")) return "更新了课程安排";
  if (a.includes("record")) return "更新了照护记录";
  if (a.includes("handover")) return "生成了交班卡";
  if (a.includes("todo")) return "更新了家庭待办";
  if (a.includes("member")) return "更新了成员权限";
  return "完成了一次家庭操作";
}
