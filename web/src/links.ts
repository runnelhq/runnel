import { APIError } from "./files";
import { formatDuration, type RunView } from "./run";
import { getJSON } from "./stepdata";
import { kindOfLink, type LinkKind, type Workflow } from "./workflow";

/** Result of a link in a run (E23d1, docs/dev/API.md "Ergebnis der Links"). */
export type LinkResult = "followed" | "not followed" | "not evaluated";

/** A part of a condition with its value: an operand of &&, || or ! or, with path, a path in it. */
export interface LinkPart {
  code: string;
  path?: boolean;
  type?: string;
  value?: unknown;
  size?: number;
  truncated?: boolean;
  error?: string;
}

/** A link in a run (GET /runs/{id}/links), or derived from the status of the steps. */
export interface LinkOutcome {
  index: number;
  from: string;
  to: string;
  kind: LinkKind;
  loop?: boolean;
  disabled?: boolean;
  /** Missing while the source runs, for disabled links and (derived) when it cannot be told. */
  result?: LinkResult;
  reason?: "status" | "condition" | "error" | "source skipped" | "join timed out" | "run ended";
  evaluations: number;
  source?: { run: number; status: string; durationMs: number };
  continueOnError?: boolean;
  when?: string;
  value?: boolean;
  parts?: LinkPart[];
  error?: string;
  dropped?: boolean;
}

/** The links of the run shown; derived: from the status of the steps, without values (mockup E23d, state history). */
export interface LinkResults {
  runId: string;
  derived: boolean;
  links: Map<number, LinkOutcome>;
}

/** The results of the links of a run; null when the server keeps none for it (404). */
export async function fetchLinks(runId: string): Promise<LinkOutcome[] | null> {
  try {
    return (await getJSON<{ links: LinkOutcome[] }>(`/runs/${encodeURIComponent(runId)}/links`)).links ?? [];
  } catch (e) {
    if (e instanceof APIError && e.status === 404) return null;
    throw e;
  }
}

const ran = (s?: string) => s === "succeeded" || s === "failed" || s === "cancelled" || s === "running";

/**
 * The results as the status of the steps tells them (decision for mockup E23d): success, failure and always
 * from the status of the source (without continueOnError), expressions from the target – skipped: not
 * followed; ran with this link as its only incoming one: followed; else unknown. Links between actions
 * that were not in the run have none.
 */
export function deriveLinks(wf: Workflow, run: RunView): Map<number, LinkOutcome> {
  const out = new Map<number, LinkOutcome>();
  const links = wf.links ?? [];
  links.forEach((l, index) => {
    const kind = kindOfLink(l);
    const o: LinkOutcome = { index, from: l.from, to: l.to, kind, loop: l.loop, disabled: l.disabled, evaluations: 0 };
    out.set(index, o);
    const src = run.actions[l.from];
    const dst = run.actions[l.to];
    if (l.disabled || !src || !dst || src.status === "pending" || src.status === "waiting" || src.status === "running") return;
    o.source = { run: 1, status: src.status, durationMs: src.durationMs ?? 0 };
    if (src.status === "skipped" || src.status === "cancelled") {
      o.result = "not evaluated";
      o.reason = src.status === "skipped" ? "source skipped" : "run ended";
      return;
    }
    o.evaluations = 1;
    if (kind === "expression") {
      o.reason = "condition";
      const only = links.filter((x) => x.to === l.to && !x.disabled).length === 1;
      if (dst.status === "skipped") o.result = "not followed";
      else if (ran(dst.status) && only) o.result = "followed";
      return;
    }
    o.reason = "status";
    const ok = src.status === "succeeded";
    o.result = kind === "always" || (kind === "success") === ok ? "followed" : "not followed";
  });
  return out;
}

export const outcomeText: Record<LinkResult, [string, string]> = {
  followed: ["✔", "Followed"],
  "not followed": ["⊘", "Not followed"],
  "not evaluated": ["–", "Not evaluated"],
};

export const kindText: Record<string, string> = { success: "On success", failure: "On failure", always: "Always", expression: "If" };

/** "save failed after 0.4 s" */
export const sourceText = (o: LinkOutcome) =>
  o.source ? `${o.from} ${o.source.status}${o.source.status === "skipped" ? "" : ` after ${formatDuration(o.source.durationMs)}`}` : `${o.from} did not run`;

/** Short reason of a result for the tooltip, the panel and the rows in the tab "Data". */
export function reasonText(o: LinkOutcome, joinTimeout?: string): string {
  switch (o.reason) {
    case "source skipped":
      return `${o.from} was skipped`;
    case "join timed out":
      return `join timed out${joinTimeout ? ` after ${joinTimeout}` : ""}`;
    case "run ended":
      return "the run ended before";
    case "error":
      return "the condition could not be evaluated";
    case "condition":
      return o.value === undefined ? `condition ${o.result === "followed" ? "true" : "false or not evaluable"}` : `condition ${o.value}`;
  }
  if (o.continueOnError) return `${o.from} failed, but continueOnError counts it as succeeded`;
  if (o.result === "followed") return sourceText(o);
  return `${kindText[o.kind]}, but ${o.from} ${o.source?.status ?? "did not run"}`;
}

/** A value of a part as the card shows it: lists and objects with their size. */
export function partValue(p: LinkPart): string {
  if (p.error) return "error";
  if (p.type === "list") return `${p.size ?? 0} ${p.size === 1 ? "entry" : "entries"}`;
  if (p.type === "object") return `${p.size ?? 0} ${p.size === 1 ? "key" : "keys"}`;
  const v = typeof p.value === "string" ? JSON.stringify(p.value) : String(p.value ?? "null");
  return p.truncated ? v.replace(/"$/, "…\"") : v;
}
