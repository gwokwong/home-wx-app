Component({
  options: { styleIsolation: "isolated" },
  properties: { unitId: { type: String, value: "" } },
  data: { enabled: false, loaded: false, failed: false, closed: false },
  observers: {
    unitId(value) {
      this.setData({
        enabled: /^adunit-[A-Za-z0-9]+$/.test(value || ""),
        loaded: false,
        failed: false,
        closed: false,
      });
    },
  },
  methods: {
    loaded() {
      this.setData({ loaded: true, failed: false, closed: false });
    },
    failed() {
      this.setData({ loaded: false, failed: true });
    },
    closed() {
      this.setData({ loaded: false, closed: true });
    },
  },
});
