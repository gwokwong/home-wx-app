const test = require("node:test"),
  assert = require("node:assert/strict");
let definition;
global.Component = (v) => (definition = v);
const disk = new Map(),
  saved = [];
global.wx = {
  getStorageSync: (k) => disk.get(k),
  setStorageSync: (k, v) => disk.set(k, v),
  removeStorageSync: (k) => disk.delete(k),
  showToast: () => {},
};
const app = {
  globalData: {
    familyId: "family",
    babyId: "baby",
    openid: "user",
    boot: { subscribeTemplates: {} },
    queue: {
      put: (r) => {
        saved.push(r);
        return r;
      },
    },
  },
};
global.getApp = () => app;
require("../miniprogram/components/record-panel/index");
function instance() {
  return {
    ...definition.methods,
    data: { ...definition.data, record: null },
    setData(p) {
      Object.assign(this.data, p);
    },
    triggerEvent() {},
  };
}
test("sleep timer survives panel reopening and saves actual start/end overlap", async (t) => {
  let now = 1796662800000;
  t.mock.method(Date, "now", () => now);
  const first = instance();
  definition.observers.visible.call(first, true);
  first.toggleSleep();
  assert.equal(disk.get(first.timerKey()), now);
  now += 5 * 60000;
  const reopened = instance();
  definition.observers.visible.call(reopened, true);
  assert.equal(reopened.data.sleepTimer, now - 5 * 60000);
  reopened.setData({ type: "sleep" });
  reopened.toggleSleep();
  assert.equal(reopened.data.duration, 5);
  await reopened.save();
  assert.equal(saved.length, 1);
  assert.equal(saved[0].params.duration, 300);
  assert.equal(saved[0].params.end - saved[0].params.start, 300000);
  assert.equal(disk.has(reopened.timerKey()), false);
});

test("editing a timed sleep retains its exact start and end", async () => {
  const panel = instance();
  const end = Date.now() - 60000, start = end - 300000;
  panel.data.record = { id: "sleep", type: "sleep", dirty: true, occurredAt: end, params: { start, end, duration: 300, awakeCount: 1 } };
  definition.observers.visible.call(panel, true);
  panel.setData({ awakeCount: 2 });
  await panel.save();
  assert.equal(saved.at(-1).params.start, start);
  assert.equal(saved.at(-1).params.end, end);
  assert.equal(saved.at(-1).params.awakeCount, 2);
});

test("editing sleep duration clears old timer bounds so the new duration is used", async () => {
  const panel = instance();
  const end = Date.now() - 60000;
  panel.data.record = { id: "sleep", type: "sleep", dirty: true, occurredAt: end, params: { start: end - 300000, end, duration: 300 } };
  definition.observers.visible.call(panel, true);
  panel.input({ currentTarget: { dataset: { field: "duration" } }, detail: { value: "10" } });
  await panel.save();
  assert.equal(saved.at(-1).params.duration, 600);
  assert.equal(saved.at(-1).params.start, undefined);
});

test("opening the panel after midnight refreshes its maximum date", async (t) => {
  t.mock.method(Date, "now", () => 1796745600000);
  const panel = instance();
  panel.data.today = "2020-01-01";
  definition.observers.visible.call(panel, true);
  assert.equal(panel.data.today, require("../miniprogram/utils/data").today());
});
