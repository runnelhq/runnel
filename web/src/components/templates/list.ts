import type { TemplateKind, TemplateSummary } from "../../templates";

export type Filter = "all" | TemplateKind;

export const filters: { key: Filter; label: string }[] = [
  { key: "all", label: "All" },
  { key: "solution", label: "Solutions" },
  { key: "workflow", label: "Workflows" },
  { key: "pipeline", label: "Pipelines" },
];

/** The templates of a kind whose name, description or id contain the query (ignoring case). */
export function shownTemplates(templates: TemplateSummary[], filter: Filter, query: string): TemplateSummary[] {
  const q = query.trim().toLowerCase();
  return templates.filter((t) => (filter === "all" || t.kind === filter) && (q === "" || `${t.name} ${t.description} ${t.id}`.toLowerCase().includes(q)));
}

/** The number of templates of a kind, all for "all". */
export function countOf(templates: TemplateSummary[], filter: Filter): number {
  return filter === "all" ? templates.length : templates.filter((t) => t.kind === filter).length;
}

/** A count with its noun, e.g. "1 file", "3 files". */
export const plural = (n: number, noun: string) => (n === 1 ? `1 ${noun}` : `${n} ${noun}s`);

/** The date of the last check of the catalog, e.g. "3 Mar 2026". */
export const day = (iso?: string) => (iso ? new Date(iso).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" }) : "");
