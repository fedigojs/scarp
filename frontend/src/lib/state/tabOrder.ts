// Ordering rules shared by the project tab bar and the file tab bar: pinned
// tabs come first, and a drag only moves a tab inside its own group.

/**
 * Puts `items` in the saved order: pinned ones first, then the rest. Items the
 * saved order does not know (opened since) go to the end of their group in
 * their current relative order; saved ids with no item (closed since) are ignored.
 */
export function applyTabOrder<T>(
  items: readonly T[],
  keyOf: (item: T) => string,
  order: readonly string[],
  pinned: readonly string[],
): T[] {
  const rank = new Map(order.map((id, i) => [id, i]));
  const pinnedSet = new Set(pinned);
  return items
    .map((item, i) => {
      const key = keyOf(item);
      return { item, i, pin: pinnedSet.has(key) ? 0 : 1, rank: rank.get(key) ?? Infinity };
    })
    .sort((a, b) => a.pin - b.pin || a.rank - b.rank || a.i - b.i)
    .map((x) => x.item);
}

/**
 * Keeps a drop slot inside the dragged tab's group. `others` are the ids
 * without the dragged one, pinned first; `slot` is the index among them.
 */
export function clampDropSlot(
  others: readonly string[],
  isPinned: (id: string) => boolean,
  draggedPinned: boolean,
  slot: number,
): number {
  const pinnedCount = others.filter(isPinned).length;
  const lo = draggedPinned ? 0 : pinnedCount;
  const hi = draggedPinned ? pinnedCount : others.length;
  return Math.max(lo, Math.min(hi, slot));
}

/**
 * Moves `id` to `slot` (an index among the other ids) without leaving its
 * group. Returns the new id list; the same order when nothing moves.
 */
export function moveTab(
  ids: readonly string[],
  id: string,
  slot: number,
  isPinned: (id: string) => boolean,
): string[] {
  if (!ids.includes(id)) return [...ids];
  const others = ids.filter((x) => x !== id);
  const at = clampDropSlot(others, isPinned, isPinned(id), slot);
  others.splice(at, 0, id);
  return others;
}

/** Projects "Close Other Projects" / "Close Unpinned Projects" close: never a pinned one. */
export function projectsToClose(
  roots: readonly string[],
  pinned: readonly string[],
  keep?: string,
): string[] {
  const pinnedSet = new Set(pinned);
  return roots.filter((r) => r !== keep && !pinnedSet.has(r));
}

/**
 * Slot (an index among the ids without `id`) right after the last tab of `group`, e.g. a
 * newly opened worktree goes next to the other trees of its repository instead of the end.
 * Returns -1 when no tab of the group is open.
 */
export function slotAfterGroup(
  ids: readonly string[],
  id: string,
  group: readonly string[],
): number {
  const others = ids.filter((x) => x !== id);
  const inGroup = new Set(group);
  let last = -1;
  others.forEach((x, i) => {
    if (inGroup.has(x)) last = i;
  });
  return last === -1 ? -1 : last + 1;
}
