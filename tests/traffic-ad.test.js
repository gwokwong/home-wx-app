const test = require("node:test"),
  assert = require("node:assert/strict");
let component;
global.Component = (c) => (component = c);
require("../miniprogram/components/traffic-ad/index");
function instance(unit) {
  const p = {
    data: { ...component.data },
    ...component.methods,
    setData(v) {
      Object.assign(this.data, v);
    },
  };
  component.observers.unitId.call(p, unit);
  return p;
}
test("absent or invalid ad unit IDs leave the slot disabled", () => {
  for (const unit of ["", undefined, "placeholder", "adunit-<id>"])
    assert.equal(instance(unit).data.enabled, false);
});
test("valid banner can recover from no-fill without remounting; close hides the slot", () => {
  const p = instance("adunit-0123456789abcdef");
  assert.equal(p.data.enabled, true);
  p.failed();
  assert.equal(p.data.failed, true);
  assert.equal(p.data.enabled, true);
  p.loaded();
  assert.equal(p.data.failed, false);
  assert.equal(p.data.loaded, true);
  p.closed();
  assert.equal(p.data.closed, true);
  assert.equal(p.data.loaded, false);
});
