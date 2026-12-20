import type { MouseEvent as ReactMouseEvent } from "react";
import { keyHint } from "../../shortcuts";
import { CollapseAllIcon, GotoFileIcon, PlusIcon, ReloadIcon, SearchIcon } from "../Icons";

/** The header of the explorer: go to file, search, new, collapse all and reload (mockups E4, E28). */
export function ExplorerHeader(props: {
  search?: { quickOpen: boolean; searchOpen: boolean; onQuickOpen: () => void; onSearch: () => void };
  /** Opens the menu "New"; none: the project cannot be changed here. */
  onNew?: (e: ReactMouseEvent) => void;
  onCollapse: () => void;
  onReload: () => void;
}) {
  const { search, onNew, onCollapse, onReload } = props;
  return (
    <div className="flex h-9 items-center justify-between pr-2 pl-4">
      <span className="label-caps">Explorer</span>
      <span className="inline-flex gap-0.5">
        {search && (
          <>
            <button
              type="button"
              title={`Go to file (${keyHint("quickOpen")})`}
              aria-label="Go to file"
              aria-pressed={search.quickOpen}
              onMouseDown={(e) => search?.quickOpen && e.stopPropagation()}
              onClick={search.onQuickOpen}
              className="grid size-6 cursor-pointer place-items-center rounded-sm text-muted-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground aria-pressed:bg-sidebar-accent aria-pressed:text-sidebar-accent-foreground"
            >
              <GotoFileIcon width={15} height={15} />
            </button>
            <button
              type="button"
              title={`Search in project (${keyHint("searchProject")})`}
              aria-label="Search in project"
              aria-pressed={search.searchOpen}
              onClick={search.onSearch}
              className="grid size-6 cursor-pointer place-items-center rounded-sm text-muted-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground aria-pressed:bg-sidebar-accent aria-pressed:text-sidebar-accent-foreground"
            >
              <SearchIcon width={15} height={15} />
            </button>
          </>
        )}
        {onNew && (
          <button
            type="button"
            title="New file or folder"
            aria-label="New"
            aria-haspopup="menu"
            onClick={onNew}
            className="grid size-6 cursor-pointer place-items-center rounded-sm text-muted-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
          >
            <PlusIcon width={15} height={15} />
          </button>
        )}
        <button
          type="button"
          title="Collapse all folders"
          aria-label="Collapse all"
          onClick={onCollapse}
          className="grid size-6 cursor-pointer place-items-center rounded-sm text-muted-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
        >
          <CollapseAllIcon width={15} height={15} />
        </button>
        <button
          type="button"
          title="Reload"
          aria-label="Reload explorer"
          onClick={onReload}
          className="grid size-6 cursor-pointer place-items-center rounded-sm text-muted-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
        >
          <ReloadIcon />
        </button>
      </span>
    </div>
  );
}
