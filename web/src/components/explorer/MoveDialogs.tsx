import { useState } from "react";
import { blockName, createFolder, movedPath, type Entry } from "../../files";
import { Dialog } from "../Dialog";
import { FolderIcon, MoveIcon, PlusIcon, ProjectIcon } from "../Icons";
import { baseName, parentOf, segments, type Moving } from "./tree";

/** "Move to…": choose the folder, a new one can be created there (mockup E12, state "moveto"). */
export function MoveDialog(props: {
  entry: Entry;
  folders: string[];
  exists: (path: string) => boolean;
  onCancel: () => void;
  onReload: () => void;
  onMove: (dir: string) => void;
}) {
  const { entry } = props;
  const current = parentOf(entry.path);
  const [created, setCreated] = useState<string[]>([]);
  const [selected, setSelected] = useState<string | null>(null);
  const [naming, setNaming] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inside = (dir: string) => entry.type === "dir" && (dir === entry.path || dir.startsWith(entry.path + "/"));
  const folders = ["", ...[...new Set([...props.folders, ...created])].filter((d) => !inside(d)).sort(segments)];
  // The current folder can be chosen to create a folder in it, not to move there.
  const to = selected === null || selected === current ? null : (selected ? selected + "/" : "") + entry.name;
  const taken = to !== null && props.exists(to);
  const createFolderIn = async (name: string) => {
    const path = (selected ? selected + "/" : "") + name.trim();
    if (!name.trim() || name.includes("/") || name.includes("\\")) return setError("The name must not be empty or contain / or \\");
    if (props.exists(path) || created.includes(path)) return setError(`${path} already exists`);
    try {
      await createFolder(path);
      setCreated((c) => [...c, path]);
      setSelected(path);
      setNaming(false);
      setError(null);
      props.onReload();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };
  return (
    <Dialog
      title={`Move ${entry.name}`}
      form
      icon={<MoveIcon width={15} height={15} />}
      iconClass="bg-accent text-accent-foreground"
      onCancel={props.onCancel}
      actions={[
        { label: "Cancel", onClick: props.onCancel },
        { label: "Move", tone: "primary", disabled: to === null || taken, onClick: () => to !== null && selected !== null && props.onMove(selected) },
      ]}
    >
      <p>Choose the folder; a new one can be created there.</p>
      <div role="listbox" aria-label="Folders" className="mb-2.5 max-h-65 overflow-auto rounded-md border border-border p-1">
        {folders.map((dir) => {
          const isCurrent = dir === current;
          const depth = dir === "" ? 0 : dir.split("/").length;
          return (
            <button
              key={dir || "."}
              type="button"
              role="option"
              aria-selected={selected === dir}
              aria-label={dir === "" ? "(project)" : dir}
              onClick={() => setSelected(dir)}
              style={{ paddingLeft: 8 + depth * 18 }}
              className={
                "flex h-7 w-full cursor-pointer items-center gap-2 rounded-sm border-0 bg-transparent pr-2 text-left text-sm hover:bg-muted " +
                (selected === dir ? "bg-accent text-accent-foreground hover:bg-accent" : isCurrent ? "text-muted-foreground" : "text-foreground")
              }
            >
              {dir === "" ? <ProjectIcon width={15} height={15} /> : <FolderIcon width={15} height={15} />}
              {dir === "" ? "(project)" : baseName(dir)}
              {isCurrent && <small className="ml-auto text-2xs text-muted-foreground">current folder</small>}
            </button>
          );
        })}
      </div>
      {naming && (
        <input
          autoFocus
          aria-label="Name of the new folder"
          placeholder={`New folder in ${selected ? selected + "/" : "the project"}`}
          onKeyDown={(e) => {
            if (e.key === "Enter") void createFolderIn(e.currentTarget.value);
            if (e.key === "Escape") {
              e.stopPropagation();
              setNaming(false);
            }
          }}
          className="mb-2 h-7 w-full rounded-md border border-input bg-background px-2 text-sm text-foreground"
        />
      )}
      {error && <p className="text-xs text-destructive">✖ {error}</p>}
      <p className="flex items-center gap-2 text-xs">
        <button
          type="button"
          onClick={() => {
            setNaming(true);
            setError(null);
          }}
          className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium text-foreground hover:bg-muted"
        >
          <PlusIcon width={14} height={14} />
          New folder
        </button>
        {to !== null &&
          (taken ? (
            <span className="text-destructive">✖ {to} already exists</span>
          ) : (
            <span>
              New path: <code className="font-mono text-foreground">{to}</code>
            </span>
          ))}
      </p>
    </Dialog>
  );
}

/** "Update the references?" before a rename or move (mockup E12, state "refs"). */
export function ReferencesDialog(props: {
  moving: Moving;
  isDirty: (file: string) => boolean;
  onChoose: (chosen: Set<number>) => void;
  onCancel: () => void;
  onMove: (update: boolean) => void;
}) {
  const { from, to, refs, chosen, rename } = props.moving;
  const files = new Set(refs.map((r) => r.file)).size;
  const verb = rename ? "Rename" : "Move";
  const toggle = (i: number) => {
    const next = new Set(chosen);
    if (next.has(i)) next.delete(i);
    else next.add(i);
    props.onChoose(next);
  };
  return (
    <Dialog
      title="Update the references?"
      wide
      form
      icon={<MoveIcon width={15} height={15} />}
      iconClass="bg-accent text-accent-foreground"
      onCancel={props.onCancel}
      actions={[
        { label: "Cancel", onClick: props.onCancel },
        { label: `${verb} only`, onClick: () => props.onMove(false) },
        {
          label: `${verb} and update ${chosen.size} ${chosen.size === 1 ? "reference" : "references"}`,
          tone: "primary",
          disabled: chosen.size === 0,
          onClick: () => props.onMove(true),
        },
      ]}
    >
      <p>
        {baseName(from)} {rename ? "is renamed to" : "moves to"} <code className="font-mono text-foreground">{to}</code>.{" "}
        {files === 1 ? "1 file refers" : `${files} files refer`} to it by its old name:
      </p>
      <ul data-testid="references" className="mb-2.5! list-none! rounded-md bg-muted px-3! py-2">
        {refs.map((r, i) => {
          const dirty = props.isDirty(r.file);
          return (
            <li key={i} className="grid grid-cols-[20px_1fr] gap-2 py-1 text-xs text-foreground">
              <input
                type="checkbox"
                aria-label={`Update ${r.file}, ${r.what}`}
                checked={chosen.has(i)}
                disabled={dirty}
                onChange={() => toggle(i)}
                className="mt-0.5 size-3.5 accent-primary"
              />
              <span>
                <code className="font-mono text-2xs">{r.file}</code> – {r.what}
                {dirty && <span className="text-warning"> · unsaved changes – not changed</span>}
                <span className="block font-mono text-2xs text-muted-foreground">
                  {r.field}: <del className="text-destructive">{r.value}</del> <ins className="text-success no-underline">{blockName(movedPath(r.target, from, to))}</ins>
                </span>
              </span>
            </li>
          );
        })}
      </ul>
      <p className="mb-0!">Only these lines change; the files are saved. Unchecked files keep the old name and report it as unknown.</p>
    </Dialog>
  );
}

