import { useEffect, useState } from "react";
import { apiBase } from "./api";
import { validNames } from "./rules";

/** An entry of the project tree (GET /projects/current/tree). */
export interface Entry {
  name: string;
  path: string;
  type: "dir" | "file";
  kind?: FileKind;
  size?: number;
  children?: Entry[];
  /** A folder whose entries cannot be read, e.g. without permission. */
  unreadable?: boolean;
}

/** Kinds of files; documents (.md) and images since E17. */
export type FileKind = "workflow" | "pipeline" | "project" | "environment" | "trigger" | "connection" | "plugin" | "action" | "test" | "document" | "image" | "binary" | "runs" | "other";

/** Error of the file API with its HTTP status (404: file not found). */
export class APIError extends Error {
  readonly status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

async function check(res: Response): Promise<Response> {
  if (res.ok) return res;
  let msg = `${res.status} ${res.statusText}`;
  try {
    msg = ((await res.json()) as { error?: string }).error ?? msg;
  } catch {
    // body is not JSON
  }
  throw new APIError(msg, res.status);
}

export async function fetchTree(): Promise<Entry> {
  const res = await check(await fetch(`${apiBase}/projects/current/tree`));
  return (await res.json()) as Entry;
}

/** A file as shown in the editor. */
export interface FileContent {
  text: string;
  encoding: string;
  etag: string | null;
}

/** Encodes each path segment, keeping the "/" separators. */
export const fileURL = (path: string) =>
  `${apiBase}/files/${path.split("/").map(encodeURIComponent).join("/")}`;

export async function fetchFile(path: string): Promise<FileContent> {
  const res = await check(await fetch(fileURL(path), { cache: "no-store" }));
  const bytes = new Uint8Array(await res.arrayBuffer());
  return { ...decode(bytes), etag: res.headers.get("ETag") };
}

/** A file as it is, e.g. an image to show (R8). */
export async function fetchBlob(path: string): Promise<Blob> {
  const res = await check(await fetch(fileURL(path), { cache: "no-store" }));
  return res.blob();
}

/**
 * Decodes a file like the runner reads it: UTF-8 (with or without BOM) or UTF-16 with
 * BOM. Anything else is shown as Windows-1252, the usual legacy encoding on Windows.
 */
export function decode(bytes: Uint8Array): { text: string; encoding: string } {
  if (bytes[0] === 0xef && bytes[1] === 0xbb && bytes[2] === 0xbf) {
    return { text: new TextDecoder("utf-8").decode(bytes.subarray(3)), encoding: "UTF-8 with BOM" };
  }
  if (bytes[0] === 0xff && bytes[1] === 0xfe) {
    return { text: new TextDecoder("utf-16le").decode(bytes.subarray(2)), encoding: "UTF-16 LE" };
  }
  if (bytes[0] === 0xfe && bytes[1] === 0xff) {
    return { text: new TextDecoder("utf-16be").decode(bytes.subarray(2)), encoding: "UTF-16 BE" };
  }
  try {
    return { text: new TextDecoder("utf-8", { fatal: true }).decode(bytes), encoding: "UTF-8" };
  } catch {
    return { text: new TextDecoder("windows-1252").decode(bytes), encoding: "Windows-1252" };
  }
}

/** Characters of Windows-1252 in 0x80–0x9F that differ from Latin-1 (WHATWG), by character. */
const cp1252: Record<string, number> = Object.fromEntries(
  [..."€‚ƒ„…†‡ˆ‰Š‹ŒŽ‘’“”•–—˜™š›œžŸ"].map((c, i) => [c, [0x80, 0x82, 0x83, 0x84, 0x85, 0x86, 0x87, 0x88, 0x89, 0x8a, 0x8b, 0x8c, 0x8e, 0x91, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98, 0x99, 0x9a, 0x9b, 0x9c, 0x9e, 0x9f][i]]),
);

/** A character the encoding of a file cannot hold, with its place. */
export class EncodeError extends Error {
  constructor(char: string, line: number, column: number, encoding: string) {
    const code = `U+${char.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0")}`;
    super(`the character "${char}" (${code}) in line ${line}, column ${column} cannot be saved in ${encoding}; remove it, or convert the file to UTF-8 in another editor`);
  }
}

/**
 * Encodes text in the encoding it was read with (see decode), so that saving keeps the
 * encoding of the file (K13): UTF-8 with or without BOM, UTF-16 LE/BE with BOM or
 * Windows-1252. A character Windows-1252 cannot hold is an EncodeError, not replaced.
 */
export function encode(text: string, encoding: string): Uint8Array<ArrayBuffer> {
  switch (encoding) {
    case "UTF-8 with BOM":
      return concat([0xef, 0xbb, 0xbf], new TextEncoder().encode(text));
    case "UTF-16 LE":
    case "UTF-16 BE": {
      const out = new Uint8Array(2 + text.length * 2);
      const le = encoding === "UTF-16 LE";
      const put = (i: number, u: number) => {
        out[i] = le ? u & 0xff : u >> 8;
        out[i + 1] = le ? u >> 8 : u & 0xff;
      };
      put(0, 0xfeff);
      for (let i = 0; i < text.length; i++) put(2 + i * 2, text.charCodeAt(i));
      return out;
    }
    case "Windows-1252": {
      const out = new Uint8Array(text.length);
      let n = 0;
      let line = 1;
      let column = 1;
      for (const c of text) {
        const u = c.codePointAt(0)!;
        // Bytes 0x81, 0x8D, 0x8F, 0x90 and 0x9D are read as the control characters of the same code.
        const b = u < 0x80 || (u >= 0xa0 && u <= 0xff) || [0x81, 0x8d, 0x8f, 0x90, 0x9d].includes(u) ? u : cp1252[c];
        if (b === undefined) throw new EncodeError(c, line, column, encoding);
        out[n++] = b;
        if (c === "\n") {
          line++;
          column = 1;
        } else column++;
      }
      return out.subarray(0, n);
    }
  }
  return new TextEncoder().encode(text);
}

function concat(head: number[], body: Uint8Array): Uint8Array<ArrayBuffer> {
  const out = new Uint8Array(head.length + body.length);
  out.set(head);
  out.set(body, head.length);
  return out;
}

/** Kinds of building blocks (ADR 0032): a file <name>.<kind>.yaml anywhere in the project. */
export type BlockKind = "workflow" | "pipeline" | "environment" | "connection" | "trigger" | "plugin" | "action";

export const blockKinds: BlockKind[] = ["workflow", "pipeline", "environment", "connection", "trigger", "plugin", "action"];

/** The ending of the file of a building block, e.g. ".connection.yaml". */
export const blockEnding = (kind: BlockKind) => `.${kind}.yaml`;

/** Valid names of building blocks: lowercase letters, digits and "-", starting with a letter (ADR 0032). */
export const blockNamePattern = validNames.block;

/** The problem of a name for a building block, or null if it is valid. */
export const blockNameProblem = (name: string) =>
  name === "" ? "The name is empty" : blockNamePattern.test(name) ? null : "Use lowercase letters, digits and “-”, starting with a letter";

const baseOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);

/** The kind of building block of a file by the ending of its name (ADR 0032), or null. */
export function blockKindOf(path: string): BlockKind | null {
  const base = baseOf(path);
  for (const k of blockKinds) if (base.length > blockEnding(k).length && base.endsWith(blockEnding(k))) return k;
  return null;
}

/** The name of a building block: its file name without the ending (crm/erp.connection.yaml → erp). */
export function blockName(path: string): string {
  const kind = blockKindOf(path);
  const base = baseOf(path);
  return kind ? base.slice(0, base.length - blockEnding(kind).length) : base.replace(/\.ya?ml$/, "");
}

/** The folder of a file ("" in the project folder). */
export const folderOf = (path: string) => (path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "");

/** A building block of the project: name, file and folder. */
export interface Block {
  name: string;
  path: string;
  folder: string;
}

/** The building blocks of a kind among the files of the project, sorted by name. */
export function blocksOf(files: Iterable<string>, kind: BlockKind): Block[] {
  const out: Block[] = [];
  for (const p of files) if (blockKindOf(p) === kind) out.push({ name: blockName(p), path: p, folder: folderOf(p) });
  return out.sort((a, b) => a.name.localeCompare(b.name) || a.path.localeCompare(b.path));
}

/**
 * The files of the project as the explorer last loaded them, for parts of the editor that
 * look up a building block by name (e.g. the file of an environment) without the tree.
 */
let projectFiles: string[] = [];
const projectFilesListeners = new Set<(files: string[]) => void>();

export function setProjectFiles(files: Iterable<string>) {
  projectFiles = [...files];
  projectFilesListeners.forEach((l) => l(projectFiles));
}

/** The files of the project as last loaded, outside of a component (e.g. for a shortcut). */
export const projectFilesNow = (): string[] => projectFiles;

/** useProjectFiles returns the files of the project, again after each change of the tree. */
export function useProjectFiles(): string[] {
  const [files, setFiles] = useState(projectFiles);
  useEffect(() => {
    projectFilesListeners.add(setFiles);
    setFiles(projectFiles);
    return () => void projectFilesListeners.delete(setFiles);
  }, []);
  return files;
}

/** The usual folder of a kind of building block, as runnel init creates it. */
export const defaultFolder: Record<BlockKind, string> = {
  workflow: "workflows",
  pipeline: "pipelines",
  environment: "environments",
  connection: "connections",
  trigger: "triggers",
  plugin: "plugins",
  action: "actions",
};

/**
 * The file of a building block by its name (unique per kind, ADR 0032); without such a
 * file, where it would be in the usual folder of its kind.
 */
export function blockFile(kind: BlockKind, name: string, files: Iterable<string> = projectFiles): string {
  const found = blocksOf(files, kind).find((b) => b.name === name)?.path;
  if (found) return found;
  return kind === "plugin" ? `plugins/${name}/${name}.plugin.yaml` : `${defaultFolder[kind]}/${name}${blockEnding(kind)}`;
}

/** The additional text of a building block in a Select: its folder (ADR 0032); none in the project folder. */
export const folderHint = (folder: string | undefined) => (folder ? `${folder}/` : undefined);

/** The environments as entries of a Select, also current, if the project has none of this name. */
export function environmentOptions(names: string[], current: string | undefined, files: Iterable<string> = projectFiles) {
  const blocks = blocksOf(files, "environment");
  return [...new Set([...names, ...(current ? [current] : [])])].map((e) => ({ value: e, label: e, hint: folderHint(blocks.find((b) => b.name === e)?.folder) }));
}

/** The text of a building block in a choice: its name, with its folder as additional text (ADR 0032). */
export function blockLabel(name: string, file?: string): string {
  const folder = file ? folderOf(file) : "";
  return folder ? `${name} · ${folder}/` : name;
}

/** Kind of a file by its path, as the server classifies it: building blocks by the ending of the file name (ADR 0032). */
export function kindOf(path: string): FileKind {
  if (path === ":runs") return "runs"; // the tab with the list of runs (S26e1)
  const block = blockKindOf(path);
  if (block) return block;
  if (path === "project.yaml") return "project";
  if (isTest(path)) return "test";
  if (/\.md$/i.test(path)) return "document";
  if (isImage(path)) return "image";
  if (isBinary(path)) return "binary";
  return "other";
}

export const kindLabel: Record<FileKind, string> = {
  workflow: "Workflow",
  pipeline: "Pipeline",
  project: "Project",
  environment: "Environment",
  trigger: "Trigger",
  connection: "Connection",
  plugin: "Plugin",
  action: "Composite action",
  test: "Test",
  document: "Document",
  image: "Image",
  binary: "Binary file",
  runs: "Runs",
  other: "File",
};

/** The name of a tab: the file name, "Runs" for the list of runs (S26e1). */
export const tabName = (path: string) => (path === ":runs" ? "Runs" : path.slice(path.lastIndexOf("/") + 1));

/** Images the editor shows (as the server's fileKind "image", E17, R8); SVG only as <img>, which runs no scripts. */
export const isImage = (path: string) => /\.(png|jpe?g|gif|webp|svg)$/i.test(path);

/**
 * Files the editor does not open (as the server's fileKind "binary"): programs, libraries,
 * archives, databases and office documents, e.g. the program of a plugin (S52).
 */
export const isBinary = (path: string) =>
  /\.(exe|dll|so|dylib|bin|msi|com|sys|zip|7z|gz|tgz|tar|rar|jar|class|pyc|db|sqlite3?|mdb|accdb|xlsx|xls|xlsm|docx|doc|pptx|pdf)$/i.test(path);

/** Test files (ADR 0033): <name>.test.yaml anywhere in the project, as the server's fileKind "test". */
export const isTest = (path: string) => {
  const base = path.slice(path.lastIndexOf("/") + 1);
  return base.length > ".test.yaml".length && base.endsWith(".test.yaml");
};

export const isYAML = (path: string) => /\.ya?ml$/i.test(path);

/** Full path of a project file for the clipboard, with the separator of the project directory. */
export function fullPath(dir: string, path: string): string {
  const sep = dir.includes("\\") ? "\\" : "/";
  return dir.replace(/[\\/]+$/, "") + sep + path.split("/").join(sep);
}

/**
 * Saves a file in its encoding (see encode; a character it cannot hold is an EncodeError
 * before anything is sent). etag is the ETag the text was loaded with ("*" overwrites
 * without check). A file changed in the meantime fails with APIError status 412. Returns
 * the new ETag.
 */
export async function saveFile(path: string, text: string, etag: string, encoding = "UTF-8"): Promise<string> {
  const body = encode(text, encoding);
  const res = await check(
    await fetch(fileURL(path), { method: "PUT", headers: { "If-Match": etag, "Content-Type": "application/octet-stream" }, body }),
  );
  return res.headers.get("ETag") ?? "*";
}

const encodePath = (path: string) => path.split("/").map(encodeURIComponent).join("/");
const postJSON = (url: string, body: unknown) =>
  fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

/** Creates a file; fails if it exists (E11). */
export async function createFile(path: string, text: string): Promise<void> {
  await check(await fetch(fileURL(path), { method: "PUT", headers: { "Content-Type": "application/octet-stream" }, body: text }));
}

/** Deletes a file for good (E11). */
export async function deleteFile(path: string): Promise<void> {
  await check(await fetch(fileURL(path), { method: "DELETE", headers: { "If-Match": "*" } }));
}

export async function createFolder(path: string): Promise<void> {
  await check(await postJSON(`${apiBase}/folders`, { path }));
}

/** Deletes an empty folder. */
export async function deleteFolder(path: string): Promise<void> {
  await check(await fetch(`${apiBase}/folders/${encodePath(path)}`, { method: "DELETE" }));
}

/** A reference to change when renaming: its file and line. */
export interface ReferenceKey {
  file: string;
  line: number;
}

export interface RenameResult {
  path: string;
  /** Files whose references were changed, at their new place. */
  updated: string[];
  notUpdated: (ReferenceKey & { reason: string })[];
}

/** Renames or moves a file or folder within the project; the given references are changed to the new name (E12, ADR 0032). */
export async function renamePath(from: string, to: string, references: ReferenceKey[] = []): Promise<RenameResult> {
  const res = await check(await postJSON(`${apiBase}/rename`, { from, to, references }));
  return (await res.json()) as RenameResult;
}

/** A saved file that refers to another one by name (ADR 0032), e.g. a trigger that starts it. */
export interface Reference {
  file: string;
  what: string;
  /** The field with the name: "workflow", "pipeline", "onError", "connection" or "type" (a step calling a composite action). */
  field: string;
  /** The file referred to; for a folder one of its files. */
  target: string;
  /** The name as written in the file. */
  value: string;
  line: number;
}

/** Where a path is after from was renamed or moved to to. */
export function movedPath(p: string, from: string, to: string): string {
  return p === from ? to : p.startsWith(from + "/") ? to + p.slice(from.length) : p;
}

export async function fetchReferences(path: string): Promise<Reference[]> {
  const res = await check(await fetch(`${apiBase}/references/${encodePath(path)}`));
  return ((await res.json()) as { references: Reference[] }).references;
}

/** What can be created in the explorer (mockup E11), with its usual folder and file name ending. */
export type NewKind = "workflow" | "pipeline" | "action" | "trigger" | "environment" | "document" | "file" | "folder";

export const newKinds: Record<NewKind, { label: string; folder: string; suffix: string; name: string }> = {
  workflow: { label: "Workflow", folder: "workflows", suffix: ".workflow.yaml", name: "new-workflow" },
  pipeline: { label: "Pipeline", folder: "pipelines", suffix: ".pipeline.yaml", name: "new-pipeline" },
  action: { label: "Building block", folder: "actions", suffix: ".action.yaml", name: "new-block" },
  trigger: { label: "Trigger", folder: "triggers", suffix: ".trigger.yaml", name: "new-trigger" },
  environment: { label: "Environment", folder: "environments", suffix: ".environment.yaml", name: "new-environment" },
  document: { label: "Document", folder: "docs", suffix: ".md", name: "new-document" },
  file: { label: "File", folder: "", suffix: "", name: "new-file.csv" },
  folder: { label: "Folder", folder: "", suffix: "", name: "new-folder" },
};

/**
 * The text of a new file: a small valid template (decision for mockup E11). The name of a
 * building block is its file name (ADR 0032); the file has no field name.
 */
export function template(kind: NewKind, name: string): string {
  const head = (k: string) => `kind: ${k}\napiVersion: runnel/v1\n`;
  switch (kind) {
    case "workflow":
      return head("Workflow") + "actions:\n  - id: start\n    type: core.start\nlayout:\n  start: { x: 40, y: 120 }\n";
    case "pipeline":
      return head("Pipeline") + "transforms:\n  - id: rows\n    type: core.generate-rows\n    with:\n      count: 3\nlayout:\n  rows: { x: 40, y: 120 }\n";
    case "action":
      // A composite action (ADR 0034): its label is the name in the palette, e.g. new-block → New Block.
      return (
        head("Action") +
        `label: ${name.split(/[-_]+/).filter(Boolean).map((w) => w[0].toUpperCase() + w.slice(1)).join(" ") || name}\n` +
        "actions:\n  - id: start\n    type: core.start\nlayout:\n  start: { x: 40, y: 120 }\n"
      );
    case "environment":
      return head("Environment") + "variables: {}\n";
    case "document":
      return `# ${name}\n`;
  }
  return "";
}

export const projectFile = "project.yaml";

/**
 * A new project.yaml (when it was deleted outside the editor): named after the project
 * folder, with characters other than letters, digits, "-" and "_" replaced by "-".
 */
export function projectTemplate(projectDir: string | null): string {
  const folder = (projectDir ?? "").split(/[\\/]/).filter(Boolean).pop() ?? "";
  const name = folder.replace(/[^A-Za-z0-9_-]+/g, "-").replace(/^-+|-+$/g, "") || "project";
  return `kind: Project\napiVersion: runnel/v1\nname: ${name}\n`;
}

/** The name ending of a file for renaming: the ending of a building block stays as it is. */
export function suffixOf(path: string): string {
  const kind = blockKindOf(path);
  return kind ? blockEnding(kind) : "";
}
