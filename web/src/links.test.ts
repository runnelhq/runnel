import { expect, test } from "vitest";
import { deriveLinks } from "./links";
import type { RunView } from "./run";
import type { Link, Workflow } from "./workflow";

const derived = (link: Partial<Link>, from: string | undefined, to: string | undefined, more: Link[] = []) => {
  const wf = { kind: "workflow", links: [{ from: "a", to: "b", ...link }, ...more] } as unknown as Workflow;
  const actions = { ...(from && { a: { status: from } }), ...(to && { b: { status: to } }) };
  const o = deriveLinks(wf, { actions } as unknown as RunView).get(0)!;
  return [o.result, o.reason];
};

test("success, failure and always follow from the status of the source", () => {
  expect(derived({}, "succeeded", "succeeded")).toEqual(["followed", "status"]);
  expect(derived({}, "failed", "skipped")).toEqual(["not followed", "status"]);
  expect(derived({ when: "failure" }, "failed", "succeeded")).toEqual(["followed", "status"]);
  expect(derived({ when: "failure" }, "succeeded", "skipped")).toEqual(["not followed", "status"]);
  expect(derived({ when: "always" }, "failed", "succeeded")).toEqual(["followed", "status"]);
});

test("a source that was skipped or cancelled evaluates no link", () => {
  expect(derived({ when: "always" }, "skipped", "skipped")).toEqual(["not evaluated", "source skipped"]);
  expect(derived({}, "cancelled", "skipped")).toEqual(["not evaluated", "run ended"]);
});

test("a condition is known only from the target", () => {
  const when = "{{ result.output.n > 1 }}";
  expect(derived({ when }, "succeeded", "skipped")).toEqual(["not followed", "condition"]);
  expect(derived({ when }, "succeeded", "failed")).toEqual(["followed", "condition"]);
  // With a second link to the target, it may have run because of that one.
  expect(derived({ when }, "succeeded", "succeeded", [{ from: "c", to: "b" } as Link])).toEqual([undefined, "condition"]);
});

test("nothing is said without a result: running, not in the run, disabled", () => {
  for (const [from, to] of [["running", "pending"], ["pending", "pending"], [undefined, "succeeded"], ["succeeded", undefined]]) expect(derived({}, from, to)).toEqual([undefined, undefined]);
  expect(derived({ disabled: true }, "succeeded", "skipped")).toEqual([undefined, undefined]);
});
