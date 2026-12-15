/**
 * The hashes of the Git Log rows inside the viewport, plus `buffer` rows on each side so a short
 * scroll already finds its badges. Rows have a fixed height and start at the top of the list.
 */
export function visibleRowHashes(
  hashes: readonly string[],
  scrollTop: number,
  viewHeight: number,
  rowHeight: number,
  buffer: number,
): string[] {
  if (!hashes.length || rowHeight <= 0 || viewHeight <= 0) return [];
  const first = Math.max(0, Math.floor(scrollTop / rowHeight) - buffer);
  const last = Math.min(hashes.length, Math.ceil((scrollTop + viewHeight) / rowHeight) + buffer);
  return hashes.slice(first, last);
}
