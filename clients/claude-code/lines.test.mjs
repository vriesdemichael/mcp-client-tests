import assert from "node:assert/strict";
import { test } from "node:test";
import { brings, held, labelOf, offers, parts } from "./lines.mjs";

const focus = /❯/;

test("a field is found by its whole label", () => {
  const eyes = "Add :eyes: to the post by @priya";
  for (const [line, labels, want] of [
    [`❯ ${eyes} *: not set`, [eyes], eyes],
    [`  ${eyes} *: Yes`, [eyes], eyes],
    ["❯ Note: anything else: at 10:30: sharp", ["Note: anything else"], "Note: anything else"],
    ["  Confirm *: not set", ["Confirm"], "Confirm"],
    ["  Your name *:", ["Your name"], "Your name"],
    ["  Note: more *: not set", ["Note", "Note: more"], "Note: more"],
    ["  Notes *: not set", ["Note"], undefined],
    ["  Accept", ["Note"], undefined],
  ]) assert.equal(labelOf(parts(line, focus)[0], labels), want, line);
});

test("a line of buttons holds each of them", () => {
  assert.deepEqual(parts("❯ Accept      Decline", focus), ["Accept", "Decline"]);
});

test("a suggestion is picked only when it brings the step's address on", () => {
  assert.ok(brings("harbour/guests/", "harbour", "/guests/"));
  assert.ok(brings("second", "second", ""));
  assert.ok(!brings("1", "1", "/diff"), "the value of a template that ends there");
  assert.ok(!brings("ledger/files/", "ledger", "/pulls/"), "the value of a template that goes elsewhere");
  assert.ok(offers("1", "1") && offers("ledger/files/", "ledger"));
  assert.ok(!offers("17", "1") && !offers("ledger-old/files/", "ledger"));
});

test("a space in the address ends the mention, and a broken line does not", () => {
  assert.ok(held(["$  @bb:repo://pulls/1/diff"], "@bb:repo://pulls/1/diff"));
  assert.ok(held(["$  @bb:repo://pul", "  ls/1/diff"], "@bb:repo://pulls/1/diff"));
  assert.ok(!held(["$  @bb:repo://pulls/1 /diff"], "@bb:repo://pulls/1/diff"));
});
