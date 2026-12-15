import type { CommitRef } from "../../../bindings/scarp/internal/git/models";

/** One quiet label in a log row: a branch (with the remotes that sit on the same commit) or a tag. */
export interface RefLabel {
  text: string;
  kind: "head" | "local" | "remote" | "tag";
  /** Every ref the label stands for, for the tooltip. */
  refs: string[];
}

/**
 * Folds a commit's decorations into short labels. A local branch and a remote
 * branch of the same name on this commit become one label, "origin & main".
 * Nothing is dropped: a remote branch whose local branch is elsewhere keeps its
 * own label. Order: current branch, local branches, remote-only, tags.
 */
export function refLabels(refs: CommitRef[]): RefLabel[] {
  const locals = refs.filter((r) => r.kind === "head" || r.kind === "local");
  const remotes = refs.filter((r) => r.kind === "remote");
  const used = new Set<string>();
  const out: RefLabel[] = [];

  for (const l of [...locals].sort(
    (a, b) => Number(b.kind === "head") - Number(a.kind === "head"),
  )) {
    if (l.name === "HEAD") {
      out.push({ text: "HEAD", kind: "head", refs: ["HEAD (detached)"] });
      continue;
    }
    const same = remotes.filter(
      (r) => !used.has(r.name) && r.name.slice(r.name.indexOf("/") + 1) === l.name,
    );
    same.forEach((r) => used.add(r.name));
    const owners = same.map((r) => r.name.slice(0, r.name.indexOf("/")));
    out.push({
      text: owners.length > 0 ? `${owners.join(" & ")} & ${l.name}` : l.name,
      kind: l.kind === "head" ? "head" : "local",
      refs: [l.name, ...same.map((r) => r.name)],
    });
  }
  for (const r of remotes) {
    if (!used.has(r.name)) out.push({ text: r.name, kind: "remote", refs: [r.name] });
  }
  for (const t of refs.filter((r) => r.kind === "tag")) {
    out.push({ text: t.name, kind: "tag", refs: [`tag ${t.name}`] });
  }
  return out;
}

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

/**
 * Commit date for the log: "Today 10:06", "Yesterday 16:17", then "10.12.2026, 13:55".
 * Days are calendar days in local time, not 24-hour spans.
 */
export function logDate(iso: string, now: Date = new Date()): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const time = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  const dayStart = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const today = dayStart(now);
  const day = dayStart(d);
  if (day === today) return `Today ${time}`;
  const yesterday = dayStart(new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1));
  if (day === yesterday) return `Yesterday ${time}`;
  return `${pad(d.getDate())}.${pad(d.getMonth() + 1)}.${d.getFullYear()}, ${time}`;
}
