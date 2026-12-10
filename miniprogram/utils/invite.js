function invitationCode(options = {}) {
  for (const value of [options.code, options.c, options.scene, options.q, options.path, options.result]) {
    let text = String(value || "");
    for (let i = 0; i < 4; i++) {
      if (/^\d{6}$/.test(text)) return text;
      const match = text.match(/(?:^|[?&])(?:code|c)=(\d{6})(?=&|$)/);
      if (match) return match[1];
      const nested = text.match(/(?:^|[?&])(?:scene|q)=([^&]+)/);
      if (nested) { text = nested[1]; continue; }
      try {
        const decoded = decodeURIComponent(text);
        if (decoded === text) break;
        text = decoded;
      } catch { break; }
    }
  }
  return "";
}
module.exports = { invitationCode };
