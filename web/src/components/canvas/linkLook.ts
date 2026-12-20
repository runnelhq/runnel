import { linkColors, linkSymbols } from "../LinkKinds";
import type { LinkEdgeData } from "../LinkEdge";

export const isPipelineKind = (k: LinkEdgeData["kind"]) => k === "data" || k === "error" || k === "info";

/** How a link is drawn: colour, title, symbol, line and its result in the run shown (mockups E5, E6b, E23d, S23b). */
export function linkLook(data: LinkEdgeData | undefined, selected: boolean) {
  const kind = data?.kind ?? "success";
  const info = kind === "info";
  const color = data?.disabled ? "var(--link-disabled)" : data?.invalid ? "var(--link-failure)" : linkColors[kind];
  const pipeline = isPipelineKind(kind);
  const title = pipeline
    ? info
      ? "Info link: lookup data"
      : `${kind === "error" ? "Error" : "Data"} link`
    : [data?.when ? `when: ${data.when}` : "when: success", data?.loop && "loop", data?.disabled && "disabled"].filter(Boolean).join(", ");
  const result = data?.disabled ? undefined : data?.outcome?.result;
  const no = result === "not followed";
  const ne = result === "not evaluated";
  const line = {
    strokeWidth: selected || data?.dropTarget ? 3.5 : info ? 2.5 : 2,
    strokeDasharray: data?.disabled ? "5 4" : kind === "error" || no ? (no ? "7 5" : "7 4") : info || ne ? "1 5" : undefined,
    strokeLinecap: info || ne ? ("round" as const) : undefined,
    opacity: no ? 0.5 : ne ? 0.35 : undefined,
  };
  return { kind, info, color, pipeline, title, symbol: linkSymbols[kind], result, no, ne, line };
}
