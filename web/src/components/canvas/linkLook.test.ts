import { describe, expect, it } from "vitest";
import type { LinkOutcome } from "../../links";
import type { LinkEdgeData } from "../LinkEdge";
import { linkLook } from "./linkLook";
import { infoLinkPath, linkPath } from "./paths";

const data = (d: Partial<LinkEdgeData>): LinkEdgeData => ({ kind: "success", ...d });

describe("linkLook", () => {
  it("names a workflow link by its condition", () => {
    expect(linkLook(data({ when: "{{ x }}", loop: true }), false).title).toBe("when: {{ x }}, loop");
    expect(linkLook(undefined, false).title).toBe("when: success");
  });

  it("names pipeline links by their kind", () => {
    expect(linkLook(data({ kind: "data" }), false).title).toBe("Data link");
    expect(linkLook(data({ kind: "error" }), false).title).toBe("Error link");
    expect(linkLook(data({ kind: "info" }), false)).toMatchObject({ title: "Info link: lookup data", info: true, pipeline: true });
  });

  it("draws disabled, failed and selected links", () => {
    expect(linkLook(data({ disabled: true }), false)).toMatchObject({ color: "var(--link-disabled)", line: { strokeDasharray: "5 4", strokeWidth: 2 } });
    expect(linkLook(data({ invalid: true }), true)).toMatchObject({ color: "var(--link-failure)", line: { strokeWidth: 3.5 } });
  });

  it("draws the result of the run, except on disabled links", () => {
    const outcome = (result: LinkOutcome["result"]) => ({ result }) as LinkOutcome;
    expect(linkLook(data({ outcome: outcome("not followed") }), false)).toMatchObject({ no: true, line: { strokeDasharray: "7 5", opacity: 0.5 } });
    expect(linkLook(data({ outcome: outcome("not evaluated") }), false)).toMatchObject({ ne: true, line: { strokeDasharray: "1 5", strokeLinecap: "round", opacity: 0.35 } });
    expect(linkLook(data({ outcome: outcome("not followed"), disabled: true }), false).result).toBeUndefined();
  });
});

describe("paths", () => {
  it("draws a link from port to port with its symbol at 35 %", () => {
    const p = linkPath(0, 0, 200, 0);
    expect(p.path).toBe("M0,0 C100,0 100,0 200,0");
    expect(p.y).toBe(0);
    expect(p.x).toBeGreaterThan(0);
    expect(p.x).toBeLessThan(100);
    expect(linkPath(0, 0, 10, 0).path).toBe("M0,0 C40,0 -30,0 10,0");
  });

  it("draws an info link into the top of the target", () => {
    const p = infoLinkPath(0, 0, 100, 100);
    expect(p.path).toBe("M0,0 C100,0 100,0 100,100");
    expect(p.y).toBeCloseTo(100 * 0.35 ** 3);
  });
});
