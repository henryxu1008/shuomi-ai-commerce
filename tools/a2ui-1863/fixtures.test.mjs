import test from "node:test";
import assert from "node:assert/strict";
import {BASIC, LOCAL, surfaceFor} from "./fixtures.mjs";
test("two offline layouts share one catalog and compose different slots", () => {
  const a = surfaceFor("review").createSurface, b = surfaceFor("clarification").createSurface;
  assert.notEqual(a.surfaceId,b.surfaceId);
  for (const s of [a,b]) {
    assert.equal(s.catalogId,BASIC); assert.equal(s.sendDataModel,false);
    assert.deepEqual(s.components[0].children,s.components.slice(1).map(c=>c.id));
    for (const c of s.components.slice(1)) {
      assert.equal(c.component,"LocalSlot"); assert.equal(c["@catalogId"],LOCAL);
      assert.deepEqual(Object.keys(c).sort(),["@catalogId","component","id","slot"]);
    }
  }
  assert.deepEqual(a.components[0].children,["note","comparison","review"]);
  assert.deepEqual(b.components[0].children,["note","choice"]);
});
test("unknown scene is rejected and layouts cannot mutate future fixtures", () => {
  for (const bad of ["https://bad.invalid", "__proto__", {}, null]) assert.throws(()=>surfaceFor(bad));
  surfaceFor("review").createSurface.components[0].children.push("fake");
  assert.deepEqual(surfaceFor("review").createSurface.components[0].children,["note","comparison","review"]);
});
