const test = require("node:test"),
  assert = require("node:assert/strict");
const { createQueue } = require("../miniprogram/utils/queue");
function setup(transport) {
  let disk = null,
    t = 1000,
    seq = 0;
  const scheduled = [];
  const storage = {
    get: () => disk,
    set: (v) => {
      disk = JSON.parse(JSON.stringify(v));
    },
  };
  const options = {
    storage,
    transport,
    uuid: () => `request-${++seq}`,
    now: () => ++t,
    schedule: (fn, delay) => {
      scheduled.push({ fn, delay });
      return scheduled.length;
    },
    cancel: () => {},
  };
  return { queue: createQueue(options), options, scheduled, storage };
}
const record = {
  id: "record",
  familyId: "family",
  babyId: "baby",
  type: "other",
  params: { text: "hello" },
  occurredAt: 1000,
};
test("network failure retains durable batch and reuses requestId after reload", async () => {
  let sent = [];
  const s = setup(async (path, method, payload) => {
    sent.push(JSON.parse(JSON.stringify(payload)));
    if (sent.length === 1) throw Error("offline");
    return { skippedIds: [], rejectedIds: [] };
  });
  s.queue.put(record);
  await assert.rejects(s.queue.flush(), /offline/);
  assert.equal(s.queue.snapshot().records[0].dirty, true);
  assert.equal(s.scheduled.at(-1).delay, 1000);
  const restored = createQueue(s.options);
  await restored.flush();
  assert.deepEqual(sent[0], sent[1]);
  assert.equal(restored.snapshot().records[0].dirty, false);
  assert.equal(restored.snapshot().batch, null);
});
test("undo before transmission removes record without server write", async () => {
  let count = 0;
  const s = setup(async () => {
    count++;
    return {};
  });
  s.queue.put(record);
  s.queue.undo(record.id);
  await s.queue.flush();
  assert.equal(count, 0);
  assert.equal(s.queue.snapshot().records.length, 0);
});
test("undo while write is in flight sends a second tombstone batch", async () => {
  let release;
  const sent = [];
  const s = setup(async (path, method, payload) => {
    sent.push(JSON.parse(JSON.stringify(payload)));
    if (sent.length === 1) await new Promise((r) => (release = r));
    return {};
  });
  s.queue.put(record);
  const flush = s.queue.flush();
  await Promise.resolve();
  s.queue.undo(record.id);
  release();
  await flush;
  assert.equal(sent.length, 2);
  assert.equal(sent[1].records[0].isDeleted, true);
  assert.notEqual(sent[0].requestId, sent[1].requestId);
  assert.equal(s.queue.snapshot().records[0].isDeleted, true);
});
test("dirty local edits resist remote overwrites; tombstones never revive", () => {
  const s = setup(async () => ({}));
  const local = s.queue.put(record);
  s.queue.merge([{ ...record, updatedAt: 9999, params: { text: "remote" } }]);
  assert.equal(s.queue.snapshot().records[0].params.text, "hello");
  s.queue.undo(local.id);
  s.queue.merge([{ ...record, isDeleted: true, updatedAt: 5000 }]);
  s.queue.merge([{ ...record, isDeleted: false, updatedAt: 6000 }]);
  assert.equal(s.queue.snapshot().records[0].isDeleted, true);
});
test("incremental pull keeps cursor when an empty page follows", async () => {
  const calls = [];
  let n = 0;
  const s = setup(async (path, method, p) => {
    calls.push(p);
    return ++n === 1
      ? {
          records: [{ ...record, updatedAt: 2000 }],
          nextCursor: "2000:record",
          hasMore: false,
        }
      : { records: [], nextCursor: "", hasMore: false };
  });
  await s.queue.pull("family");
  await s.queue.pull("family");
  assert.equal(calls[1].cursor, "2000:record");
  assert.equal(s.queue.snapshot().cursors.family, "2000:record");
});

test("concurrent flush callers await the same in-flight write", async () => {
  let release;
  let settled = false;
  const s = setup(async () => {
    await new Promise((r) => (release = r));
    return {};
  });
  s.queue.put(record);
  const first = s.queue.flush();
  const second = s.queue.flush().then(() => (settled = true));
  await Promise.resolve();
  assert.equal(settled, false);
  release();
  await Promise.all([first, second]);
  assert.equal(settled, true);
});
test("acknowledged fast client clock cannot block a server tombstone", async () => {
  const s = setup(async () => ({}));
  s.queue.put(record);
  await s.queue.flush();
  s.queue.merge([{ ...record, updatedAt: 500, isDeleted: true }]);
  assert.equal(s.queue.snapshot().records[0].isDeleted, true);
});
test("discarding a never-synced record does not leave it in a retry batch", async () => {
  let n = 0;
  const s = setup(async () => {
    if (++n === 1) throw new Error("offline");
    return {};
  });
  s.queue.put(record);
  await assert.rejects(s.queue.flush());
  s.queue.undo(record.id);
  await s.queue.flush();
  assert.equal(s.queue.snapshot().records[0]?.isDeleted ?? true, true);
});

for (const status of [400, 403, 404, 409, 422]) {
  test(`rejected batch (${status}) survives reload without blocking another family or pull`, async () => {
    const sent = [];
    let offline = true;
    const s = setup(async (path, method, payload) => {
      if (path === "/records/pull")
        return { records: [], nextCursor: "server-cursor", hasMore: false };
      sent.push(JSON.parse(JSON.stringify(payload)));
      if (offline) throw Error("offline");
      if (payload.familyId === "family")
        throw Object.assign(Error("旧家庭记录被拒绝"), { status });
      return {};
    });
    s.queue.put(record);
    await assert.rejects(s.queue.flush(), /offline/);
    s.queue.stop();
    offline = false;
    const restored = createQueue(s.options);
    restored.put({ ...record, id: "new-record", familyId: "new-family" });
    await restored.flush();
    await restored.pull("new-family");
    assert.deepEqual(sent[0], sent[1], "persisted batch keeps its request ID");
    assert.equal(sent[2].familyId, "new-family");
    const snapshot = restored.snapshot();
    assert.equal(snapshot.batch, null);
    assert.equal(snapshot.cursors["new-family"], "server-cursor");
    assert.match(snapshot.records[0].syncError, /旧家庭记录被拒绝/);
    assert.equal(snapshot.records[0].params.text, "hello");
    assert.equal(snapshot.records[1].dirty, false);
    const again = createQueue(s.options);
    await again.flush();
    assert.equal(sent.length, 3, "rejected batch is not automatically retried");
    again.merge([{ ...record, params: { text: "remote" }, updatedAt: 9999 }]);
    assert.equal(again.snapshot().records[0].params.text, "hello");
  });
}

test("editing a rejected draft clears its error and sends a new request", async () => {
  const sent = [];
  const s = setup(async (path, method, payload) => {
    sent.push(JSON.parse(JSON.stringify(payload)));
    if (sent.length === 1)
      throw Object.assign(Error("内容被拒绝"), { status: 422 });
    return {};
  });
  s.queue.put(record);
  await s.queue.flush();
  s.queue.put({ ...s.queue.snapshot().records[0], params: { text: "修改内容" } });
  await s.queue.flush();
  assert.equal(sent.length, 2);
  assert.notEqual(sent[0].requestId, sent[1].requestId);
  assert.equal(sent[1].records[0].params.text, "修改内容");
  assert.equal(s.queue.snapshot().records[0].syncError, "");
  assert.equal(s.queue.snapshot().records[0].dirty, false);
});

test("a rejection of an older in-flight version does not pause a newer edit", async () => {
  let reject;
  const sent = [];
  const s = setup(async (path, method, payload) => {
    sent.push(JSON.parse(JSON.stringify(payload)));
    if (sent.length === 1) await new Promise((resolve, fail) => (reject = fail));
    return {};
  });
  s.queue.put(record);
  const flushing = s.queue.flush();
  s.queue.put({ ...record, params: { text: "修改内容" } });
  reject(Object.assign(Error("旧内容被拒绝"), { status: 422 }));
  await flushing;
  assert.equal(sent.length, 2);
  assert.equal(sent[1].records[0].params.text, "修改内容");
  assert.equal(s.queue.snapshot().records[0].dirty, false);
  assert.equal(s.queue.snapshot().records[0].syncError, "");
});

for (const status of [401, 429, 503]) {
  test(`temporary failure (${status}) retains the original retry batch`, async () => {
    const sent = [];
    const s = setup(async (path, method, payload) => {
      sent.push(JSON.parse(JSON.stringify(payload)));
      if (sent.length === 1)
        throw Object.assign(Error("稍后重试"), { status });
      return {};
    });
    s.queue.put(record);
    await assert.rejects(s.queue.flush(), /稍后重试/);
    assert.equal(s.queue.snapshot().records[0].syncError, "");
    assert.equal(s.queue.snapshot().records[0].dirty, true);
    await s.queue.flush();
    assert.deepEqual(sent[0], sent[1]);
    assert.equal(s.queue.snapshot().records[0].dirty, false);
  });
}
