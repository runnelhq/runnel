import { useCallback, useEffect, useState } from "react";
import { fetchProject, fetchVersion, type ProjectInfo } from "../api";
import { refreshCatalog } from "../catalog";
import { reloadReference } from "../expressions";
import { fetchTree, type Entry } from "../files";
import { reloadAfterSave } from "./tabs";

/**
 * The project, its files and the version of the server, loaded at the start and again on every reconnect (epoch):
 * the server may have been restarted and files may have changed. varsKey changes whenever the variables of the
 * project may have.
 */
export function useProject(epoch: number) {
  const [project, setProject] = useState<ProjectInfo | null>(null);
  // The project has been asked for once (it may fail): the remembered tabs depend on its folder.
  const [projectLoaded, setProjectLoaded] = useState(false);
  const [version, setVersion] = useState<string | null>(null);
  const [tree, setTree] = useState<Entry | null>(null);
  const [treeError, setTreeError] = useState<string | null>(null);
  // The variables of the project (E18a), loaded again after every save and file change.
  const [varsKey, setVarsKey] = useState(0);
  const bumpVars = useCallback(() => setVarsKey((k) => k + 1), []);

  // The project (its environments, the default environment) is loaded again whenever the
  // files of the project are: after creating, renaming or deleting files in the explorer and
  // after saving project.yaml or an environment. Otherwise the run dialog keeps the
  // environments of the start.
  const loadProject = useCallback(() => {
    fetchProject()
      .then(setProject, () => setProject(null))
      .finally(() => setProjectLoaded(true));
    setVarsKey((k) => k + 1);
    // The variables offered in ${…} and the expression editor come from the same files.
    reloadReference();
  }, []);
  const loadTree = useCallback(() => {
    loadProject();
    fetchTree().then(
      (t) => {
        setTree(t);
        setTreeError(null);
      },
      (err: unknown) => setTreeError(`Could not load the project files: ${err instanceof Error ? err.message : err}`),
    );
  }, [loadProject]);
  // What else shows a file follows once it is saved: the project, the explorer (types of
  // connections, state of plugins) and the palette (head of a composite action).
  const onSaved = useCallback(
    (path: string, changed: boolean) => {
      const reload = reloadAfterSave(path, changed);
      if (reload.project) loadProject();
      if (reload.tree) loadTree();
      if (reload.vars) bumpVars();
      if (reload.catalog) refreshCatalog();
    },
    [loadProject, loadTree, bumpVars],
  );
  // Loading does not wait for the event stream.
  useEffect(() => {
    fetchVersion().then((v) => setVersion(v.version), () => setVersion(null));
    loadTree();
  }, [epoch, loadTree]);
  return { project, projectLoaded, version, tree, treeError, varsKey, loadTree, onSaved };
}
