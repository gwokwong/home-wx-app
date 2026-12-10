const test = require("node:test"),
  assert = require("node:assert/strict"),
  fs = require("node:fs"),
  vm = require("node:vm");
const source = fs.readFileSync(require.resolve("../server/web/app.js"), "utf8");
function setup(respond) {
  const disk = new Map(),
    sent = [],
    messages = [],
    scheduled = [];
  const context = vm.createContext({
    localStorage: {
      getItem: (k) => disk.get(k) || null,
      setItem: (k, v) => disk.set(k, v),
    },
    navigator: { onLine: true },
    window: { addEventListener() {} },
    AbortSignal,
    crypto: require("node:crypto"),
    setTimeout: (fn, delay) => scheduled.push({ fn, delay }),
    clearTimeout() {},
    messages,
    fetch: async (url, options) => {
      const payload = JSON.parse(options.body);
      sent.push(payload);
      const status = respond(payload, sent.length);
      return {
        ok: status === 200,
        status,
        json: async () => ({
          code: status === 200 ? 0 : status,
          message: "记录被拒绝",
          data: {},
        }),
      };
    },
  });
  vm.runInContext(
    source.replace(/\nstart\(\);\s*$/, "") +
      `\nstate.token = "token";
      state.me = { openid: "user" };
      refresh = async () => {};
      toast = (message) => messages.push(message);
      globalThis.queue = { api, flush, enqueueRecord, undoRecord, withPendingRecords, state };`,
    context,
  );
  return { queue: context.queue, disk, sent, messages, scheduled };
}
const record = { id: "old-record", familyId: "old-family", babyId: "baby" };

for (const status of [400, 403, 404, 409, 422]) {
  test(`web rejected batch (${status}) preserves the draft and lets another family sync`, async () => {
    const s = setup((payload) => payload.familyId === "old-family" ? status : 200);
    s.queue.enqueueRecord(record);
    s.queue.enqueueRecord({ ...record, id: "new-record", familyId: "new-family" });
    await s.queue.flush();
    assert.equal(s.sent.length, 2);
    const saved = JSON.parse(s.disk.get("fh_queue_user"));
    assert.equal(saved.length, 1);
    assert.equal(saved[0].record.id, "old-record");
    assert.equal(saved[0].syncError, "记录被拒绝");
    assert.match(s.messages[0], /记录仍保留在本机/);
    await s.queue.flush();
    assert.equal(s.sent.length, 2);
    await s.queue.undoRecord(record);
    assert.deepEqual(JSON.parse(s.disk.get("fh_queue_user")), []);
  });
}

test("web service failure preserves the request ID and retries without losing later records", async () => {
  const s = setup((payload, count) => count === 1 ? 503 : 200);
  s.queue.enqueueRecord(record);
  s.queue.enqueueRecord({ ...record, id: "new-record", familyId: "new-family" });
  await s.queue.flush();
  assert.equal(JSON.parse(s.disk.get("fh_queue_user")).length, 2);
  assert.equal(s.scheduled.at(-1).delay, 2000);
  await s.queue.flush();
  assert.equal(s.sent.length, 3);
  assert.deepEqual(s.sent[0], s.sent[1]);
  assert.deepEqual(JSON.parse(s.disk.get("fh_queue_user")), []);
});

test("web timeline includes only current family and baby drafts and replaces rejected drafts on edit", async () => {
  const s = setup(() => 422);
  Object.assign(s.queue.state, { familyId: "old-family", babyId: "baby", date: "2026-12-08" });
  const draft = { ...record, occurredAt: Date.parse("2026-12-08T10:00:00+08:00"), params: { text: "本地内容" } };
  s.queue.enqueueRecord(draft);
  await s.queue.flush();
  let rows = s.queue.withPendingRecords([]);
  assert.equal(rows.length, 1);
  assert.equal(rows[0].pending, true);
  assert.equal(rows[0].syncError, "记录被拒绝");
  s.queue.enqueueRecord({ ...draft, params: { text: "修改内容" } });
  const pending = JSON.parse(s.disk.get("fh_queue_user"));
  assert.equal(pending.length, 1);
  assert.equal(pending[0].syncError, undefined);
  rows = s.queue.withPendingRecords([draft]);
  assert.equal(rows.length, 1);
  assert.equal(rows[0].params.text, "修改内容");
  s.queue.state.babyId = "another-baby";
  assert.equal(s.queue.withPendingRecords([]).length, 0);
  s.queue.state.babyId = "baby";
  s.queue.state.familyId = "another-family";
  assert.equal(s.queue.withPendingRecords([]).length, 0);
});

test("web queue does not transmit a later draft undone while an earlier write is in flight", async () => {
  const s = setup(() => 200);
  s.queue.enqueueRecord(record);
  const next = { ...record, id: "next", familyId: "new-family" };
  s.queue.enqueueRecord(next);
  // fetch invokes respond synchronously; the first await yields before continuing the queue.
  const flushing = s.queue.flush();
  await s.queue.undoRecord(next);
  await flushing;
  assert.equal(s.sent.length, 1);
  assert.equal(s.sent[0].records[0].id, record.id);
});

test("web late 401 cannot clear a newly logged-in account", async () => {
  const s = setup(() => {
    s.queue.state.me = { openid: "another" };
    s.queue.state.token = "new-token";
    return 401;
  });
  await assert.rejects(s.queue.api("/records/batch", "POST", {}), /登录身份已变化/);
  assert.equal(s.queue.state.token, "new-token");
});
