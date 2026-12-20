import { useEffect, useRef } from "react";
import { refreshCatalog, useConnectionTypes } from "../../catalog";
import type { Entry } from "../../files";
import { useTriggers } from "../../forms";
import { usePlugins } from "../../plugins";
import { useConnections } from "../../reference";
import { flatten } from "./tree";

/**
 * What the rows of the tree show besides their names: the types of connections and triggers,
 * the plugins with version and state; and all entries. Keeps the catalog in step with the
 * plugins and composite actions of the project.
 */
export function useTreeInfo(tree: Entry | null) {
  const connections = useConnections(tree);
  const triggers = useTriggers(tree);
  // Connections and triggers show their type (mockups S39b, E20).
  const connectionTypes = new Map([...(connections ?? []).map((c) => [c.file, c.type] as const), ...(triggers?.triggers ?? []).map((t) => [t.file, t.type] as const)]);
  const catalogTypes = useConnectionTypes();
  const connectionIcons = new Map([...catalogTypes].map(([type, c]) => [type, c.icon] as const));
  // Plugins show their version and state (mockup S52).
  const { info: pluginsInfo, reload: reloadPlugins } = usePlugins(tree);
  // Approvals live outside the project (runnel plugins trust in a terminal): checked again
  // when the editor gets the focus back.
  useEffect(() => {
    window.addEventListener("focus", reloadPlugins);
    return () => window.removeEventListener("focus", reloadPlugins);
  }, [reloadPlugins]);
  const plugins = new Map((pluginsInfo?.plugins ?? []).map((p) => [p.folder, p] as const));
  // A plugin trusted, untrusted or changed (also outside the editor, e.g. with runnel
  // plugins trust): the palette, the panel and the checks of open files follow.
  const pluginsKey = pluginsInfo ? pluginsInfo.plugins.map((p) => `${p.name}:${p.state}:${p.hash ?? ""}`).join(",") : null;
  const lastPluginsKey = useRef<string | null>(null);
  useEffect(() => {
    if (pluginsKey === null) return;
    if (lastPluginsKey.current !== null && lastPluginsKey.current !== pluginsKey) refreshCatalog();
    lastPluginsKey.current = pluginsKey;
  }, [pluginsKey]);

  const all = flatten(tree);
  // A composite action added, removed or changed (ADR 0034): its type in the palette and
  // the panel, and the checks of open files, follow (by path and size of its file).
  const actionsKey = all
    .filter((e) => e.kind === "action")
    .map((e) => `${e.path}:${e.size ?? ""}`)
    .join(",");
  const lastActionsKey = useRef<string | null>(null);
  useEffect(() => {
    if (!tree) return;
    if (lastActionsKey.current !== null && lastActionsKey.current !== actionsKey) refreshCatalog();
    lastActionsKey.current = actionsKey;
  }, [actionsKey, tree]);
  return { all, connectionTypes, connectionIcons, plugins, triggersOff: !!triggers?.off };
}
