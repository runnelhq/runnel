import { expect, test } from "vitest";
import { settersOf, stateId, stateRows, usageOf, type StateKey, type StateKeyUse, type StateValue } from "./state";

const value = (environment: string, key: string): StateValue => ({ environment, key, type: "int", text: "1", updated: "2026-12-29T09:00:00Z", rev: 1 });
const use = (path: string, set = false, computed = false): StateKeyUse => ({ path, step: "s", set, computed });
const key = (name: string, uses: StateKeyUse[] = [], hint?: StateKey["hint"]): StateKey => ({ key: name, uses, hint });

test("stateRows selects by environment, by a part of the key and by hints", () => {
  const list = {
    values: [value("", "orders.id"), value("prod", "Orders.changed"), value("prod", "prices.etag")],
    keys: [key("Orders.changed"), key("orders.id"), key("orders.new", [], "never-set"), key("prices.etag", [], "set-twice")],
    used: true,
  };
  const rows = (environment: string | null, text: string, hints = false) => {
    const { values, open } = stateRows(list, { environment, text, hints });
    return [values.map((v) => v.key), open.map((k) => k.key)];
  };
  expect(rows(null, "")).toEqual([["orders.id", "Orders.changed", "prices.etag"], ["orders.new"]]);
  expect(rows(null, " orders ")).toEqual([["orders.id", "Orders.changed"], ["orders.new"]]);
  expect(rows("", "id")).toEqual([["orders.id"], []]);
  expect(rows("prod", "", true)).toEqual([["prices.etag"], ["orders.new"]]);
  expect(stateId({ environment: null, key: "a" })).not.toBe(stateId({ environment: "", key: "a" }));
});

test("usageOf counts files, not steps", () => {
  expect(usageOf(undefined)).toEqual({ text: "not used" });
  expect(usageOf(key("a", [use("a.workflow.yaml", true), use("a.workflow.yaml"), use("a.workflow.yaml"), use("b.workflow.yaml")]))).toEqual({ text: "set by 1 · read by 2" });
  expect(usageOf(key("a", [use("a.workflow.yaml", true), use("b.workflow.yaml", true)], "set-twice"))).toEqual({ warning: "⚠ set by 2", text: "" });
  expect(usageOf(key("a", [use("a.workflow.yaml")], "never-set"))).toEqual({ warning: "⚠ never set", text: "read by 1" });
});

test("settersOf names the files with a fixed key", () => {
  const uses = [use("x/a.workflow.yaml", true), use("b.workflow.yaml", true), use("c.workflow.yaml", true, true), use("d.workflow.yaml")];
  expect(settersOf(key("a", uses))).toEqual({ title: "Set by two workflows", names: ["a", "b"] });
  expect(settersOf(key("a", [...uses, use("r.action.yaml", true)]))).toEqual({ title: "Set by 3 files", names: ["a", "b", "r"] });
});
