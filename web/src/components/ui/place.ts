/** What the place of a list or tooltip is reckoned from, in px of the window. */
export interface Box {
  left: number;
  top: number;
  width: number;
  height: number;
}

/** The space to the edge of the window. */
const margin = 8;

/**
 * The place of something shown at an anchor: below it with the given gap, or above if it
 * only fits there or has more room; never beyond the edge of the window. maxHeight is the
 * room on that side.
 */
export function placeAt(anchor: Box, size: { width: number; height: number }, view: { width: number; height: number }, gap: number, align: "start" | "center") {
  const below = view.height - (anchor.top + anchor.height) - gap - margin;
  const above = anchor.top - gap - margin;
  const up = size.height > below && above > below;
  const maxHeight = Math.max(0, up ? above : below);
  const height = Math.min(size.height, maxHeight);
  const left = align === "start" ? anchor.left : anchor.left + (anchor.width - size.width) / 2;
  return {
    left: Math.max(margin, Math.min(left, view.width - size.width - margin)),
    top: up ? anchor.top - gap - height : anchor.top + anchor.height + gap,
    /** Above the anchor: what changes its height keeps its lower edge there. */
    up,
    maxHeight,
  };
}

/** The part of a tall element, e.g. the line between two panels, that its tooltip belongs to: at the pointer, not at its far end. */
export function anchorOf(box: Box, y: number): Box {
  if (box.height <= 120) return box;
  return { left: box.left, width: box.width, top: Math.max(box.top, Math.min(y, box.top + box.height)), height: 12 };
}
