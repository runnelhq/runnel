import type { MouseEvent as ReactMouseEvent } from "react";
import { reload } from "../../load";
import { keyHint } from "../../shortcuts";
import { CollapseAllIcon, GotoFileIcon, PlusIcon, ReloadIcon, SearchIcon } from "../Icons";
import { IconButton } from "../ui/Button";

/** The header of the explorer: go to file, search, new, collapse all and reload (mockups E4, E28). */
export function ExplorerHeader(props: {
  search?: { quickOpen: boolean; searchOpen: boolean; onQuickOpen: () => void; onSearch: () => void };
  /** Opens the menu "New"; none: the project cannot be changed here. */
  onNew?: (e: ReactMouseEvent) => void;
  onCollapse: () => void;
}) {
  const { search, onNew, onCollapse } = props;
  return (
    <div className="flex h-9 items-center justify-between pr-2 pl-4">
      <span className="label-caps">Explorer</span>
      <span className="inline-flex gap-0.5">
        {search && (
          <>
            <IconButton
              onMuted
              label="Go to file"
              keys={keyHint("quickOpen")}
              pressed={search.quickOpen}
              onMouseDown={(e) => search?.quickOpen && e.stopPropagation()}
              onClick={search.onQuickOpen}
            >
              <GotoFileIcon width={15} height={15} />
            </IconButton>
            <IconButton
              onMuted
              label="Search in project"
              keys={keyHint("searchProject")}
              pressed={search.searchOpen}
              onClick={search.onSearch}
            >
              <SearchIcon width={15} height={15} />
            </IconButton>
          </>
        )}
        {onNew && (
          <IconButton
            onMuted
            label="New"
            tooltip="New file or folder"
            aria-haspopup="menu"
            onClick={onNew}
          >
            <PlusIcon width={15} height={15} />
          </IconButton>
        )}
        <IconButton
          onMuted
          label="Collapse all"
          tooltip="Collapse all folders"
          onClick={onCollapse}
        >
          <CollapseAllIcon width={15} height={15} />
        </IconButton>
        <IconButton
          onMuted
          label="Reload explorer"
          tooltip="Reload"
          onClick={() => reload("tree")}
        >
          <ReloadIcon width={15} height={15} />
        </IconButton>
      </span>
    </div>
  );
}
