import { apiBase } from "./api";

// Templates and solutions of the catalog (E32c1, ADR 0030, mockup design/mockups/e32-templates.html):
// the list, the files of a template and creating it with a name (server: GET/POST
// /api/v1/templates, E32a, docs/dev/API.md).

export type TemplateKind = "solution" | "workflow" | "pipeline";

export interface TemplateSummary {
  id: string;
  name: string;
  description: string;
  kind: TemplateKind;
  minVersion: string;
}

export interface TemplateList {
  /** The catalog is turned off (--templates-url off). */
  off?: boolean;
  /** The catalog could not be checked; the templates are those stored before. */
  offline?: boolean;
  /** When the catalog was last checked (RFC 3339). */
  checked?: string;
  /** Why there are no templates, without details. */
  problem?: string;
  templates: TemplateSummary[];
}

export interface TemplateVariable {
  name: string;
  description?: string;
  default?: string;
  /** project.yaml has it already; creating the template keeps its value. */
  exists: boolean;
}

export interface TemplateSecret {
  name: string;
  store?: string;
  /** State per environment: set, missing or unavailable. */
  environments: Record<string, { store: string; state: string; updated?: string }>;
}

export interface TemplateDetail extends TemplateSummary {
  recipe: string;
  /** Paths and content with {name}, as in the catalog. */
  files: { path: string; content: string }[];
  variables: TemplateVariable[];
  secrets: TemplateSecret[];
  /** The file the editor opens after creating. */
  main?: string;
}

export interface TemplateResult {
  created: boolean;
  files: string[];
  variables: string[];
  /** The new text of project.yaml, if variables are added. */
  projectYaml?: string;
  main?: string;
  conflicts?: { path: string; message: string }[];
}

async function answer<T>(res: Response): Promise<T> {
  const body = (await res.json().catch(() => ({}))) as T & { error?: string };
  if (!res.ok) throw new Error(body.error ?? `${res.status} ${res.statusText}`);
  return body;
}

const templateURL = (id: string) => `${apiBase}/templates/${encodeURIComponent(id)}`;

// The list is kept for the page: the explorer's menu shows how many templates there are
// without asking the catalog each time it opens.
let listed: Promise<TemplateList> | null = null;

/** The templates of the catalog; again reloads the list (Try again). */
export function fetchTemplates(again = false): Promise<TemplateList> {
  if (again || !listed) {
    listed = fetch(`${apiBase}/templates`, { headers: { Accept: "application/json" } }).then((r) => answer<TemplateList>(r));
    listed.catch(() => (listed = null));
  }
  return listed;
}

export const fetchTemplate = async (id: string) => answer<TemplateDetail>(await fetch(templateURL(id), { headers: { Accept: "application/json" } }));

/**
 * Checks (dryRun) or creates a template with a name. A conflict (409) is an answer with
 * conflicts, not an error.
 */
export async function createTemplate(id: string, name: string, dryRun: boolean): Promise<TemplateResult> {
  const res = await fetch(templateURL(id), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, dryRun }),
  });
  if (res.status === 409) return (await res.json()) as TemplateResult;
  return answer<TemplateResult>(res);
}

/** The rule of the catalog for names (internal/templates/render.go). */
export const validTemplateName = (name: string) => name.length <= 40 && /^[a-z][a-z0-9]*(-[a-z0-9]+)*$/.test(name);

/**
 * Replaces {name} like the server: not where another brace follows or precedes it, e.g.
 * in {{name}} of an expression.
 */
export const fillName = (text: string, name: string) => text.replace(/(?<!\{)\{name\}(?!\})/g, name);

/** A name that is free: name-2, name-3 … (the server says whether it is). */
export function nextName(name: string): string {
  const m = /^(.*)-(\d+)$/.exec(name);
  const next = m ? `${m[1]}-${Number(m[2]) + 1}` : `${name}-2`;
  return next.slice(0, 40);
}

/** The proposed name: the id of the template, if it is a valid name. */
export function proposedName(t: { id: string }): string {
  return validTemplateName(t.id) ? t.id : "new";
}

/** A step that runs a program or a script (shell.*, core.script): shown before creating. */
export interface ProgramStep {
  file: string;
  /** Id of the step, if the file names one before its type. */
  step: string;
  type: string;
  /** Lines (1-based) of the step from its type to the end of its block. */
  lines: number[];
}

const programType = /^\s*(?:-\s+)?type:\s*["']?(shell\.[a-z]+|core\.script)["']?\s*$/;

/** The steps of the files that run programs or scripts, found line by line. */
export function programSteps(files: { path: string; content: string }[]): ProgramStep[] {
  const out: ProgramStep[] = [];
  for (const f of files) {
    const lines = f.content.split(/\r?\n/);
    let step = "";
    let stepIndent = -1;
    lines.forEach((line, i) => {
      // A new step (a list entry no deeper than the steps): its id, if any, follows.
      const item = /^(\s*)-\s/.exec(line);
      if (item && (stepIndent < 0 || item[1].length <= stepIndent)) {
        step = "";
        stepIndent = item[1].length;
      }
      const id = /^\s*(?:-\s+)?id:\s*["']?([\w-]+)/.exec(line);
      if (id) step = id[1];
      const m = programType.exec(line);
      if (!m) return;
      const indent = line.search(/\S/);
      const marked = [i + 1];
      // The fields of the step below its type (more indented, or "with:" at the same level).
      for (let j = i + 1; j < lines.length; j++) {
        const l = lines[j];
        if (l.trim() === "") continue;
        const ind = l.search(/\S/);
        if (ind < indent || (ind === indent && /^\s*-\s/.test(l))) break;
        if (/^\s*(program|args|script|command|file)\s*:/.test(l) || ind > indent + 2) marked.push(j + 1);
      }
      out.push({ file: f.path, step, type: m[1], lines: marked });
    });
  }
  return out;
}

/** A template just created (E32c2): what the recipe beside the canvas shows. */
export interface CreatedTemplate {
  template: TemplateDetail;
  name: string;
  result: TemplateResult;
}
