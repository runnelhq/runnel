import { useCallback, useEffect } from "react";
import { fetchProject, fetchVersion } from "../api";
import { fetchTree } from "../files";
import { reload, useLoad } from "../load";
import { reloadAfterSave } from "./tabs";

/** What the editor cannot start without is asked for again after this time while it could not be loaded. */
const retryAfter = 1000;

/** Asks again until there is data the first time; reports whether it could not be loaded yet. */
function useRetry({ data, error, reload }: { data: unknown; error: Error | null; reload: () => void }): boolean {
  const missing = data ? null : error;
  useEffect(() => {
    if (!missing) return;
    const timer = setTimeout(reload, retryAfter);
    return () => clearTimeout(timer);
  }, [missing, reload]);
  return !!missing;
}

/**
 * The project, its files and the version of the server. The project (its environments, the default environment)
 * follows its files: otherwise the run dialog keeps the environments of the start.
 */
export function useProject() {
  const project = useLoad("", fetchProject, { on: ["server", "tree", "project"], keep: { overErrors: true } });
  const tree = useLoad("", fetchTree, { on: ["server", "tree"], keep: { overErrors: true } });
  const version = useLoad("", fetchVersion, { on: ["server"] });
  const projectFailed = useRetry(project);
  useRetry(tree);
  const onSaved = useCallback((path: string, changed: boolean) => reload(...reloadAfterSave(path, changed)), []);
  return {
    project: project.data,
    /** The project could not be loaded yet: the editor works without the remembered tabs until then. */
    projectFailed,
    version: version.data?.version ?? null,
    tree: tree.data,
    treeError: tree.error && `Could not load the project files: ${tree.error.message}`,
    onSaved,
  };
}
