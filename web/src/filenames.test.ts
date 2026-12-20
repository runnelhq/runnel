import { readdirSync } from "node:fs";
import { join, relative } from "node:path";
import { describe, expect, it } from "vitest";

// Files of the editor whose import paths differ only in case (e.g. schemaField.ts and
// SchemaField.tsx) are the same file on Windows and macOS: the build fails there while it
// passes on Linux.
const root = join(import.meta.dirname, "..");

function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? files(join(dir, e.name)) : [relative(root, join(dir, e.name))],
  );
}

/** The import path of a file: without the extension of a module. */
function importPath(file: string): string {
  return file.replace(/\.(tsx?|jsx?)$/, "").replaceAll("\\", "/");
}

describe("file names", () => {
  it("differ in more than case", () => {
    const seen = new Map<string, string>();
    const clashes: string[] = [];
    for (const dir of ["src", "e2e"]) {
      for (const f of files(join(root, dir))) {
        const key = importPath(f).toLowerCase();
        const other = seen.get(key);
        if (other !== undefined && importPath(other) !== importPath(f)) {
          clashes.push(`${other} and ${f}`);
        }
        seen.set(key, f);
      }
    }
    expect(clashes).toEqual([]);
  });
});
