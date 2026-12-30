import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState, type MouseEvent as ReactMouseEvent } from "react";
import { matches } from "../../shortcuts";
import { newKinds, projectFile, suffixOf, type Entry, type NewKind } from "../../files";
import { ChevronIcon, ConnectionIcon, FolderIcon, KindIcon, PauseIcon, PlugIcon } from "../Icons";
import type { PluginInfo } from "../../plugins";
import { statusLook, useTestResult } from "../../tests";
import { entryInfo, type Editing, type Folders } from "./tree";
import { IconButton } from "../ui/Button";
import { rowTip, tip } from "../ui/Tooltip";

/** A file or folder of the tree with its folder open below it (mockup E4). */
export function Node(props: {
  entry: Entry;
  depth: number;
  selected: string | null;
  /** The row Tab stops at; the arrow keys go to the others (mockup E54). */
  tabStop: string | null;
  onOpen: (path: string) => void;
  menuOpen?: string;
  onMenu: (e: ReactMouseEvent, entry: Entry) => void;
  /** F2 on a row renames it. */
  onRename?: (entry: Entry) => void;
  /** Dragging rows onto folders moves them (E12); none: rows cannot be dragged. */
  drag?: {
    onStart: (entry: Entry, e: React.DragEvent) => void;
    onOver: (dir: string, e: React.DragEvent) => void;
    onDrop: (dir: string, e: React.DragEvent) => void;
    onEnd: () => void;
  };
  /** The folder a dragged row would be dropped into, and the path of the dragged row. */
  dropOver: string | null;
  dragging: string | null;
  editing: Editing | null;
  nameRow: React.ReactNode;
  onSubmit: (name: string) => Promise<string | null>;
  onCancel: () => void;
  /** Esc: the row gets the focus back. */
  onEscape: () => void;
  /** Types of the connection and trigger files by path, for their sign and tag (mockups S39b, E20). */
  connectionTypes: Map<string, string>;
  /** The sign of each connection type by type (catalog). */
  connectionIcons: Map<string, string | undefined>;
  /** Triggers are off in this editor (runnel serve --no-triggers, mockup E37): their type gets a pause symbol. */
  triggersOff?: boolean;
  /** The plugins by folder (e.g. plugins/<name>), with version and state (mockup S52). */
  plugins: Map<string, PluginInfo>;
  reveal: { path: string; seq: number } | null;
  marks?: Map<string, { text: string; title: string }>;
  folders: Folders;
  /** The row that gets the focus once it is there: the name typed in the tree had it before. */
  refocus: React.RefObject<string | null>;
}) {
  const { entry, depth, editing, folders } = props;
  const { isDir, isPluginDir, pluginFile, binary, dropDir } = entryInfo(entry);
  const typeTag = entry.kind === "connection" || entry.kind === "trigger" ? props.connectionTypes.get(entry.path) : undefined;
  const open = isDir && folders.isOpen(entry.path);
  const setOpen = (v: boolean) => folders.setOpen(entry.path, v);
  const row = useRef<HTMLDivElement>(null);
  // "Reveal in explorer": the folders of the file open, its row scrolls into view.
  const { reveal } = props;
  const showReveal = useEffectEvent((path: string) => {
    if (isDir && path.startsWith(entry.path + "/")) folders.setOpen(entry.path, true);
    if (path !== entry.path) return;
    row.current?.scrollIntoView?.({ block: "nearest" });
    row.current?.focus({ preventScroll: true });
  });
  useEffect(() => void (reveal && showReveal(reveal.path)), [reveal]);
  // Version and state of a plugin follow once GET /plugins answered.
  const plugin = isPluginDir ? props.plugins.get(entry.path) : undefined;
  const selected = (!isDir && entry.path === props.selected) || (pluginFile !== null && pluginFile === props.selected);
  const activate = () => (pluginFile ? props.onOpen(pluginFile) : isDir ? setOpen(!open) : binary ? undefined : props.onOpen(entry.path));
  const renaming = editing && "rename" in editing && editing.rename.path === entry.path;
  const { refocus } = props;
  useEffect(() => {
    if (renaming || refocus.current !== entry.path || !row.current) return;
    refocus.current = null;
    // Only if the focus was lost with the name, not when it is elsewhere by now.
    if (document.activeElement === document.body) row.current.focus({ preventScroll: true });
  });
  const creatingHere = editing && "create" in editing && editing.dir === entry.path;

  if (renaming) {
    const suffix = isDir ? "" : suffixOf(entry.path);
    return (
      <NameRow
        kind={null}
        entry={entry}
        initial={entry.name.slice(0, entry.name.length - suffix.length)}
        suffix={suffix}
        hint={() => "Enter renames · Esc cancels"}
        depth={depth}
        onSubmit={props.onSubmit}
        onCancel={props.onCancel}
        onEscape={props.onEscape}
      />
    );
  }
  return (
    <li role="treeitem" aria-label={entry.name} aria-expanded={isDir ? open : undefined} aria-selected={isDir ? undefined : selected}>
      <div
        ref={row}
        tabIndex={props.tabStop === entry.path ? 0 : -1}
        data-row={entry.path}
        {...rowTip(binary ? `${entry.path} – a binary file, not shown in the editor` : entry.unreadable ? `${entry.path} – this folder cannot be read, e.g. without permission` : entry.path)}
        draggable={!!props.drag && entry.path !== projectFile}
        onDragStart={(e) => props.drag?.onStart(entry, e)}
        onDragEnd={() => props.drag?.onEnd()}
        onDragOver={(e) => props.drag?.onOver(dropDir, e)}
        onDrop={(e) => props.drag?.onDrop(dropDir, e)}
        data-drop={isDir && props.dropOver === entry.path ? "" : undefined}
        onClick={activate}
        onContextMenu={(e) => props.onMenu(e, entry)}
        onKeyDown={(e) => {
          if (e.target !== e.currentTarget) return; // Enter on "⋯" opens its menu
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            activate();
          }
          if (matches(e, "rename") && props.onRename) {
            e.preventDefault();
            props.onRename(entry);
          }
        }}
        style={{ paddingLeft: 8 + depth * 18 }}
        className={rowClass({ selected, menuOpen: props.menuOpen === entry.path, dropHere: isDir && props.dropOver === entry.path, dragged: props.dragging === entry.path, binary })}
      >
        {isDir ? (
          <ChevronIcon
            open={open}
            width={12}
            height={12}
            className="text-muted-foreground"
            onClick={
              isPluginDir
                ? (e) => {
                    e.stopPropagation();
                    setOpen(!open);
                  }
                : undefined
            }
          />
        ) : (
          <span className="w-3" />
        )}
        <span className={selected ? "text-accent-foreground" : "text-muted-foreground"}>
          <RowIcon entry={entry} plugin={isPluginDir} connectionType={typeTag} icons={props.connectionIcons} />
        </span>
        <span className="truncate">{entry.name}</span>
        <RowEnd
          entry={entry}
          typeTag={typeTag}
          triggersOff={props.triggersOff}
          mark={props.marks?.get(entry.path)}
          plugin={plugin}
          count={isDir && !isPluginDir ? (entry.children?.length ?? 0) : undefined}
          menuOpen={props.menuOpen === entry.path}
          onMenu={(e) => {
            // The row gets the focus back when the menu closes: the button is hidden then.
            row.current?.focus({ preventScroll: true });
            props.onMenu(e, entry);
          }}
        />
      </div>
      {isDir && (open || creatingHere) && (
        <ul role="group" className="m-0 list-none p-0">
          {creatingHere && props.nameRow}
          {entry.children?.map((c) => (
            <Node key={c.path} {...props} entry={c} depth={depth + 1} />
          ))}
        </ul>
      )}
    </li>
  );
}

/** The sign of a row: plugin, folder, the type of a connection or the kind of the file. */
function RowIcon(props: { entry: Entry; plugin: boolean; connectionType?: string; icons: Map<string, string | undefined> }) {
  const { entry } = props;
  if (props.plugin) return <PlugIcon />;
  if (entry.type === "dir") return <FolderIcon />;
  if (entry.kind === "connection" && props.connectionType) return <ConnectionIcon icon={props.icons.get(props.connectionType)} />;
  return <KindIcon kind={entry.kind} />;
}

/** The classes of a row: selected, with its menu open, a folder to drop into, dragged or a binary file. */
function rowClass(s: { selected: boolean; menuOpen: boolean; dropHere: boolean; dragged: boolean; binary: boolean }): string {
  return (
    "group flex h-6.5 cursor-default items-center gap-1.5 rounded-sm pr-1 whitespace-nowrap outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring " +
    (s.selected ? "bg-accent font-medium text-accent-foreground" : s.menuOpen ? "bg-sidebar-accent" : "hover:bg-sidebar-accent") +
    (s.dropHere ? " bg-accent outline-1 outline-ring outline-dashed -outline-offset-1" : "") +
    (s.dragged ? " opacity-55" : "") +
    (s.binary ? " text-muted-foreground" : "")
  );
}

/** The end of a row: the type of a connection or trigger, the result of a test, a mark, the plugin or the number of entries, and "⋯". */
function RowEnd(props: {
  entry: Entry;
  typeTag?: string;
  triggersOff?: boolean;
  mark?: { text: string; title: string };
  plugin?: PluginInfo;
  /** The number of entries of a folder. */
  count?: number;
  menuOpen: boolean;
  onMenu: (e: ReactMouseEvent) => void;
}) {
  const { entry, typeTag, mark, plugin } = props;
  return (
    <span className="ml-auto inline-flex items-center gap-1">
      {typeTag &&
        (entry.kind === "trigger" && props.triggersOff ? (
          <span className="inline-flex items-center gap-0.75 font-mono text-2xs text-muted-foreground [&_svg]:stroke-[2.6]" {...tip("Triggers are off in this editor")} data-testid="trigger-off-tag">
            <PauseIcon width={8} height={8} />
            {typeTag}
          </span>
        ) : (
          <span className="font-mono text-2xs text-muted-foreground">{typeTag}</span>
        ))}
      {entry.kind === "test" && <TestMark path={entry.path} />}
      {mark && (
        <span data-testid="explorer-mark" {...tip(mark.title)} className="text-2xs font-semibold text-warning">
          {mark.text}
        </span>
      )}
      {plugin ? <PluginState plugin={plugin} /> : props.count !== undefined && <span className="text-2xs text-muted-foreground">{props.count}</span>}
      <IconButton
        size={20}
        onMuted
        label={`Actions for ${entry.name}`}
        tooltip="More actions"
        // Not a stop of Tab: it is hidden once the row loses the focus. The menu key and Shift+F10 open the menu of a row.
        tabIndex={-1}
        onClick={props.onMenu}
        className={props.menuOpen ? "visible" : "invisible group-hover:visible group-focus-visible:visible"}
      >
        ⋯
      </IconButton>
    </span>
  );
}

/** The name of a new or renamed file typed in the tree (mockup E11, state "name"). */
export function NameRow(props: {
  kind: NewKind | null;
  entry?: Entry;
  initial: string;
  /** The name typed so far, when the row was shown elsewhere before (the folder appeared later). */
  typed?: string | null;
  onType?: (name: string) => void;
  suffix: string;
  hint: (name: string) => string;
  depth: number;
  onSubmit: (name: string) => Promise<string | null>;
  onCancel: () => void;
  onEscape: () => void;
}) {
  const [name, setName] = useState(props.typed ?? props.initial);
  const wasTyped = props.typed != null;
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const ref = useRef<HTMLInputElement>(null);
  // Before the page is shown: a key typed right after the row moved must not get lost.
  useLayoutEffect(() => {
    const input = ref.current;
    input?.focus();
    // Typing goes on after what was typed; otherwise the proposed name is selected.
    if (wasTyped) input?.setSelectionRange(input.value.length, input.value.length);
    else input?.select();
  }, [wasTyped]);
  const local = (n: string) => (n.trim() === "" ? "The name is empty" : n.includes("/") || n.includes("\\") ? "The name must not contain / or \\" : null);
  const submit = async () => {
    const problem = local(name);
    if (problem) return setError(problem);
    setBusy(true);
    const err = await props.onSubmit(name.trim());
    setBusy(false);
    setError(err);
  };
  const kindIcon =
    props.kind === "folder" || props.entry?.type === "dir" ? (
      <FolderIcon />
    ) : (
      <KindIcon kind={props.kind ?? props.entry?.kind} />
    );
  return (
    <li role="treeitem" aria-selected={false}>
      <div style={{ paddingLeft: 8 + props.depth * 18 }} className="flex h-6.5 items-center gap-1.5 pr-2 whitespace-nowrap">
        <span className="w-3" />
        <span className="text-muted-foreground">{kindIcon}</span>
        <span
          className={
            "inline-flex h-5.5 min-w-0 flex-1 items-center overflow-hidden rounded-sm border bg-background px-1 outline-2 " +
            (error ? "border-destructive outline-danger-soft" : "border-ring outline-ring/25")
          }
        >
          {/* oxlint-disable-next-line runnel/raw-control -- renames in the row itself */}
          <input
            ref={ref}
            aria-label={props.kind ? `Name of the new ${newKinds[props.kind].label.toLowerCase()}` : `New name of ${props.entry?.name}`}
            aria-invalid={!!error}
            value={name}
            disabled={busy}
            onChange={(e) => {
              setName(e.target.value);
              props.onType?.(e.target.value);
              setError(null);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter") void submit();
              if (e.key === "Escape") props.onEscape();
            }}
            onBlur={() => !busy && props.onCancel()}
            // As wide as the name, so that it is shown from its start; the ending gives way.
            style={{ width: `${Math.max(name.length, 4) + 1}ch` }}
            className="max-w-full min-w-0 shrink-0 border-0 bg-transparent p-0 text-sm text-foreground outline-none"
          />
          {props.suffix && <span className="min-w-0 truncate text-sm text-muted-foreground">{props.suffix}</span>}
        </span>
      </div>
      <div className={"mt-0.5 mb-1 text-2xs " + (error ? "text-status-failed" : "text-muted-foreground")} style={{ paddingLeft: 46 + props.depth * 18 }}>
        {error ? `✖ ${error}` : props.hint(name)}
      </div>
    </li>
  );
}

/** Version and state of a plugin in its row (mockup S52): the sign never without its meaning. */
function PluginState({ plugin }: { plugin: PluginInfo }) {
  const [sign, tone, title] =
    plugin.state === "trusted"
      ? ["✔", "bg-success", "Trusted"]
      : plugin.state === "error"
        ? ["✖", "bg-status-failed", "Cannot start"]
        : ["!", "bg-warning", plugin.state === "changed" ? "Changed since trusted" : "Not trusted"];
  return (
    <>
      <span className="font-mono text-2xs text-muted-foreground">{plugin.version}</span>
      <span role="img" {...tip(title)} aria-label={title} data-testid={`plugin-state-${plugin.name}`} className={`inline-grid size-4 place-items-center rounded-full text-2xs font-bold text-background ${tone}`}>
        {sign}
      </span>
    </>
  );
}

/** The result of the last run of a test file in this session (mockup E46a): ✔, ✖ or !. */
function TestMark(props: { path: string }) {
  const { result, running } = useTestResult(props.path);
  if (running) return <span data-testid="test-mark" {...tip("Running")} className="size-2.25 animate-spin rounded-full border-2 border-primary border-r-transparent motion-reduce:animate-none" />;
  if (!result) return null;
  const look = statusLook[result.status];
  const color = { success: "text-success", danger: "text-status-failed", warning: "text-warning" }[look.tone];
  return (
    <span data-testid="test-mark" data-status={result.status} {...tip(look.label)} className={`text-2xs font-bold ${color}`}>
      {look.symbol}
    </span>
  );
}
