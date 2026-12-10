// 纯 JS 同步队列。storage/transport 注入后可在 Node 中验证断网重试与墓碑合并。
function createQueue({
  storage,
  transport,
  uuid,
  now = Date.now,
  onChange = () => {},
  schedule = setTimeout,
  cancel = clearTimeout,
}) {
  let state = storage.get() || { records: [], batch: null, cursors: {} };
  state.cursors = state.cursors || {};
  let running = null,
    closed = false,
    timer,
    retries = 0;
  function persist() {
    storage.set(state);
    onChange(state.records);
  }
  function changed() {
    persist();
    cancel(timer);
    timer = schedule(() => flush().catch(() => {}), 1500);
  }
  function put(record) {
    const local = {
      ...record,
      updatedAt: Math.max(
        now(),
        Math.max(
          record.clientUpdatedAt || 0,
          state.records.find((x) => x.id === record.id)?.clientUpdatedAt || 0,
          state.records.find((x) => x.id === record.id)?.updatedAt || 0,
        ) + 1,
      ),
      dirty: true,
      syncError: "",
    };
    state.records = state.records.filter((x) => x.id !== local.id);
    state.records.push(local);
    changed();
    return local;
  }
  function undo(id) {
    const r = state.records.find((x) => x.id === id);
    if (!r) return;
    if (r.dirty && !state.batch?.records.some((x) => x.id === id)) {
      state.records = state.records.filter((x) => x.id !== id);
      persist();
    } else {
      put({ ...r, isDeleted: true });
    }
  }
  function merge(records) {
    for (const remote of records) {
      const local = state.records.find((r) => r.id === remote.id);
      if (local?.dirty) continue;
      if (local?.isDeleted && !remote.isDeleted) continue;
      if (!local || remote.isDeleted || remote.updatedAt >= local.updatedAt) {
        state.records = state.records.filter((r) => r.id !== remote.id);
        state.records.push({ ...remote, dirty: false });
      }
    }
    persist();
  }
  function flush() {
    if (closed) return Promise.resolve();
    if (!running)
      running = flushBatch().finally(() => {
        running = null;
      });
    return running;
  }
  async function flushBatch() {
    try {
      while (!closed) {
        if (!state.batch) {
          const dirty = state.records.filter((r) => r.dirty && !r.syncError);
          if (!dirty.length) break;
          const first = dirty[0];
          state.batch = {
            requestId: uuid(),
            familyId: first.familyId,
            babyId: first.babyId,
            records: dirty
              .filter(
                (r) =>
                  r.familyId === first.familyId && r.babyId === first.babyId,
              )
              .slice(0, 50)
              .map((r) => ({ ...r })),
          };
          persist();
        }
        const batch = state.batch;
        let result;
        try {
          result = await transport("/records/batch", "POST", batch);
        } catch (err) {
          if (![400, 403, 404, 409, 422].includes(err.status)) throw err;
          for (const sent of batch.records) {
            const local = state.records.find((r) => r.id === sent.id);
            if (local && local.updatedAt === sent.updatedAt)
              local.syncError = err.message + "；记录保留在本机，编辑后重试";
          }
          state.batch = null;
          persist();
          retries = 0;
          continue;
        }
        const skipped = new Set(result.skippedIds || []),
          rejected = new Set(result.rejectedIds || []);
        for (const sent of batch.records) {
          const local = state.records.find((r) => r.id === sent.id);
          if (!local || local.updatedAt !== sent.updatedAt) continue;
          if (skipped.has(sent.id)) {
            state.records = state.records.filter((r) => r.id !== sent.id);
          } else if (rejected.has(sent.id)) {
            local.dirty = false;
            local.syncError = "同步被拒绝，请核对家庭权限";
            local.updatedAt = 0;
            state.cursors[batch.familyId] = "";
          } else {
            local.dirty = false;
            local.clientUpdatedAt = sent.updatedAt;
            local.updatedAt = 0; // 等待服务端版本，不把设备时钟用作增量游标。
          }
        }
        state.batch = null;
        persist();
        retries = 0;
      }
    } catch (err) {
      if (!closed && ++retries <= 5) {
        cancel(timer);
        timer = schedule(
          () => flush().catch(() => {}),
          Math.min(1000 * 2 ** (retries - 1), 16000),
        );
      }
      throw err;
    }
  }
  async function pull(familyId) {
    let more = true;
    while (more && !closed) {
      const out = await transport("/records/pull", "GET", {
        familyId,
        cursor: state.cursors[familyId] || "",
        limit: 100,
      });
      merge(out.records);
      if (out.nextCursor) state.cursors[familyId] = out.nextCursor;
      persist();
      more = out.hasMore;
    }
  }
  function list(family, baby, date) {
    return state.records
      .filter(
        (r) =>
          r.familyId === family &&
          r.babyId === baby &&
          !r.isDeleted &&
          (!date ||
            new Date(r.occurredAt + 8 * 3600000).toISOString().slice(0, 10) ===
              date),
      )
      .sort((a, b) => b.occurredAt - a.occurredAt);
  }
  return {
    put,
    undo,
    merge,
    flush,
    pull,
    list,
    snapshot: () => JSON.parse(JSON.stringify(state)),
    stop: () => {
      closed = true;
      cancel(timer);
    },
  };
}
module.exports = { createQueue };
