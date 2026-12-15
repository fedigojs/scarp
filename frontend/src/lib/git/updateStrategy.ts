/** How Update (git pull) brings remote commits into the current branch. */
export type UpdateStrategy = "ff-only" | "rebase" | "merge";

export const UPDATE_STRATEGIES: { id: UpdateStrategy; label: string; hint: string }[] = [
  {
    id: "ff-only",
    label: "Fast-forward Only",
    hint: "Moves your branch to the remote one. Refuses and changes nothing when you have commits of your own.",
  },
  {
    id: "rebase",
    label: "Rebase",
    hint: "Puts your commits on top of the remote ones. History stays linear.",
  },
  {
    id: "merge",
    label: "Merge",
    hint: "Adds a merge commit when your branch and the remote one have both moved.",
  },
];

/** The saved setting as a known strategy (anything else is the default, Fast-forward Only). */
export function updateStrategy(value: string | undefined): UpdateStrategy {
  return value === "rebase" || value === "merge" ? value : "ff-only";
}

export function strategyLabel(value: string | undefined): string {
  const id = updateStrategy(value);
  return UPDATE_STRATEGIES.find((s) => s.id === id)!.label;
}

/** Strategies a refused fast-forward can fall back to. */
export const DIVERGED_FALLBACKS: UpdateStrategy[] = ["rebase", "merge"];
