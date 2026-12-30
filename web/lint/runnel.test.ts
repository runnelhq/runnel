import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { expect, test } from "vitest";

/** What `npm run lint` says about the own rules for a file with this content: "<line> <rule>". */
function lint(content: string): string[] {
  const dir = mkdtempSync(join(tmpdir(), "runnel-lint-"));
  try {
    const file = join(dir, "Example.tsx");
    writeFileSync(file, content);
    const run = spawnSync(process.execPath, [resolve("node_modules/oxlint/bin/oxlint"), "--config", resolve(".oxlintrc.json"), "--format", "unix", file], { encoding: "utf8" });
    return [...run.stdout.matchAll(/:(\d+):\d+: .*\[\w+\/runnel\(([\w-]+)\)\]/g)].map((m) => `${m[1]} ${m[2]}`);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

test("own controls are reported, except rows, cards and exceptions with a reason", () => {
  expect(
    lint(`export const all = [
  <button key="1" type="button">Run</button>,
  <input key="2" aria-label="Name" />,
  <select key="3" aria-label="Mode" />,
  <textarea key="4" aria-label="Text" />,
  <button key="5" type="button" role="option" aria-selected={false}>a row</button>,
  <input key="6" type="radio" aria-label="One" />,
  <button key="7" type="submit" hidden />,
  // oxlint-disable-next-line runnel/raw-control -- sign on the canvas
  <button key="8" type="button">sign</button>,
];
`),
  ).toEqual(["2 raw-control", "3 raw-control", "4 raw-control", "5 raw-control"]);
});

test("fixed text sizes are reported, those of the tokens are not", () => {
  expect(
    lint(`export const all = (on: boolean) => [
  <b key="1" className="text-[9px]">a</b>,
  <b key="2" className={\`p-1 text-[0.7rem] \${on ? "font-bold" : ""}\`}>b</b>,
  <b key="3" style={{ fontSize: 10 }}>c</b>,
  <b key="4" className="text-2xs text-[var(--primary)] tracking-[.1em]">d</b>,
];
`),
  ).toEqual(["2 fixed-text-size", "3 fixed-text-size", "4 fixed-text-size"]);
});
