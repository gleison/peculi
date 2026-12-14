// Run with: node --test web/static/app_swap_test.js
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

test("HTMX swaps only marked draft conflicts and validation responses", () => {
  const handlers = {};
  const document = { addEventListener: (name, callback) => { handlers[name] = callback; } };
  vm.runInNewContext(fs.readFileSync("web/static/app.js", "utf8"), {
    document, window: { addEventListener() {} },
  });
  for (const [status, marker, expected] of [
    [409, "true", true], [409, null, false], [409, "false", false],
    [422, null, true], [500, "true", false],
  ]) {
    const detail = { xhr: { status, getResponseHeader: () => marker }, shouldSwap: false, isError: true };
    handlers["htmx:beforeSwap"]({ detail });
    assert.equal(detail.shouldSwap, expected);
    assert.equal(detail.isError, !expected);
    assert.equal(detail.xhr.status, status);
  }
});
