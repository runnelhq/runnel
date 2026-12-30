import { useCallback } from "react";
import { fetchProject, fetchVersion } from "../api";
import { fetchTree } from "../files";
import { reload, useLoad } from "../load";
import { reloadAfterSave } from "./tabs";

/**
 * The project, its files and the version of the server. The project (its environments, the default environment)
 * follows its files: otherwise the run dialog keeps the environments of the start.
 */
export function useProject() {
  const project = useLoad("", fetchProject, { on: ["server", "tree", "project"] });
  const tree = useLoad("", fetchTree, { on: ["server", "tree"], keep: { overErrors: true } });
  const version = useLoad("", fetchVersion, { on: ["server"] });
  const onSaved = useCallback((path: string, changed: boolean) => reload(...reloadAfterSave(path, changed)), []);
  return {
    project: project.data,
    // The project has been asked for once (it may fail): the remembered tabs depend on its folder.
    projectLoaded: project.done,
    version: version.data?.version ?? null,
    tree: tree.data,
    treeError: tree.error && `Could not load the project files: ${tree.error.message}`,
    onSaved,
  };
}
