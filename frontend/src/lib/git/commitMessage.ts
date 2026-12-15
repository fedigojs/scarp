// Commit message help in the Commit panel (Settings → Git):
// - completion of Conventional Commits types, scopes used before in this repository, and the
//   issue key and name of the current branch;
// - a check of the message against Conventional Commits (https://www.conventionalcommits.org)
//   and, optionally, for an issue key.

export const CONVENTIONAL_TYPES: { type: string; detail: string }[] = [
  { type: "feat", detail: "A new feature" },
  { type: "fix", detail: "A bug fix" },
  { type: "docs", detail: "Documentation only" },
  { type: "style", detail: "Formatting, no code change" },
  { type: "refactor", detail: "Neither a fix nor a feature" },
  { type: "perf", detail: "Performance improvement" },
  { type: "test", detail: "Tests only" },
  { type: "build", detail: "Build system or dependencies" },
  { type: "ci", detail: "CI configuration" },
  { type: "chore", detail: "Other changes" },
  { type: "revert", detail: "Reverts a previous commit" },
];

export const DEFAULT_ISSUE_PATTERN = "[A-Z][A-Z0-9]+-\\d+";

/** The pattern as a RegExp, or null when it is not a valid one (a bad setting must not throw). */
export function issueRegExp(pattern: string): RegExp | null {
  const p = pattern.trim() || DEFAULT_ISSUE_PATTERN;
  try {
    return new RegExp(p);
  } catch {
    return null;
  }
}

/** "feature/KSU-123-login" → "KSU-123"; "" when the branch names no issue. */
export function issueKeyFromBranch(branch: string, pattern: string): string {
  const re = issueRegExp(pattern);
  return (re && branch.match(re)?.[0]) || "";
}

const HEADER = /^([a-z]+)(\(([^()\r\n]+)\))?(!)?: (\S.*)$/;

/** Scopes seen in earlier commit subjects ("feat(git): …" → "git"), most used first. */
export function scopesFromHistory(subjects: string[]): string[] {
  const counts = new Map<string, number>();
  for (const s of subjects) {
    const m = HEADER.exec(s.trim());
    if (m?.[3]) counts.set(m[3], (counts.get(m[3]) ?? 0) + 1);
  }
  return [...counts.entries()].sort((a, b) => b[1] - a[1]).map(([s]) => s);
}

export interface MessageCheck {
  conventional: boolean;
  requireIssue: boolean;
  issuePattern: string;
  /** Longest allowed first line; 0 for no limit. */
  maxHeader: number;
}

/** Problems with the message, in plain language; empty when it is fine. */
export function checkCommitMessage(message: string, opts: MessageCheck): string[] {
  const problems: string[] = [];
  const lines = message.replace(/\r\n/g, "\n").split("\n");
  const header = lines[0].trim();
  if (!header) return problems;
  if (opts.conventional) {
    const m = HEADER.exec(header);
    if (!m) {
      problems.push(
        "The first line should look like 'type(scope): what changed', e.g. 'fix(git): …'.",
      );
    } else if (!CONVENTIONAL_TYPES.some((t) => t.type === m[1])) {
      problems.push(
        `'${m[1]}' is not a Conventional Commits type (${CONVENTIONAL_TYPES.map((t) => t.type).join(", ")}).`,
      );
    }
    if (lines.length > 1 && lines[1].trim() !== "") {
      problems.push("Leave an empty line between the first line and the description.");
    }
  }
  if (opts.maxHeader > 0 && header.length > opts.maxHeader) {
    problems.push(
      `The first line is ${header.length} characters; keep it within ${opts.maxHeader}.`,
    );
  }
  if (opts.requireIssue) {
    const re = issueRegExp(opts.issuePattern);
    if (re && !re.test(message)) problems.push("The message names no issue (e.g. KSU-123).");
  }
  return problems;
}

export interface CompletionItem {
  label: string;
  insert: string;
  detail: string;
}

export interface Completion {
  from: number;
  to: number;
  items: CompletionItem[];
}

export interface CompletionContext {
  scopes: string[];
  issueKey: string;
  branch: string;
}

/**
 * What to offer at the caret: a type at the start of the first line, a scope inside
 * "type(", and the branch's issue key or name for a word that starts like them.
 */
export function commitCompletions(
  text: string,
  caret: number,
  ctx: CompletionContext,
): Completion | null {
  const before = text.slice(0, caret);
  const onFirstLine = !before.includes("\n");
  let to = caret;
  while (to < text.length && /[\w-]/.test(text[to])) to++;

  if (onFirstLine) {
    const typeM = /^([a-z]*)$/.exec(before);
    if (typeM) {
      const prefix = typeM[1];
      const items = CONVENTIONAL_TYPES.filter(
        (t) => t.type.startsWith(prefix) && t.type !== prefix,
      ).map((t) => ({
        label: t.type,
        insert: ctx.scopes.length ? t.type : `${t.type}: `,
        detail: t.detail,
      }));
      if (items.length) return { from: 0, to, items };
    }
    const scopeM = /^[a-z]+\(([^()]*)$/.exec(before);
    if (scopeM) {
      const prefix = scopeM[1];
      const items = ctx.scopes
        .filter((s) => s.startsWith(prefix) && s !== prefix)
        .slice(0, 12)
        .map((s) => ({ label: s, insert: `${s}): `, detail: "scope used before" }));
      if (items.length) return { from: caret - prefix.length, to, items };
    }
  }

  const wordM = /([\w-]+)$/.exec(before);
  if (!wordM) return null;
  const word = wordM[1].toLowerCase();
  const items: CompletionItem[] = [];
  if (
    ctx.issueKey &&
    ctx.issueKey.toLowerCase().startsWith(word) &&
    ctx.issueKey.toLowerCase() !== word
  ) {
    items.push({ label: ctx.issueKey, insert: ctx.issueKey, detail: "issue of this branch" });
  }
  if (
    word.length >= 2 &&
    ctx.branch &&
    ctx.branch.toLowerCase().startsWith(word) &&
    ctx.branch.toLowerCase() !== word
  ) {
    items.push({ label: ctx.branch, insert: ctx.branch, detail: "current branch" });
  }
  return items.length ? { from: caret - wordM[1].length, to, items } : null;
}
