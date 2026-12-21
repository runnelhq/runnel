/** Path of an info link: out to the right, then down into the port at the top middle of the target (mockup S23b). */
export function infoLinkPath(sourceX: number, sourceY: number, targetX: number, targetY: number) {
  const path = `M${sourceX},${sourceY} C${targetX},${sourceY} ${targetX},${sourceY} ${targetX},${targetY}`;
  const t = 0.35;
  const u = 1 - t;
  const x = u * u * u * sourceX + (3 * u * u * t + 3 * u * t * t + t * t * t) * targetX;
  const y = (u * u * u + 3 * u * u * t + 3 * u * t * t) * sourceY + t * t * t * targetY;
  return { path, x, y };
}

/** Horizontal Bézier curve between two ports and the point at t of the way from the source (35 %: the symbol). */
export function linkPath(sourceX: number, sourceY: number, targetX: number, targetY: number, t = 0.35) {
  const dx = Math.max(40, Math.abs(targetX - sourceX) / 2);
  const c1x = sourceX + dx;
  const c2x = targetX - dx;
  const path = `M${sourceX},${sourceY} C${c1x},${sourceY} ${c2x},${targetY} ${targetX},${targetY}`;
  const u = 1 - t;
  const x = u * u * u * sourceX + 3 * u * u * t * c1x + 3 * u * t * t * c2x + t * t * t * targetX;
  const y = u * u * u * sourceY + 3 * u * u * t * sourceY + 3 * u * t * t * targetY + t * t * t * targetY;
  return { path, x, y };
}
