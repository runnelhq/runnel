import { useCallback, useState } from "react";
import { fetchFile, saveFile } from "../../files";
import { runTest, useTestResult, type TestChange } from "../../tests";

/** A file "Accept actual" writes, with the text it replaces. */
export interface AcceptFile extends TestChange {
  before: string;
  etag: string;
  encoding: string;
}

/** The dialog "Accept actual" (mockup E46a, state accept): loading, the changes, or why there are none. */
export interface AcceptState {
  loading: boolean;
  files: AcceptFile[];
  notAccepted?: string;
  error?: string;
  writing?: boolean;
}

/**
 * A test file (E46b): its last result in this session, "Run test", which saves changes
 * first because the server runs the saved file, and "Accept actual" (E46b3): the files
 * runnel test --update would write, shown before they are written.
 */
export function useTestFile(opts: {
  path: string;
  isTest: boolean;
  save: () => Promise<boolean>;
  reload: () => void;
  setEditError: (message: string | null) => void;
}) {
  const { path, isTest, save, reload, setEditError } = opts;
  const { result, running } = useTestResult(path);
  const [accept, setAccept] = useState<AcceptState | null>(null);
  const run = useCallback(async () => {
    if (!isTest || running) return;
    if (!(await save())) return;
    setEditError(null);
    try {
      await runTest(path);
    } catch (err) {
      setEditError(`The test could not run: ${(err as Error).message}`);
    }
  }, [isTest, running, save, path, setEditError]);

  // The test runs again with accept: the changes belong to the file as saved now.
  const startAccept = useCallback(async () => {
    if (!isTest || running) return;
    if (!(await save())) return;
    setAccept({ loading: true, files: [] });
    try {
      const res = await runTest(path, true);
      const files = await Promise.all(
        (res.changes ?? []).map(async (c) => {
          const f = await fetchFile(c.path);
          return { ...c, before: f.text, etag: f.etag ?? "*", encoding: f.encoding };
        }),
      );
      setAccept({
        loading: false,
        files,
        notAccepted: res.notAccepted ?? (res.status === "failed" ? undefined : "The test has no differences to accept."),
      });
    } catch (err) {
      setAccept({ loading: false, files: [], error: (err as Error).message });
    }
  }, [isTest, running, save, path]);

  // Writes the files with the ETags they were read with: a file changed since then is not overwritten.
  const confirmAccept = useCallback(
    async (again: boolean) => {
      if (!accept || accept.files.length === 0) return;
      setAccept({ ...accept, writing: true });
      try {
        for (const f of accept.files) await saveFile(f.path, f.content, f.etag, f.encoding);
      } catch (err) {
        setAccept({ ...accept, writing: false, error: `Could not write: ${(err as Error).message}` });
        return;
      }
      setAccept(null);
      reload();
      if (!again) return;
      try {
        await runTest(path);
      } catch (err) {
        setEditError(`The test could not run: ${(err as Error).message}`);
      }
    },
    [accept, reload, path, setEditError],
  );

  return { result, running, run, accept, startAccept, confirmAccept, cancelAccept: () => setAccept(null) };
}
