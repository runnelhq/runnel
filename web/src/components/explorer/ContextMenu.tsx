import { useEffect, useRef, useState } from "react";
import { newKinds, projectFile, type Entry, type NewKind } from "../../files";
import { fetchTemplates } from "../../templates";
import { CompositeIcon, ConnectionIcon, CopyIcon, FolderIcon, KindIcon, MoveIcon, PencilIcon, PipelineIcon, PlayIcon, ProjectIcon, TemplateIcon, TrashIcon, WorkflowIcon } from "../Icons";
import { Menu, MenuItem, MenuLine } from "../Menu";
import { testsIn, type Menu as MenuAt } from "./tree";

/** The menu of the explorer: "New" of the project, or the actions of a folder or file (mockups E11, E12). */
export function ContextMenu(props: {
  menu: MenuAt;
  projectDir: string | null;
  onClose: () => void;
  onCreate: (kind: NewKind | "connection", dir?: string) => void;
  /** Opens the dialog "New from template" (E32c1). */
  onFromTemplate: () => void;
  onRename: (e: Entry) => void;
  onMove: (e: Entry) => void;
  onDelete: (e: Entry) => void;
  /** project.yaml is missing (deleted outside the editor): "New" offers to create it. */
  projectMissing: boolean;
  onCreateProject: () => void;
  onNewConnection: (dir?: string) => void;
  /** Runs the tests of a folder one after the other (mockup E46a, state list). */
  onRunTests: (paths: string[]) => void;
}) {
  const { menu } = props;
  const ref = useRef<HTMLDivElement>(null);
  const close = useRef(props.onClose);
  close.current = props.onClose;
  useEffect(() => {
    const onDown = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && close.current();
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && close.current();
    window.addEventListener("mousedown", onDown);
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("mousedown", onDown);
      window.removeEventListener("keydown", onKey);
    };
  }, []);
  const entry = menu.entry;
  // How many templates the catalog offers: shown once loaded, left out when it is off or not reachable.
  const [templates, setTemplates] = useState<number | null>(null);
  useEffect(() => {
    if (entry) return;
    let current = true;
    fetchTemplates().then(
      (l) => current && !l.off && !l.problem && setTemplates(l.templates.length),
      () => undefined,
    );
    return () => {
      current = false;
    };
  }, [entry]);
  const item = (label: string, icon: React.ReactNode, onClick: () => void, opts: { hint?: string; danger?: boolean; disabled?: boolean } = {}) => (
    <MenuItem key={label} label={label} icon={icon} onClick={onClick} {...opts} />
  );
  // Building blocks go into any folder (ADR 0032); "New" of the project proposes the usual folder of each kind.
  const kindItems = (dir?: string) =>
    (["workflow", "pipeline", "action", "trigger", "environment", "connection", "document"] as const).map((k) =>
      k === "connection"
        ? item(dir === undefined ? "Connection" : "New connection…", <ConnectionIcon />, () => props.onNewConnection(dir), { hint: dir === undefined ? "connections/" : undefined })
        : item(
            dir === undefined ? newKinds[k].label : `New ${newKinds[k].label.toLowerCase()}…`,
            k === "workflow" ? <WorkflowIcon /> : k === "pipeline" ? <PipelineIcon /> : k === "action" ? <CompositeIcon /> : <KindIcon kind={k} />,
            () => props.onCreate(k, dir),
            { hint: dir === undefined ? newKinds[k].folder + "/" : undefined },
          ),
    );
  const copy = (path: string) => {
    const sep = props.projectDir?.includes("\\") ? "\\" : "/";
    void navigator.clipboard?.writeText(props.projectDir ? props.projectDir.replace(/[\\/]+$/, "") + sep + path.split("/").join(sep) : path);
    props.onClose();
  };
  const sep = (key: string) => <MenuLine key={key} />;
  let content;
  if (!entry) {
    content = [
      <div key="l" className="label-caps px-2 pt-1.5 pb-0.5">New</div>,
      item("From template…", <TemplateIcon />, props.onFromTemplate, { hint: templates === null ? undefined : String(templates) }),
      sep("s0"),
      ...kindItems(),
      sep("s1"),
      item("Folder", <FolderIcon />, () => props.onCreate("folder", "")),
      ...(props.projectMissing ? [item("Project file", <ProjectIcon />, props.onCreateProject, { hint: projectFile })] : []),
    ];
  } else if (entry.type === "dir") {
    const empty = (entry.children?.length ?? 0) === 0;
    const tests = testsIn(entry);
    content = [
      ...(tests.length > 0 ? [item("Run tests in folder", <PlayIcon />, () => props.onRunTests(tests), { hint: String(tests.length) }), sep("s0")] : []),
      <div key="l" className="label-caps px-2 pt-1.5 pb-0.5">{entry.name}</div>,
      ...kindItems(entry.path),
      item("New file…", <KindIcon kind="other" />, () => props.onCreate("file", entry.path)),
      item("New folder…", <FolderIcon />, () => props.onCreate("folder", entry.path)),
      sep("s1"),
      item("Rename", <PencilIcon />, () => props.onRename(entry), { hint: "F2" }),
      item("Move to…", <MoveIcon />, () => props.onMove(entry)),
      item("Delete folder", <TrashIcon />, () => props.onDelete(entry), { danger: true, disabled: !empty, hint: empty ? undefined : "not empty" }),
      sep("s2"),
      item("Copy path", <CopyIcon />, () => copy(entry.path)),
    ];
  } else {
    // project.yaml stays where it is: without it the project is not found (runnel serve).
    const fixed = entry.path === projectFile ? { disabled: true, hint: "required" } : {};
    content = [
      item("Rename", <PencilIcon />, () => props.onRename(entry), { hint: "F2", ...fixed }),
      item("Move to…", <MoveIcon />, () => props.onMove(entry), fixed),
      item("Delete", <TrashIcon />, () => props.onDelete(entry), { danger: true, ...fixed }),
      sep("s1"),
      item("Copy path", <CopyIcon />, () => copy(entry.path)),
    ];
  }
  return (
    <Menu ref={ref} label={entry ? `Actions for ${entry.name}` : "New"} onClose={props.onClose} style={{ left: menu.x, top: menu.y }} className="fixed z-40 min-w-55">
      {content}
    </Menu>
  );
}

