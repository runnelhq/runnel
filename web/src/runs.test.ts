import { describe, expect, it } from "vitest";
import { olderRuns, type RunInfo } from "./runs";

const runs = (...ids: string[]) => ids.map((id) => ({ id, status: id.endsWith("!") ? "running" : "succeeded" }) as RunInfo);
const ids = (list: RunInfo[]) => list.map((r) => r.id);

describe("olderRuns", () => {
  it("keeps the runs after the first page when a new run starts", () => {
    expect(ids(olderRuns(runs("5", "4", "3", "2", "1"), runs("6", "5", "4")))).toEqual(["3", "2", "1"]);
  });
  it("keeps none without older runs, or if the page does not join up", () => {
    expect(olderRuns(runs("5", "4"), runs("5", "4"))).toEqual([]);
    expect(olderRuns(runs("2", "1"), runs("9", "8"))).toEqual([]);
    expect(olderRuns([], [])).toEqual([]);
  });
  it("loads again if an older run was still running", () => {
    expect(olderRuns(runs("5", "4", "3!", "2"), runs("6", "5", "4"))).toEqual([]);
  });
});
