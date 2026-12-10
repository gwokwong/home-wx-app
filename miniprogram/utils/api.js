const config = require("../config");
const { uuid } = require("./data");
function request(path, method = "GET", data = {}, retry = true) {
  return new Promise((resolve, reject) => {
    const app = getApp();
    const owner = app.globalData.openid;
    const payload = method === "GET" ? data : { requestId: uuid(), ...data };
    const identityChanged = () => app.globalData.openid !== owner;
    const rejectIdentity = () => reject(Object.assign(
      new Error("登录身份已变化，请重新操作"), { status: 401 },
    ));
    wx.request({
      url: config.apiBase + "/api" + path,
      method,
      data: payload,
      header: {
        "Content-Type": "application/json",
        Authorization: app.globalData.token
          ? "Bearer " + app.globalData.token
          : "",
      },
      timeout: 20000,
      success: async (res) => {
        if (identityChanged()) return rejectIdentity();
        if (res.statusCode === 401 && retry && app.globalData.token) {
          try {
            await app.login();
            if (identityChanged()) return rejectIdentity();
            resolve(await request(path, method, payload, false));
          } catch (err) {
            reject(err);
          }
          return;
        }
        if (res.statusCode >= 400 || res.data.code !== 0) {
          reject(
            Object.assign(new Error(res.data.message || "服务暂不可用"), {
              status: res.statusCode,
            }),
          );
          return;
        }
        resolve(res.data.data);
      },
      fail: () => reject(new Error("网络未连接，稍后重试")),
    });
  });
}
function scope(extra = {}) {
  const app = getApp();
  return {
    familyId: app.globalData.familyId,
    babyId: app.globalData.babyId,
    ...extra,
  };
}
function upload(filePath) {
  const app = getApp();
  return new Promise((resolve, reject) =>
    wx.uploadFile({
      url: config.apiBase + "/api/uploads",
      filePath,
      name: "file",
      formData: { familyId: app.globalData.familyId },
      header: { Authorization: "Bearer " + app.globalData.token },
      success: (res) => {
        try {
          const out = JSON.parse(res.data);
          if (out.code !== 0) throw new Error(out.message);
          resolve(out.data);
        } catch (err) {
          reject(err);
        }
      },
      fail: () => reject(new Error("图片上传失败")),
    }),
  );
}
function subscribe(kind, force = false) {
  const app = getApp();
  const owner = app.globalData.openid;
  const templates = { ...app.globalData.config?.subscribeTemplates,
    ...app.globalData.boot?.subscribeTemplates };
  const key = (tmpl) => "fh_subscribe_rejected_" + owner + "_" + tmpl;
  const ids = [...new Set((Array.isArray(kind) ? kind : [kind])
    .map((k) => templates[k]).filter((id) => id && (force || !wx.getStorageSync(key(id)))))]
    .slice(0, 3);
  if (!ids.length || !wx.requestSubscribeMessage)
    return Promise.resolve({ accepted: 0, configured: ids.length > 0 });
  return new Promise((resolve) => {
    wx.requestSubscribeMessage({
      tmplIds: ids,
      success: async (res) => {
        if (app.globalData.openid !== owner) return resolve({ accepted: 0 });
        let accepted = 0;
        await Promise.all(ids.map(async (tmpl) => {
          const result = res[tmpl];
          if (!["accept", "reject", "ban"].includes(result)) return;
          wx.setStorageSync(key(tmpl), result !== "accept");
          try {
            await request("/subscribe/grant", "POST", { tmplId: tmpl, result });
            if (result === "accept") accepted++;
          } catch {}
        }));
        resolve({ accepted, configured: true });
      },
      fail: () => resolve({ accepted: 0, configured: true }),
    });
  });
}

function inviteQRCode(code) {
  const app = getApp(), owner = app.globalData.openid;
  return new Promise((resolve, reject) => wx.downloadFile({
    url: config.apiBase + "/api/invites/qrcode?code=" + encodeURIComponent(code),
    header: { Authorization: "Bearer " + app.globalData.token },
    success: (res) => {
      if (app.globalData.openid !== owner) return reject(new Error("登录身份已变化"));
      if (res.statusCode !== 200) return reject(new Error("小程序码暂不可用，请分享邀请或复制宝宝码"));
      resolve(res.tempFilePath);
    },
    fail: () => reject(new Error("小程序码下载失败，请稍后重试")),
  }));
}
function toast(message) {
  wx.showToast({ title: message, icon: "none", duration: 2600 });
}
module.exports = { request, scope, upload, subscribe, inviteQRCode, toast };
