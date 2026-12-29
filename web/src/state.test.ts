import { expect, test } from "vitest";
import { filterState, type StateValue } from "./state";

const value = (environment: string, key: string): StateValue => ({ environment, key, type: "int", text: "1", updated: "2026-12-29T09:00:00Z", rev: 1 });

test("filterState selects by environment and by a part of the key", () => {
  const all = [value("", "orders.id"), value("prod", "Orders.changed"), value("prod", "prices.etag")];
  expect(filterState(all, null, "")).toHaveLength(3);
  expect(filterState(all, null, " orders ").map((v) => v.key)).toEqual(["orders.id", "Orders.changed"]);
  expect(filterState(all, "", "").map((v) => v.key)).toEqual(["orders.id"]);
  expect(filterState(all, "prod", "etag").map((v) => v.key)).toEqual(["prices.etag"]);
});
