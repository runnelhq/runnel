import { Fragment, useEffect, useEffectEvent, useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import { CheckIcon, ChevronIcon, SearchIcon } from "../Icons";
import { fieldClass, type FieldSize } from "./fields";
import { matching, moveTo, searchFrom, typedTo, type Option } from "./options";
import { placeAt } from "./place";

/** How long typing goes on with the same word in a list without search. */
const typingPause = 700;

/**
 * A choice of one entry (mockup E55) with an own list instead of that of the browser: the
 * same in each browser and scheme, with a search for long lists. ↑ ↓, Enter, Space and
 * typing open it; ↑ ↓, Home, End and typing choose, Enter or Tab takes, Esc keeps the old
 * value. The list is in the top layer, so no dialog or panel cuts it off.
 */
export function Select(props: {
  id?: string;
  /** Name of the field and its list for screen readers: label, or labelledBy with the id of a visible label. */
  label?: string;
  labelledBy?: string;
  describedBy?: string;
  value: string;
  options: Option[];
  /** Shown for an empty value that is no entry. */
  placeholder?: string;
  size?: FieldSize;
  /** The name of the field inside it, before the value (filter bar). */
  prefix?: string;
  /** Highlighted: another value than usual; without the arrow, there is a button to clear it. */
  marked?: boolean;
  invalid?: boolean;
  disabled?: boolean;
  className?: string;
  onChange: (value: string) => void;
}) {
  const { options, value } = props;
  const listId = useId();
  const trigger = useRef<HTMLButtonElement>(null);
  const popup = useRef<HTMLDivElement>(null);
  const typing = useRef({ text: "", at: 0 });
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(-1);
  const search = options.length >= searchFrom;
  const shown = open ? matching(options, query) : options;
  const current = options.find((o) => o.value === value);
  const optionId = (i: number) => (open && i >= 0 && i < shown.length ? `${listId}-${i}` : undefined);

  const show = (at = options.findIndex((o) => o.value === value)) => {
    if (props.disabled || options.length === 0) return;
    setQuery("");
    setActive(at >= 0 ? at : (moveTo("Home", options, -1) ?? -1));
    setOpen(true);
  };
  const close = () => {
    setOpen(false);
    typing.current.text = "";
    // The focus was in the search, which goes away.
    if (popup.current?.contains(document.activeElement)) trigger.current?.focus({ preventScroll: true });
  };
  const take = (o: Option | undefined) => {
    if (o?.disabled) return;
    close();
    if (o && o.value !== value) props.onChange(o.value);
  };

  const type = (key: string, at: number): number => {
    const t = typing.current;
    const now = performance.now();
    t.text = now - t.at > typingPause ? key : t.text + key;
    t.at = now;
    return typedTo(shown, t.text, at);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.ctrlKey || e.metaKey || (e.altKey && !e.key.startsWith("Arrow"))) return;
    // Space goes on with a word being typed.
    const typed = e.key.length === 1 && (e.key !== " " || (!search && performance.now() - typing.current.at < typingPause && typing.current.text !== ""));
    const handled = () => {
      e.preventDefault();
      e.stopPropagation();
    };
    if (!open) {
      if (["ArrowDown", "ArrowUp", "Enter", " "].includes(e.key) && !typed) {
        handled();
        show();
      } else if (typed) {
        handled();
        if (search) {
          show();
          setQuery(e.key);
          setActive(0);
        } else {
          const at = type(e.key, options.indexOf(current as Option));
          show(at >= 0 ? at : undefined);
        }
      }
      return;
    }
    if (e.key === "Escape") {
      handled();
      return close();
    }
    if (e.key === "Tab") return take(shown[active]); // and the browser goes on from the field
    if (e.key === "Enter" || (e.key === " " && !search && !typed)) {
      handled();
      return shown.length > 0 ? take(shown[active]) : undefined;
    }
    // In the search, Home and End belong to its text.
    const next = search && (e.key === "Home" || e.key === "End") ? null : moveTo(e.key, shown, active);
    if (next !== null) {
      handled();
      return setActive(next);
    }
    if (typed && !search) {
      handled();
      const at = type(e.key, active);
      if (at >= 0) setActive(at);
    }
  };

  useLayoutEffect(() => {
    const list = popup.current;
    const field = trigger.current;
    if (!open || !list || !field) return;
    list.showPopover();
    const box = field.getBoundingClientRect();
    list.style.minWidth = `${box.width}px`;
    const at = placeAt(box, { width: list.offsetWidth, height: list.scrollHeight + 2 }, { width: window.innerWidth, height: window.innerHeight }, 4, "start");
    list.style.left = `${at.left}px`;
    // Above the field, the list keeps its lower edge when the search makes it shorter.
    if (at.up) list.style.bottom = `${window.innerHeight - box.top + 4}px`;
    else list.style.top = `${at.top}px`;
    list.style.maxHeight = `${Math.min(at.maxHeight, 340)}px`;
    list.querySelector("input")?.focus({ preventScroll: true });
  }, [open]);
  /** Puts the list at the field again, on the side where it is. */
  const follow = () => {
    const list = popup.current;
    const box = trigger.current?.getBoundingClientRect();
    if (!list || !box) return;
    if (list.style.bottom) list.style.bottom = `${window.innerHeight - box.top + 4}px`;
    else list.style.top = `${box.bottom + 4}px`;
  };
  // What moved the field since, e.g. a dialog that became a little higher, moves the list with the next key.
  useLayoutEffect(() => {
    if (open) follow();
  }, [open, query]);
  useLayoutEffect(() => {
    if (open) popup.current?.querySelector('[data-active="true"]')?.scrollIntoView({ block: "nearest" });
  }, [open, active, query]);
  // Like the list of the browser: a click beside it, scrolling the page or leaving the window closes it.
  const closeNow = useEffectEvent(close);
  const followNow = useEffectEvent(follow);
  useEffect(() => {
    if (!open) return;
    let top = trigger.current?.getBoundingClientRect().top;
    // The height of what each part of the page around the field scrolls.
    const heights = new Map<EventTarget, number>();
    for (let e = trigger.current?.parentElement; e; e = e.parentElement) heights.set(e, e.scrollHeight);
    const beside = (e: Event) => {
      const t = e.target;
      if (t instanceof Node && (popup.current?.contains(t) || (e.type === "pointerdown" && trigger.current?.contains(t)))) return;
      closeNow();
    };
    // The event of a scroll before the click comes late: only a field that moved leaves its list.
    const scrolled = (e: Event) => {
      const now = trigger.current?.getBoundingClientRect().top;
      if (now === top) return;
      // Content that came or went, e.g. with an answer of the server, makes the browser
      // scroll by itself: the list stays open and follows its field.
      const part = e.target instanceof Element ? e.target : document.documentElement;
      const height = heights.get(part);
      if (height === undefined || height === part.scrollHeight) return beside(e);
      heights.set(part, part.scrollHeight);
      top = now;
      followNow();
    };
    const away = () => closeNow();
    document.addEventListener("pointerdown", beside, true);
    document.addEventListener("scroll", scrolled, true);
    window.addEventListener("resize", away);
    window.addEventListener("blur", away);
    return () => {
      document.removeEventListener("pointerdown", beside, true);
      document.removeEventListener("scroll", scrolled, true);
      window.removeEventListener("resize", away);
      window.removeEventListener("blur", away);
    };
  }, [open]);

  const combobox = { role: "combobox", "aria-haspopup": "listbox", "aria-expanded": open, "aria-controls": open ? listId : undefined } as const;
  return (
    <>
      <button
        ref={trigger}
        id={props.id}
        type="button"
        {...combobox}
        aria-label={props.label}
        aria-labelledby={props.labelledBy}
        aria-describedby={props.describedBy}
        aria-invalid={props.invalid || undefined}
        aria-activedescendant={search ? undefined : optionId(active)}
        data-value={value}
        disabled={props.disabled}
        onClick={() => (open ? close() : show())}
        onKeyDown={onKeyDown}
        className={fieldClass({ size: props.size, invalid: props.invalid }) + " flex cursor-pointer items-center gap-1.5 text-left disabled:cursor-default" + (props.marked ? " border-ring! bg-accent! pr-7! text-accent-foreground!" : "") + (props.className ? " " + props.className : "")}
      >
        {props.prefix && (
          <span aria-hidden="true" className={"shrink-0 text-xs " + (props.marked ? "" : "text-muted-foreground")}>
            {props.prefix}
          </span>
        )}
        <span className={"min-w-0 flex-1 truncate" + (current || value ? "" : " text-muted-foreground")}>{current?.label ?? (value || props.placeholder || "\u00a0")}</span>
        {!props.marked && <ChevronIcon open width={14} height={14} className="shrink-0 text-muted-foreground" />}
      </button>
      {open && (
        <div
          ref={popup}
          popover="manual"
          onKeyDown={onKeyDown}
          className="fixed inset-auto m-0 flex max-w-[min(480px,calc(100vw-16px))] flex-col rounded-lg border border-border bg-popover p-1 text-sm font-normal text-popover-foreground shadow-md"
        >
          {search && (
            <label className={fieldClass({ size: "small" }) + " mb-1 flex shrink-0 items-center gap-1.5 focus-within:border-ring"}>
              <SearchIcon width={14} height={14} className="shrink-0 text-muted-foreground" />
              <input
                {...combobox}
                aria-label="Search"
                aria-autocomplete="list"
                aria-activedescendant={optionId(active)}
                value={query}
                spellCheck={false}
                onChange={(e) => {
                  setQuery(e.target.value);
                  setActive(moveTo("Home", matching(options, e.target.value), -1) ?? -1);
                }}
                className="min-w-0 flex-1 border-0 bg-transparent p-0 text-xs outline-none"
              />
            </label>
          )}
          <div id={listId} role="listbox" aria-label={props.label} aria-labelledby={props.labelledBy} className="min-h-0 overflow-y-auto">
            {shown.map((o, i) => (
              <Fragment key={o.value}>
                {!o.group && shown[i - 1]?.group && <hr className="my-1 border-0 border-t border-border" />}
                {o.group && o.group !== shown[i - 1]?.group && (
                  <div aria-hidden="true" className="px-2 pt-1.5 pb-0.5 text-2xs font-semibold text-muted-foreground">
                    {o.group}
                  </div>
                )}
                <div
                  id={`${listId}-${i}`}
                  role="option"
                  aria-selected={o.value === value}
                  aria-disabled={o.disabled || undefined}
                  data-active={i === active}
                  data-value={o.value}
                  onPointerMove={() => !o.disabled && i !== active && setActive(i)}
                  onMouseDown={(e) => e.preventDefault()} // the focus stays where it is
                  onClick={() => take(o)}
                  className="flex min-h-7.5 cursor-pointer items-center gap-2 rounded-sm px-2 aria-disabled:cursor-default aria-disabled:opacity-50 data-[active=true]:bg-accent data-[active=true]:text-accent-foreground"
                >
                  <span className="grid w-3.5 shrink-0 place-items-center">{o.value === value && <CheckIcon width={14} height={14} />}</span>
                  <span className="min-w-0 truncate">{o.label}</span>
                  {o.hint && <span className="ml-auto min-w-0 shrink-[2] truncate pl-3 text-2xs text-muted-foreground">{o.hint}</span>}
                </div>
              </Fragment>
            ))}
          </div>
          {shown.length === 0 && (
            <div role="status" className="px-2 py-1.5 text-xs text-muted-foreground">
              Nothing found
            </div>
          )}
        </div>
      )}
    </>
  );
}
