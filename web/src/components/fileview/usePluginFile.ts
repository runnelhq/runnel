import { useCallback, useEffect, useState } from "react";
import { refreshCatalog } from "../../catalog";
import { pluginOf, trustPlugin, usePlugins, type PluginInfo } from "../../plugins";
import type { Setter } from "./types";

/**
 * The plugin of a <name>.plugin.yaml (S52b1, ADR 0032): loaded again after each save and reconnect; trusting,
 * removing the approval and checking it again update the explorer, the palette and the checks.
 * Also the plugin of a composite action in its folder (block, S129c), e.g. for its version.
 */
export function usePluginFile(opts: {
  path: string;
  isPlugin: boolean;
  /** The plugin whose folder holds the file, a composite action of it; null otherwise. */
  block: string | null;
  epoch: number;
  etag: string | undefined;
  onReloadExplorer: () => void;
  setEditError: Setter<string | null>;
}) {
  const { path, isPlugin, block, epoch, etag, onReloadExplorer, setEditError } = opts;
  const plugins = usePlugins(isPlugin || block ? `${epoch}:${etag ?? ""}` : null);
  const [pluginOverride, setPluginOverride] = useState<PluginInfo | null>(null);
  const [trusting, setTrusting] = useState<"dialog" | "busy" | null>(null);
  const pluginName = isPlugin ? pluginOf(path) : block;
  const pluginInfo: PluginInfo | null | undefined = !pluginName
    ? undefined
    : pluginOverride?.name === pluginName
      ? pluginOverride
      : plugins.info
        ? (plugins.info.plugins.find((x) => x.name === pluginName) ?? null)
        : plugins.error
          ? null
          : undefined;
  useEffect(() => setPluginOverride(null), [plugins.info]);
  const pluginAction = useCallback(
    async (act: () => Promise<PluginInfo>, failure: string) => {
      try {
        setPluginOverride(await act());
        onReloadExplorer(); // the state in the explorer
        refreshCatalog(); // its types in the palette and the panel, the checks of open files
      } catch (e) {
        setEditError(`${failure}: ${(e as Error).message}`);
        plugins.reload();
      }
    },
    [onReloadExplorer, plugins, setEditError],
  );
  const trust = useCallback(async () => {
    if (!pluginInfo?.hash) return;
    setTrusting("busy");
    await pluginAction(() => trustPlugin(pluginInfo.name, pluginInfo.hash!), "Could not trust the plugin");
    setTrusting(null);
  }, [pluginInfo, pluginAction]);
  return { plugins, pluginInfo, pluginAction, trusting, setTrusting, trust };
}
