import { useCallback } from "react";
import { runTest, useTestResult } from "../../tests";

/**
 * A test file (E46b): its last result in this session and "Run test", which saves changes
 * first because the server runs the saved file.
 */
export function useTestFile(opts: { path: string; isTest: boolean; save: () => Promise<boolean>; setEditError: (message: string | null) => void }) {
  const { path, isTest, save, setEditError } = opts;
  const { result, running } = useTestResult(path);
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
  return { result, running, run };
}
