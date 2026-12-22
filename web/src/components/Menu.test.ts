import { expect, test } from "vitest";
import { nextIndex, shiftInside } from "./Menu";

test("the keys of a menu go round its entries", () => {
  expect(nextIndex("ArrowDown", 0, 3)).toBe(1);
  expect(nextIndex("ArrowDown", 2, 3)).toBe(0);
  expect(nextIndex("ArrowUp", 0, 3)).toBe(2);
  expect(nextIndex("ArrowUp", -1, 3)).toBe(2);
  expect(nextIndex("ArrowDown", -1, 3)).toBe(0);
  expect(nextIndex("Home", 2, 3)).toBe(0);
  expect(nextIndex("End", 0, 3)).toBe(2);
  expect(nextIndex("d", 0, 3)).toBeNull();
  expect(nextIndex("ArrowDown", -1, 0)).toBeNull();
});

test("a menu moves only as far as needed to stay inside", () => {
  expect(shiftInside(100, 300, 8, 792)).toBe(0);
  expect(shiftInside(403, 845, 8, 792)).toBe(-53);
  expect(shiftInside(-20, 100, 8, 792)).toBe(28);
  // One that is too long shows its start.
  expect(shiftInside(100, 1000, 8, 792)).toBe(-92);
});
