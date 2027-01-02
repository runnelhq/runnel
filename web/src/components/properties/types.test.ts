import { expect, test, vi } from "vitest";
import { createWaiting } from "./types";

test("each file applies only its own waiting inputs", () => {
  const a = createWaiting();
  const b = createWaiting();
  const [first, second, other] = [vi.fn(), vi.fn(), vi.fn()];
  const remove = a.add(first);
  a.add(second);
  b.add(other);
  a.apply();
  remove();
  a.apply();
  expect([first, second, other].map((f) => f.mock.calls.length)).toEqual([1, 2, 0]);
});
