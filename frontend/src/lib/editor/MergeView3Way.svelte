<script lang="ts">
  import { keys } from "../ui/keys";
  import { draggable } from "../actions/draggable";
  import { onDestroy, untrack } from "svelte";
  import {
    EditorState,
    RangeSetBuilder,
    StateEffect,
    StateField,
    type Text,
  } from "@codemirror/state";
  import {
    Decoration,
    type DecorationSet,
    EditorView,
    highlightActiveLine,
    keymap,
    lineNumbers,
  } from "@codemirror/view";
  import { defaultKeymap, history, historyKeymap, redo, undo } from "@codemirror/commands";
  import { scarpTheme } from "./theme";
  import { getLanguageExtension } from "./languages";
  import { createScrollSync } from "./scrollSync";
  import { conflictCounter, overviewMarks } from "./mergeOverview";
  import {
    buildThreeWayPlan,
    mergeSimpleConflict,
    type MergeRegion,
    type ThreeWayPlan,
  } from "./threeWayDiff";
  import { ide, type ActiveConflictTab } from "../state/ide.svelte";

  interface Props {
    activeConflict: ActiveConflictTab;
  }

  let { activeConflict }: Props = $props();

  interface HunkState {
    id: number;
    region: MergeRegion;
    cStart: number; // live 0-based half-open line range in Center
    cEnd: number;
    leftApplied: boolean;
    leftIgnored: boolean;
    rightApplied: boolean;
    rightIgnored: boolean;
    editedManually: boolean;
    // Word-level merge of both sides for a conflict, or null when it is a
    // real conflict that needs a human (see mergeSimpleConflict).
    simpleMerge: string[] | null;
  }

  interface ConnectorGeom {
    hunkId: number;
    pathD: string;
    fill: string;
    stroke: string;
    btnTop: number;
    visible: boolean;
    showApply: boolean;
    isAppend: boolean;
    showIgnore: boolean;
    resolved: boolean;
    kind: MergeRegion["kind"];
  }

  const setDecosEffect = StateEffect.define<DecorationSet>();
  function makeDecoField() {
    return StateField.define<DecorationSet>({
      create: () => Decoration.none,
      update(decos, tr) {
        let next = tr.docChanged ? decos.map(tr.changes) : decos;
        for (const eff of tr.effects) {
          if (eff.is(setDecosEffect)) {
            next = eff.value;
          }
        }
        return next;
      },
      provide: (f) => EditorView.decorations.from(f),
    });
  }

  const decoLineConflict = Decoration.line({ class: "cm-m3-conflict" });
  const decoLineLeft = Decoration.line({ class: "cm-m3-left" });
  const decoLineRight = Decoration.line({ class: "cm-m3-right" });
  const decoLineResolved = Decoration.line({ class: "cm-m3-resolved" });
  const decoLineActiveConflict = Decoration.line({ class: "cm-m3-conflict cm-m3-active" });
  const decoLineActiveLeft = Decoration.line({ class: "cm-m3-left cm-m3-active" });
  const decoLineActiveRight = Decoration.line({ class: "cm-m3-right cm-m3-active" });
  const decoLineInsertConflict = Decoration.line({ class: "cm-m3-ins-conflict" });
  const decoLineInsertLeft = Decoration.line({ class: "cm-m3-ins-left" });
  const decoLineInsertRight = Decoration.line({ class: "cm-m3-ins-right" });

  const GUTTER_W = 48;

  let maximized = $state(false);
  let syncScroll = $state(true);
  let hoveredHunkId = $state<number | null>(null);
  let activeHunkId = $state<number | null>(null);

  let oursHost: HTMLDivElement | undefined = $state();
  let resultHost: HTMLDivElement | undefined = $state();
  let theirsHost: HTMLDivElement | undefined = $state();
  let leftGutterEl: HTMLDivElement | undefined = $state();
  let rightGutterEl: HTMLDivElement | undefined = $state();

  let oursView: EditorView | null = null;
  let resultView: EditorView | null = null;
  let theirsView: EditorView | null = null;

  let plan = $state<ThreeWayPlan | null>(null);
  let hunks = $state<HunkState[]>([]);
  let resultText = $state("");
  let leftConnectors = $state<ConnectorGeom[]>([]);
  let rightConnectors = $state<ConnectorGeom[]>([]);
  let gutterHeight = $state(500);

  const scrollSync = createScrollSync(() => syncScroll);
  let applyingProgrammatically = false;
  let rafDrawId = 0;

  let ctx = $derived(activeConflict.conflict.context);
  let oursLabel = $derived(ctx?.oursLabel || "Your Version (Local)");
  let theirsLabel = $derived(ctx?.theirsLabel || "Incoming Changes (Theirs)");
  let repoState = $derived(ide.gitStatus?.state ?? "normal");
  let conflictedFiles = $derived((ide.gitStatus?.changes ?? []).filter((c) => c.conflicted));
  let currentFileIndex = $derived(
    conflictedFiles.findIndex((f) => f.path === activeConflict.relPath),
  );
  let fileName = $derived(activeConflict.relPath.split("/").pop() || activeConflict.relPath);

  function isHunkResolved(h: HunkState): boolean {
    if (h.editedManually) return true;
    switch (h.region.kind) {
      case "leftOnly":
        return h.leftApplied || h.leftIgnored;
      case "rightOnly":
        return h.rightApplied || h.rightIgnored;
      case "bothSame":
        return true;
      case "conflict":
        return h.leftApplied || h.rightApplied || (h.leftIgnored && h.rightIgnored);
      default:
        return true;
    }
  }

  let unresolvedConflicts = $derived(
    hunks.filter((h) => h.region.kind === "conflict" && !isHunkResolved(h)),
  );
  let unresolvedNonConflicts = $derived(
    hunks.filter(
      (h) => (h.region.kind === "leftOnly" || h.region.kind === "rightOnly") && !isHunkResolved(h),
    ),
  );
  let totalUnresolved = $derived(unresolvedConflicts.length + unresolvedNonConflicts.length);

  // Overview strip next to the Result: where every change is, and what is visible.
  let overviewHunks = $derived(
    hunks.map((h) => ({
      id: h.id,
      kind: h.region.kind,
      cStart: h.cStart,
      cEnd: h.cEnd,
      resolved: isHunkResolved(h),
    })),
  );
  let resultLineCount = $derived(resultText.split("\n").length);
  let marks = $derived(overviewMarks(overviewHunks, resultLineCount));
  let counter = $derived(conflictCounter(overviewHunks, activeHunkId));
  let resultViewport = $state({ top: 0, height: 1 });

  function updateResultViewport() {
    const dom = resultView?.scrollDOM;
    if (!dom || dom.scrollHeight <= 0) return;
    resultViewport = {
      top: dom.scrollTop / dom.scrollHeight,
      height: Math.min(1, dom.clientHeight / dom.scrollHeight),
    };
  }

  function onOverviewClick(e: MouseEvent) {
    const dom = resultView?.scrollDOM;
    if (!dom) return;
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const frac = (e.clientY - rect.top) / Math.max(1, rect.height);
    // A user-like scroll: the other panes follow it when Sync is on.
    dom.scrollTop = frac * dom.scrollHeight - dom.clientHeight / 2;
  }

  let conflictIds = $derived(hunks.filter((h) => h.region.kind === "conflict").map((h) => h.id));

  const markTitle = (m: (typeof marks)[number]) => {
    const what =
      m.kind === "conflict"
        ? `Conflict ${conflictIds.indexOf(m.id) + 1} of ${conflictIds.length}`
        : m.kind === "leftOnly"
          ? "Change from left"
          : "Change from right";
    const lines = m.toLine > m.fromLine ? `lines ${m.fromLine}–${m.toLine}` : `line ${m.fromLine}`;
    return `${what} · ${lines}${m.resolved ? " · resolved" : ""}`;
  };

  let simpleConflicts = $derived(unresolvedConflicts.filter((h) => h.simpleMerge));
  let hasLeftMarkers = $derived(/^<<<<<<<(?: |$)/m.test(resultText));

  function hasTrailingNewlineDoc(doc: Text): boolean {
    return doc.length > 0 && doc.sliceString(doc.length - 1, doc.length) === "\n";
  }

  function logicalLineCount(doc: Text): number {
    if (doc.length === 0) return 0;
    return hasTrailingNewlineDoc(doc) ? doc.lines - 1 : doc.lines;
  }

  function replaceCenterLineRange(
    view: EditorView,
    cStart: number,
    cEnd: number,
    newLines: string[],
  ): void {
    const doc = view.state.doc;
    const logCount = logicalLineCount(doc);
    const s = Math.max(0, Math.min(cStart, logCount));
    const e = Math.max(s, Math.min(cEnd, logCount));
    const hasTN = hasTrailingNewlineDoc(doc);

    let from: number;
    let to: number;
    let insert: string;

    if (s < e) {
      from = doc.line(s + 1).from;
      const endsWithNewline = e < doc.lines;
      to = endsWithNewline ? doc.line(e).to + 1 : doc.line(e).to;

      if (newLines.length === 0) {
        if (!endsWithNewline && s > 0) {
          from = doc.line(s).to;
        }
        insert = "";
      } else {
        insert = newLines.join("\n") + (endsWithNewline ? "\n" : "");
      }
    } else {
      // Pure insertion at line index s
      if (newLines.length === 0) return;
      if (doc.length === 0) {
        from = 0;
        to = 0;
        insert = newLines.join("\n") + (plan?.hasTrailingNewline ? "\n" : "");
      } else if (s < doc.lines) {
        from = doc.line(s + 1).from;
        to = from;
        insert = newLines.join("\n") + "\n";
      } else {
        from = doc.length;
        to = doc.length;
        insert = (hasTN ? "" : "\n") + newLines.join("\n") + (hasTN ? "\n" : "");
      }
    }

    applyingProgrammatically = true;
    try {
      view.dispatch({ changes: { from, to, insert } });
      resultText = view.state.doc.toString();
    } finally {
      applyingProgrammatically = false;
    }
  }

  function applyHunkSide(hunkId: number, side: "left" | "right") {
    if (!resultView) return;
    const idx = hunks.findIndex((h) => h.id === hunkId);
    if (idx < 0) return;
    const h = hunks[idx];
    const sideLines = side === "left" ? h.region.leftLines : h.region.rightLines;

    const alreadyAppliedOther =
      h.region.kind === "conflict" && (side === "left" ? h.rightApplied : h.leftApplied);

    let oldCount: number;
    let newCount: number;
    if (alreadyAppliedOther) {
      // Append this side right after the already-applied opposite side (Left+Right or Right+Left)
      replaceCenterLineRange(resultView, h.cEnd, h.cEnd, sideLines);
      oldCount = h.cEnd - h.cStart;
      newCount = oldCount + sideLines.length;
    } else {
      oldCount = h.cEnd - h.cStart;
      replaceCenterLineRange(resultView, h.cStart, h.cEnd, sideLines);
      newCount = sideLines.length;
    }

    const delta = newCount - oldCount;
    hunks = hunks.map((item, i) => {
      if (i === idx) {
        return {
          ...item,
          cEnd: item.cStart + newCount,
          leftApplied: side === "left" ? true : item.leftApplied,
          rightApplied: side === "right" ? true : item.rightApplied,
          leftIgnored: side === "left" ? false : item.leftIgnored,
          rightIgnored: side === "right" ? false : item.rightIgnored,
          editedManually: false,
        };
      }
      if (i > idx && delta !== 0) {
        return { ...item, cStart: item.cStart + delta, cEnd: item.cEnd + delta };
      }
      return item;
    });

    activeHunkId = hunkId;
    refreshAllDecorations();
    scheduleDrawConnectors();
  }

  // Puts word-merged lines (both sides' edits) into the Result for one conflict.
  function applyMergedLines(hunkId: number, lines: string[]) {
    if (!resultView) return;
    const idx = hunks.findIndex((h) => h.id === hunkId);
    if (idx < 0) return;
    const h = hunks[idx];
    replaceCenterLineRange(resultView, h.cStart, h.cEnd, lines);
    const delta = lines.length - (h.cEnd - h.cStart);
    hunks = hunks.map((item, i) => {
      if (i === idx) {
        return {
          ...item,
          cEnd: item.cStart + lines.length,
          leftApplied: true,
          rightApplied: true,
          leftIgnored: false,
          rightIgnored: false,
          editedManually: false,
        };
      }
      if (i > idx && delta !== 0) {
        return { ...item, cStart: item.cStart + delta, cEnd: item.cEnd + delta };
      }
      return item;
    });
  }

  function resolveSimpleConflicts() {
    if (!resultView) return;
    const todo = simpleConflicts.map((h) => ({ id: h.id, lines: h.simpleMerge! }));
    for (const t of todo) applyMergedLines(t.id, t.lines);
    refreshAllDecorations();
    scheduleDrawConnectors();
    if (todo.length === 0) {
      ide.notify("No simple conflicts to resolve");
      return;
    }
    ide.notify(`Resolved ${todo.length} simple conflict${todo.length === 1 ? "" : "s"}`);
    if (unresolvedConflicts.length > 0) scrollToHunk(unresolvedConflicts[0].id);
  }

  function ignoreHunkSide(hunkId: number, side: "left" | "right") {
    hunks = hunks.map((item) => {
      if (item.id !== hunkId) return item;
      if (side === "left") return { ...item, leftIgnored: true };
      return { ...item, rightIgnored: true };
    });
    refreshAllDecorations();
    scheduleDrawConnectors();
  }

  function applyAllNonConflicting() {
    if (!resultView) return;
    let appliedCount = 0;
    // Apply from top to bottom cleanly
    const ids = hunks
      .filter(
        (h) =>
          (h.region.kind === "leftOnly" || h.region.kind === "rightOnly") && !isHunkResolved(h),
      )
      .map((h) => ({
        id: h.id,
        side: h.region.kind === "leftOnly" ? ("left" as const) : ("right" as const),
      }));
    for (const item of ids) {
      applyHunkSide(item.id, item.side);
      appliedCount++;
    }
    if (appliedCount > 0) {
      ide.notify(`Applied ${appliedCount} non-conflicting change${appliedCount === 1 ? "" : "s"}`);
      // Jump straight to the first remaining conflict if any
      if (unresolvedConflicts.length > 0) {
        scrollToHunk(unresolvedConflicts[0].id);
      }
    } else {
      ide.notify("No remaining non-conflicting changes");
    }
  }

  function acceptEntireSide(side: "left" | "right") {
    if (!resultView) return;
    const text =
      side === "left" ? activeConflict.conflict.oursContent : activeConflict.conflict.theirsContent;
    applyingProgrammatically = true;
    try {
      resultView.dispatch({
        changes: { from: 0, to: resultView.state.doc.length, insert: text },
      });
      resultText = resultView.state.doc.toString();
    } finally {
      applyingProgrammatically = false;
    }
    hunks = hunks.map((h) => ({
      ...h,
      cStart: side === "left" ? h.region.leftStart : h.region.rightStart,
      cEnd: side === "left" ? h.region.leftEnd : h.region.rightEnd,
      leftApplied:
        side === "left" && (h.region.kind === "leftOnly" || h.region.kind === "conflict"),
      rightApplied:
        side === "right" && (h.region.kind === "rightOnly" || h.region.kind === "conflict"),
      leftIgnored: side === "right",
      rightIgnored: side === "left",
      editedManually: false,
    }));
    refreshAllDecorations();
    scheduleDrawConnectors();
  }

  function resetMerge() {
    if (!plan || !resultView) return;
    applyingProgrammatically = true;
    try {
      resultView.dispatch({
        changes: { from: 0, to: resultView.state.doc.length, insert: plan.initialCenterText },
      });
      resultText = resultView.state.doc.toString();
    } finally {
      applyingProgrammatically = false;
    }
    hunks = buildInitialHunks(plan);
    refreshAllDecorations();
    scheduleDrawConnectors();
  }

  function buildInitialHunks(p: ThreeWayPlan): HunkState[] {
    const list: HunkState[] = [];
    for (let i = 0; i < p.regions.length; i++) {
      const r = p.regions[i];
      if (r.kind === "equal") continue;
      const cr = p.initialCenterRanges[i];
      list.push({
        id: r.id,
        region: r,
        cStart: cr.start,
        cEnd: cr.end,
        leftApplied: r.kind === "bothSame",
        leftIgnored: false,
        rightApplied: r.kind === "bothSame",
        rightIgnored: false,
        editedManually: false,
        simpleMerge: r.kind === "conflict" ? mergeSimpleConflict(r) : null,
      });
    }
    return list;
  }

  function buildPaneDecorations(doc: Text, pane: "left" | "center" | "right"): DecorationSet {
    const entries: Array<{ from: number; deco: Decoration }> = [];
    const total = doc.lines;
    if (total === 0) return Decoration.none;

    for (const h of hunks) {
      const resolved = isHunkResolved(h);
      const isFocused = h.id === activeHunkId || h.id === hoveredHunkId;
      const kind = h.region.kind;

      if (pane === "left" && kind === "rightOnly") continue;
      if (pane === "right" && kind === "leftOnly") continue;

      const start =
        pane === "left" ? h.region.leftStart : pane === "right" ? h.region.rightStart : h.cStart;
      const end =
        pane === "left" ? h.region.leftEnd : pane === "right" ? h.region.rightEnd : h.cEnd;

      let lineDeco: Decoration;
      let insDeco: Decoration;
      if (resolved) {
        lineDeco = decoLineResolved;
        insDeco = decoLineResolved;
      } else if (kind === "conflict") {
        lineDeco = isFocused ? decoLineActiveConflict : decoLineConflict;
        insDeco = decoLineInsertConflict;
      } else if (kind === "leftOnly") {
        lineDeco = isFocused ? decoLineActiveLeft : decoLineLeft;
        insDeco = decoLineInsertLeft;
      } else {
        lineDeco = isFocused ? decoLineActiveRight : decoLineRight;
        insDeco = decoLineInsertRight;
      }

      if (start < end) {
        const lStart = Math.max(1, Math.min(start + 1, total));
        const lEnd = Math.max(lStart, Math.min(end, total));
        for (let ln = lStart; ln <= lEnd; ln++) {
          entries.push({ from: doc.line(ln).from, deco: lineDeco });
        }
      } else if (!resolved) {
        // 0-line insertion/deletion point indicator
        const targetLn = Math.max(1, Math.min(start + 1, total));
        entries.push({ from: doc.line(targetLn).from, deco: insDeco });
      }
    }

    entries.sort((a, b) => a.from - b.from);
    const builder = new RangeSetBuilder<Decoration>();
    let lastFrom = -1;
    for (const e of entries) {
      if (e.from === lastFrom) continue;
      lastFrom = e.from;
      builder.add(e.from, e.from, e.deco);
    }
    return builder.finish();
  }

  function refreshAllDecorations() {
    if (oursView) {
      oursView.dispatch({
        effects: setDecosEffect.of(buildPaneDecorations(oursView.state.doc, "left")),
      });
    }
    if (resultView) {
      resultView.dispatch({
        effects: setDecosEffect.of(buildPaneDecorations(resultView.state.doc, "center")),
      });
    }
    if (theirsView) {
      theirsView.dispatch({
        effects: setDecosEffect.of(buildPaneDecorations(theirsView.state.doc, "right")),
      });
    }
  }

  function getLineRangePixels(
    view: EditorView,
    startLine: number,
    endLine: number,
  ): { top: number; bottom: number } {
    const doc = view.state.doc;
    const total = doc.lines;
    const scrollTop = view.scrollDOM.scrollTop;
    if (total === 0) return { top: 0, bottom: 3 };

    if (startLine < endLine) {
      const sLn = Math.max(1, Math.min(startLine + 1, total));
      const eLn = Math.max(sLn, Math.min(endLine, total));
      const b1 = view.lineBlockAt(doc.line(sLn).from);
      const b2 = view.lineBlockAt(doc.line(eLn).from);
      return {
        top: b1.top - scrollTop,
        bottom: Math.max(b1.top - scrollTop + 4, b2.bottom - scrollTop),
      };
    }

    // 0-line slot (pure insert/delete point)
    if (startLine < total) {
      const b = view.lineBlockAt(doc.line(Math.max(1, startLine + 1)).from);
      const y = b.top - scrollTop;
      return { top: y - 1.5, bottom: y + 1.5 };
    }
    const b = view.lineBlockAt(doc.line(total).from);
    const y = b.bottom - scrollTop;
    return { top: y - 1.5, bottom: y + 1.5 };
  }

  function connectorColors(kind: MergeRegion["kind"], resolved: boolean, active: boolean) {
    if (resolved) {
      return {
        fill: active ? "rgba(148, 163, 184, 0.16)" : "rgba(148, 163, 184, 0.08)",
        stroke: active ? "rgba(148, 163, 184, 0.45)" : "rgba(148, 163, 184, 0.22)",
      };
    }
    if (kind === "conflict") {
      return {
        fill: active ? "rgba(229, 83, 98, 0.34)" : "rgba(229, 83, 98, 0.22)",
        stroke: active ? "rgba(240, 118, 130, 0.85)" : "rgba(229, 83, 98, 0.55)",
      };
    }
    if (kind === "leftOnly") {
      return {
        fill: active ? "rgba(78, 142, 247, 0.30)" : "rgba(78, 142, 247, 0.19)",
        stroke: active ? "rgba(122, 173, 255, 0.85)" : "rgba(78, 142, 247, 0.55)",
      };
    }
    return {
      fill: active ? "rgba(89, 179, 113, 0.30)" : "rgba(89, 179, 113, 0.19)",
      stroke: active ? "rgba(118, 212, 142, 0.85)" : "rgba(89, 179, 113, 0.55)",
    };
  }

  function drawConnectorsNow() {
    rafDrawId = 0;
    if (!oursView || !resultView || !theirsView) return;
    const hPx = leftGutterEl?.clientHeight || resultView.scrollDOM.clientHeight || 500;
    gutterHeight = hPx;
    updateResultViewport();

    const nextLeft: ConnectorGeom[] = [];
    const nextRight: ConnectorGeom[] = [];
    const cx = GUTTER_W * 0.5;

    for (const h of hunks) {
      const resolved = isHunkResolved(h);
      const active = h.id === activeHunkId || h.id === hoveredHunkId;
      const cBox = getLineRangePixels(resultView, h.cStart, h.cEnd);

      // Left <-> Center connector
      if (
        h.region.kind === "leftOnly" ||
        h.region.kind === "conflict" ||
        h.region.kind === "bothSame"
      ) {
        const lBox = getLineRangePixels(oursView, h.region.leftStart, h.region.leftEnd);
        const visible =
          Math.max(lBox.bottom, cBox.bottom) > -20 && Math.min(lBox.top, cBox.top) < hPx + 20;
        if (visible) {
          const colors = connectorColors(h.region.kind, resolved, active);
          const d = `M 0 ${lBox.top} C ${cx} ${lBox.top}, ${cx} ${cBox.top}, ${GUTTER_W} ${cBox.top} L ${GUTTER_W} ${cBox.bottom} C ${cx} ${cBox.bottom}, ${cx} ${lBox.bottom}, 0 ${lBox.bottom} Z`;
          const isAppend = h.region.kind === "conflict" && h.rightApplied && !h.leftApplied;
          const showApply =
            h.region.kind !== "bothSame" && !h.leftApplied && (!h.leftIgnored || isAppend);
          const showIgnore = h.region.kind !== "bothSame" && !resolved && !h.leftIgnored;
          const btnTop = Math.max(2, Math.min(hPx - 22, lBox.top + 1));
          nextLeft.push({
            hunkId: h.id,
            pathD: d,
            fill: colors.fill,
            stroke: colors.stroke,
            btnTop,
            visible: true,
            showApply,
            isAppend,
            showIgnore,
            resolved,
            kind: h.region.kind,
          });
        }
      }

      // Center <-> Right connector
      if (
        h.region.kind === "rightOnly" ||
        h.region.kind === "conflict" ||
        h.region.kind === "bothSame"
      ) {
        const rBox = getLineRangePixels(theirsView, h.region.rightStart, h.region.rightEnd);
        const visible =
          Math.max(rBox.bottom, cBox.bottom) > -20 && Math.min(rBox.top, cBox.top) < hPx + 20;
        if (visible) {
          const colors = connectorColors(h.region.kind, resolved, active);
          const d = `M 0 ${cBox.top} C ${cx} ${cBox.top}, ${cx} ${rBox.top}, ${GUTTER_W} ${rBox.top} L ${GUTTER_W} ${rBox.bottom} C ${cx} ${rBox.bottom}, ${cx} ${cBox.bottom}, 0 ${cBox.bottom} Z`;
          const isAppend = h.region.kind === "conflict" && h.leftApplied && !h.rightApplied;
          const showApply =
            h.region.kind !== "bothSame" && !h.rightApplied && (!h.rightIgnored || isAppend);
          const showIgnore = h.region.kind !== "bothSame" && !resolved && !h.rightIgnored;
          const btnTop = Math.max(2, Math.min(hPx - 22, rBox.top + 1));
          nextRight.push({
            hunkId: h.id,
            pathD: d,
            fill: colors.fill,
            stroke: colors.stroke,
            btnTop,
            visible: true,
            showApply,
            isAppend,
            showIgnore,
            resolved,
            kind: h.region.kind,
          });
        }
      }
    }

    leftConnectors = nextLeft;
    rightConnectors = nextRight;
  }

  function scheduleDrawConnectors() {
    if (rafDrawId) return;
    rafDrawId = requestAnimationFrame(drawConnectorsNow);
  }

  function scrollToHunk(hunkId: number) {
    const h = hunks.find((item) => item.id === hunkId);
    if (!h || !oursView || !resultView || !theirsView) return;
    activeHunkId = hunkId;

    const centerLine = (view: EditorView, line0: number) => {
      const ln = Math.max(1, Math.min(line0 + 1, view.state.doc.lines));
      const b = view.lineBlockAt(view.state.doc.line(ln).from);
      const targetTop = Math.max(0, b.top - view.scrollDOM.clientHeight * 0.32);
      scrollSync.setScrollTop(view.scrollDOM, targetTop);
    };

    centerLine(oursView, h.region.leftStart);
    centerLine(resultView, h.cStart);
    centerLine(theirsView, h.region.rightStart);
    requestAnimationFrame(() => {
      refreshAllDecorations();
      scheduleDrawConnectors();
    });
  }

  function jumpNextChange(dir: -1 | 1) {
    const targets =
      unresolvedConflicts.length > 0
        ? unresolvedConflicts
        : hunks.filter((h) => !isHunkResolved(h));
    const list = targets.length > 0 ? targets : hunks;
    if (list.length === 0) return;

    const curIdx = activeHunkId !== null ? list.findIndex((h) => h.id === activeHunkId) : -1;
    let nextIdx: number;
    if (curIdx < 0) {
      nextIdx = dir === 1 ? 0 : list.length - 1;
    } else {
      nextIdx = (curIdx + dir + list.length) % list.length;
    }
    scrollToHunk(list[nextIdx].id);
  }

  function attachScrollHandler(source: EditorView, others: () => Array<EditorView | null>) {
    const dom = source.scrollDOM;
    const onScroll = () => {
      scrollSync.onScroll(
        dom,
        others().map((v) => v?.scrollDOM ?? null),
      );
      scheduleDrawConnectors();
    };
    dom.addEventListener("scroll", onScroll, { passive: true });
    return () => dom.removeEventListener("scroll", onScroll);
  }

  let cleanupFns: Array<() => void> = [];

  function destroyViews() {
    if (rafDrawId) {
      cancelAnimationFrame(rafDrawId);
      rafDrawId = 0;
    }
    for (const off of cleanupFns) off();
    cleanupFns = [];
    oursView?.destroy();
    resultView?.destroy();
    theirsView?.destroy();
    oursView = null;
    resultView = null;
    theirsView = null;
  }

  function mountAllViews(ac: ActiveConflictTab) {
    if (!oursHost || !resultHost || !theirsHost) return;
    destroyViews();

    const p = buildThreeWayPlan(
      ac.conflict.baseContent || "",
      ac.conflict.oursContent || "",
      ac.conflict.theirsContent || "",
    );
    plan = p;
    const initialHunks = buildInitialHunks(p);
    hunks = initialHunks;
    resultText = p.initialCenterText;
    hoveredHunkId = null;

    const langExt = getLanguageExtension(ac.conflict.language);
    const roCommon = [lineNumbers(), scarpTheme, langExt, EditorState.readOnly.of(true)];

    oursView = new EditorView({
      state: EditorState.create({
        doc: ac.conflict.oursContent || "",
        extensions: [...roCommon, makeDecoField()],
      }),
      parent: oursHost,
    });

    theirsView = new EditorView({
      state: EditorState.create({
        doc: ac.conflict.theirsContent || "",
        extensions: [...roCommon, makeDecoField()],
      }),
      parent: theirsHost,
    });

    resultView = new EditorView({
      state: EditorState.create({
        doc: p.initialCenterText,
        extensions: [
          lineNumbers(),
          highlightActiveLine(),
          history(),
          keymap.of([...defaultKeymap, ...historyKeymap]),
          scarpTheme,
          langExt,
          makeDecoField(),
          EditorView.updateListener.of((update) => {
            if (update.docChanged) {
              resultText = update.state.doc.toString();
              if (!applyingProgrammatically) {
                // Remap hunk center line ranges after manual typing or Cmd+Z
                const prevDoc = update.startState.doc;
                const nextDoc = update.state.doc;
                const prevLog = logicalLineCount(prevDoc);
                const nextLog = logicalLineCount(nextDoc);

                hunks = hunks.map((h) => {
                  const sClamped = Math.max(0, Math.min(h.cStart, prevLog));
                  const eClamped = Math.max(sClamped, Math.min(h.cEnd, prevLog));
                  const fromPos =
                    sClamped < prevDoc.lines ? prevDoc.line(sClamped + 1).from : prevDoc.length;
                  const toPos =
                    eClamped > sClamped
                      ? eClamped < prevDoc.lines
                        ? prevDoc.line(eClamped).to + 1
                        : prevDoc.line(eClamped).to
                      : fromPos;

                  const mappedFrom = update.changes.mapPos(fromPos, 1);
                  const mappedTo = update.changes.mapPos(toPos, -1);

                  const newStart = Math.max(
                    0,
                    Math.min(nextDoc.lineAt(mappedFrom).number - 1, nextLog),
                  );
                  let newEnd = newStart;
                  if (mappedTo > mappedFrom) {
                    const endPosAdjusted =
                      mappedTo > mappedFrom && nextDoc.sliceString(mappedTo - 1, mappedTo) === "\n"
                        ? mappedTo - 1
                        : mappedTo;
                    newEnd = Math.max(
                      newStart,
                      Math.min(nextDoc.lineAt(endPosAdjusted).number, nextLog),
                    );
                  }

                  // Check if user's edit touched inside this hunk
                  let touched = false;
                  update.changes.iterChangedRanges((cf, ct) => {
                    if (ct >= fromPos && cf <= toPos) touched = true;
                  });

                  return {
                    ...h,
                    cStart: newStart,
                    cEnd: newEnd,
                    editedManually: touched ? true : h.editedManually,
                  };
                });
                refreshAllDecorations();
              }
              scheduleDrawConnectors();
            } else if (update.geometryChanged) {
              scheduleDrawConnectors();
            }
          }),
        ],
      }),
      parent: resultHost,
    });

    cleanupFns = [
      attachScrollHandler(oursView, () => [resultView, theirsView]),
      attachScrollHandler(resultView, () => [oursView, theirsView]),
      attachScrollHandler(theirsView, () => [oursView, resultView]),
    ];

    const ro = new ResizeObserver(() => scheduleDrawConnectors());
    if (leftGutterEl) ro.observe(leftGutterEl);
    if (resultHost) ro.observe(resultHost);
    cleanupFns.push(() => ro.disconnect());

    refreshAllDecorations();
    requestAnimationFrame(() => {
      drawConnectorsNow();
      // Take every one-sided change right away, and merge the simple conflicts when that is
      // switched on too, so only the real conflicts are left (Settings → Git; undo with ⌘Z).
      const autoApply = ide.settings.gitMergeAutoApply && unresolvedNonConflicts.length > 0;
      const autoSimple = ide.settings.gitMergeAutoSimple && simpleConflicts.length > 0;
      if (autoApply) applyAllNonConflicting();
      if (autoSimple) resolveSimpleConflicts();
      if (autoApply || autoSimple) return;
      // Jump automatically to the first conflict (or first change)
      const firstConflict =
        initialHunks.find((h) => h.region.kind === "conflict") ?? initialHunks[0];
      if (firstConflict) {
        scrollToHunk(firstConflict.id);
      }
    });
  }

  $effect(() => {
    const ac = activeConflict;
    if (!oursHost || !resultHost || !theirsHost) return;
    // Re-mount only for a new conflict; the merge state it writes (hunks,
    // result text) must not re-trigger this effect and wipe the user's work.
    untrack(() => mountAllViews(ac));
  });

  // Redraw connectors smoothly when maximize state toggles
  $effect(() => {
    void maximized;
    const t = setTimeout(() => scheduleDrawConnectors(), 40);
    return () => clearTimeout(t);
  });

  onDestroy(() => {
    destroyViews();
  });

  // Apply stays locked until every change has been taken or ignored, so
  // nothing is left behind by accident.
  async function applyResolution() {
    if (hasLeftMarkers) {
      ide.notify("Remove remaining <<<<<<< / >>>>>>> markers before applying");
      return;
    }
    if (totalUnresolved > 0) {
      const next = hunks.find((h) => !isHunkResolved(h));
      if (next) scrollToHunk(next.id);
      ide.notify(
        `${totalUnresolved} change${totalUnresolved === 1 ? "" : "s"} still need a decision`,
      );
      return;
    }
    await ide.resolveConflict(activeConflict.relPath, resultText, true);
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === "F7" && e.shiftKey) {
      e.preventDefault();
      jumpNextChange(-1);
    } else if (e.key === "F7") {
      e.preventDefault();
      jumpNextChange(1);
    } else if (e.altKey && e.key === "ArrowDown") {
      e.preventDefault();
      jumpNextChange(1);
    } else if (e.altKey && e.key === "ArrowUp") {
      e.preventDefault();
      jumpNextChange(-1);
    } else if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
      e.preventDefault();
      void applyResolution();
    } else if (e.key === "Escape") {
      e.preventDefault();
      ide.closeConflict();
    }
  }

  function switchToFile(path: string) {
    if (path && path !== activeConflict.relPath) {
      void ide.openConflictMerge(path);
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />

<div class="merge-backdrop" class:maximized role="presentation">
  <div
    use:draggable={{ disabled: maximized, resetOnDoubleClick: false }}
    class="merge-window"
    class:maximized
    role="dialog"
    aria-label={`Merge Revisions for ${fileName}`}
    tabindex="-1"
  >
    <!-- Window Title Bar (double-click to maximize/restore) -->
    <div class="win-hdr" role="presentation" ondblclick={() => (maximized = !maximized)}>
      <div class="win-left">
        <span class="win-badge">3-WAY MERGE</span>
        <span class="win-title">Merge Revisions for <strong>{fileName}</strong></span>
        <span class="win-path" title={activeConflict.relPath}>{activeConflict.relPath}</span>
        {#if conflictedFiles.length > 1}
          <div class="file-nav">
            <button
              type="button"
              class="fn-btn"
              title="Previous conflicted file"
              disabled={currentFileIndex <= 0}
              onclick={() => switchToFile(conflictedFiles[currentFileIndex - 1]?.path)}
            >
              ‹
            </button>
            <select
              class="fn-select"
              value={activeConflict.relPath}
              onchange={(e) => switchToFile((e.currentTarget as HTMLSelectElement).value)}
            >
              {#each conflictedFiles as f, idx (f.path)}
                <option value={f.path}>{idx + 1}/{conflictedFiles.length} · {f.path}</option>
              {/each}
            </select>
            <button
              type="button"
              class="fn-btn"
              title="Next conflicted file"
              disabled={currentFileIndex < 0 || currentFileIndex >= conflictedFiles.length - 1}
              onclick={() => switchToFile(conflictedFiles[currentFileIndex + 1]?.path)}
            >
              ›
            </button>
          </div>
        {/if}
      </div>

      <div class="win-right">
        <button
          type="button"
          class="win-icon-btn"
          title={maximized ? "Restore window size" : "Maximize window"}
          onclick={() => (maximized = !maximized)}
        >
          {#if maximized}
            <svg
              viewBox="0 0 16 16"
              width="13"
              height="13"
              fill="none"
              stroke="currentColor"
              stroke-width="1.5"
            >
              <path
                d="M6 2v4H2M10 14v-4h4M14 6h-4V2M2 10h4v4"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
          {:else}
            <svg
              viewBox="0 0 16 16"
              width="13"
              height="13"
              fill="none"
              stroke="currentColor"
              stroke-width="1.5"
            >
              <path
                d="M2 6V2h4M14 10v4h-4M10 2h4v4M6 14H2v-4"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
          {/if}
        </button>
        <button
          type="button"
          class="win-icon-btn close"
          title="Close (Esc)"
          onclick={() => ide.closeConflict()}
        >
          ×
        </button>
      </div>
    </div>

    <!-- Merge Action Toolbar -->
    <div class="toolbar">
      <div class="tb-group">
        <button
          type="button"
          class="tb-btn"
          title="Previous conflict / change (Shift+F7)"
          onclick={() => jumpNextChange(-1)}
        >
          ↑ Prev
        </button>
        <button
          type="button"
          class="tb-btn"
          title="Next conflict / change (F7)"
          onclick={() => jumpNextChange(1)}
        >
          ↓ Next
        </button>

        <span class="tb-sep"></span>

        {#if counter.unresolved > 0}
          <button
            type="button"
            class="stat-pill red pill-btn"
            title="{counter.unresolved} unresolved of {counter.total} · click for the next one"
            onclick={() => counter.nextId !== null && scrollToHunk(counter.nextId)}
          >
            {counter.label}
          </button>
        {:else if counter.total > 0 && totalUnresolved > 0}
          <span class="stat-pill green">{counter.label}</span>
        {/if}
        {#if unresolvedNonConflicts.length > 0}
          <span class="stat-pill blue">
            {unresolvedNonConflicts.length} non-conflicting
          </span>
        {/if}
        {#if totalUnresolved === 0}
          <span class="stat-pill green">✓ All changes processed</span>
        {/if}
      </div>

      <div class="tb-group">
        <button
          type="button"
          class="tb-btn magic"
          disabled={unresolvedNonConflicts.length === 0}
          title="Automatically apply all blue & green non-conflicting changes, leaving only red conflicts"
          onclick={applyAllNonConflicting}
        >
          «» Apply Non-Conflicting
        </button>
        <button
          type="button"
          class="tb-btn magic"
          disabled={simpleConflicts.length === 0}
          title="Resolve conflicts where both sides changed the same lines but different words"
          onclick={resolveSimpleConflicts}
        >
          ✨ Resolve Simple{simpleConflicts.length ? ` (${simpleConflicts.length})` : ""}
        </button>

        <span class="tb-sep"></span>

        <button
          type="button"
          class="tb-btn"
          title={keys("Undo in Result pane (⌘Z)")}
          onclick={() => resultView && undo(resultView)}
        >
          ↶ Undo
        </button>
        <button
          type="button"
          class="tb-btn"
          title={keys("Redo in Result pane (⇧⌘Z)")}
          onclick={() => resultView && redo(resultView)}
        >
          ↷ Redo
        </button>

        <span class="tb-sep"></span>

        <button
          type="button"
          class="tb-btn"
          title="Replace entire result with Left"
          onclick={() => acceptEntireSide("left")}
        >
          Accept Left »
        </button>
        <button
          type="button"
          class="tb-btn"
          title="Replace entire result with Right"
          onclick={() => acceptEntireSide("right")}
        >
          « Accept Right
        </button>
        <button
          type="button"
          class="tb-btn"
          title="Reset all merge decisions back to Base"
          onclick={resetMerge}
        >
          ↺ Reset
        </button>

        <span class="tb-sep"></span>

        <label class="sync-chk" title="Synchronize vertical scrolling across all 3 panes">
          <input type="checkbox" bind:checked={syncScroll} />
          <span>Sync</span>
        </label>
      </div>
    </div>

    <!-- Every change has been taken or ignored: say so and offer Apply -->
    {#if totalUnresolved === 0 && hunks.length > 0 && !hasLeftMarkers}
      <div class="done-bar">
        <span class="wb-txt">
          <strong>✓ All changes have been processed.</strong>
          Apply to save the Result and mark the file as resolved.
        </span>
        <div class="wb-acts">
          <button
            type="button"
            class="tb-btn done"
            disabled={ide.gitBusy}
            onclick={() => void applyResolution()}
          >
            Apply ({keys("⌘↵")})
          </button>
        </div>
      </div>
    {/if}

    <!-- 3-Pane Split Headers -->
    <div class="pane-headers">
      <div class="ph left-ph">
        <span class="ph-dot left"></span>
        <span class="ph-title" title={oursLabel}>{oursLabel}</span>
        <span class="ph-sub">Read-only</span>
      </div>
      <div class="ph-gutter" aria-hidden="true">→</div>
      <div class="ph center-ph">
        <span class="ph-dot center"></span>
        <span class="ph-title">Result</span>
        <span class="ph-sub">Editable · final merged file</span>
      </div>
      <div class="ph-ov" aria-hidden="true"></div>
      <div class="ph-gutter" aria-hidden="true">←</div>
      <div class="ph right-ph">
        <span class="ph-dot right"></span>
        <span class="ph-title" title={theirsLabel}>{theirsLabel}</span>
        <span class="ph-sub">Read-only</span>
      </div>
    </div>

    <!-- 3 CodeMirror Panes + 2 Interactive SVG Connector Gutters -->
    <div class="panes-grid">
      <div class="pane-host" bind:this={oursHost}></div>

      <!-- Left <-> Center Interactive SVG Connector Gutter -->
      <div class="svg-gutter left-gutter" bind:this={leftGutterEl}>
        <svg class="conn-svg" width={GUTTER_W} height={gutterHeight}>
          {#each leftConnectors as c (c.hunkId)}
            <path
              d={c.pathD}
              fill={c.fill}
              stroke={c.stroke}
              stroke-width="1"
              class="conn-path"
              role="presentation"
              onmouseenter={() => {
                hoveredHunkId = c.hunkId;
                refreshAllDecorations();
                scheduleDrawConnectors();
              }}
              onmouseleave={() => {
                if (hoveredHunkId === c.hunkId) hoveredHunkId = null;
                refreshAllDecorations();
                scheduleDrawConnectors();
              }}
              onclick={() => scrollToHunk(c.hunkId)}
            />
          {/each}
        </svg>

        {#each leftConnectors as c (c.hunkId)}
          {#if c.showApply || c.showIgnore}
            <div
              class="gutter-btns left-btns"
              style:top={`${c.btnTop}px`}
              role="presentation"
              onmouseenter={() => {
                hoveredHunkId = c.hunkId;
                refreshAllDecorations();
                scheduleDrawConnectors();
              }}
              onmouseleave={() => {
                if (hoveredHunkId === c.hunkId) hoveredHunkId = null;
                refreshAllDecorations();
                scheduleDrawConnectors();
              }}
            >
              {#if c.showApply}
                <button
                  type="button"
                  class="g-arrow apply"
                  class:conflict={c.kind === "conflict" && !c.isAppend}
                  class:append={c.isAppend}
                  title={c.isAppend ? "Append Left after Right" : `Accept Left (${oursLabel}) →`}
                  onclick={() => applyHunkSide(c.hunkId, "left")}
                >
                  {c.isAppend ? "+»" : "»"}
                </button>
              {/if}
              {#if c.showIgnore}
                <button
                  type="button"
                  class="g-arrow ignore"
                  title="Ignore Left change"
                  onclick={() => ignoreHunkSide(c.hunkId, "left")}
                >
                  ×
                </button>
              {/if}
            </div>
          {/if}
        {/each}
      </div>

      <div class="pane-host center-host" bind:this={resultHost}></div>

      <!-- Overview of the whole Result: click a mark to jump to that change -->
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="overview" onclick={onOverviewClick}>
        <div
          class="ov-viewport"
          style="top: {resultViewport.top * 100}%; height: {resultViewport.height * 100}%"
        ></div>
        {#each marks as m (m.id)}
          <button
            type="button"
            class="ov-mark {m.kind}"
            class:resolved={m.resolved}
            class:active={m.id === activeHunkId}
            style="top: {m.top * 100}%; height: max(4px, {m.height * 100}%)"
            title={markTitle(m)}
            aria-label={markTitle(m)}
            onclick={(e) => {
              e.stopPropagation();
              scrollToHunk(m.id);
            }}
          ></button>
        {/each}
      </div>

      <!-- Center <-> Right Interactive SVG Connector Gutter -->
      <div class="svg-gutter right-gutter" bind:this={rightGutterEl}>
        <svg class="conn-svg" width={GUTTER_W} height={gutterHeight}>
          {#each rightConnectors as c (c.hunkId)}
            <path
              d={c.pathD}
              fill={c.fill}
              stroke={c.stroke}
              stroke-width="1"
              class="conn-path"
              role="presentation"
              onmouseenter={() => {
                hoveredHunkId = c.hunkId;
                refreshAllDecorations();
                scheduleDrawConnectors();
              }}
              onmouseleave={() => {
                if (hoveredHunkId === c.hunkId) hoveredHunkId = null;
                refreshAllDecorations();
                scheduleDrawConnectors();
              }}
              onclick={() => scrollToHunk(c.hunkId)}
            />
          {/each}
        </svg>

        {#each rightConnectors as c (c.hunkId)}
          {#if c.showApply || c.showIgnore}
            <div
              class="gutter-btns right-btns"
              style:top={`${c.btnTop}px`}
              role="presentation"
              onmouseenter={() => {
                hoveredHunkId = c.hunkId;
                refreshAllDecorations();
                scheduleDrawConnectors();
              }}
              onmouseleave={() => {
                if (hoveredHunkId === c.hunkId) hoveredHunkId = null;
                refreshAllDecorations();
                scheduleDrawConnectors();
              }}
            >
              {#if c.showIgnore}
                <button
                  type="button"
                  class="g-arrow ignore"
                  title="Ignore Right change"
                  onclick={() => ignoreHunkSide(c.hunkId, "right")}
                >
                  ×
                </button>
              {/if}
              {#if c.showApply}
                <button
                  type="button"
                  class="g-arrow apply right-side"
                  class:conflict={c.kind === "conflict" && !c.isAppend}
                  class:append={c.isAppend}
                  title={c.isAppend ? "Append Right after Left" : `← Accept Right (${theirsLabel})`}
                  onclick={() => applyHunkSide(c.hunkId, "right")}
                >
                  {c.isAppend ? "«+" : "«"}
                </button>
              {/if}
            </div>
          {/if}
        {/each}
      </div>

      <div class="pane-host" bind:this={theirsHost}></div>
    </div>

    <!-- Footer Bar -->
    <div class="win-footer">
      <div class="ft-left">
        {#if ctx?.state === "rebasing" && ctx.rebaseTotal > 0}
          <span class="ft-ctx">
            Rebase {ctx.rebaseStep}/{ctx.rebaseTotal}
            {#if ctx.commitHash}
              · <code>{ctx.commitHash}</code> {ctx.commitSubject}
            {/if}
          </span>
        {:else if ctx?.state && ctx.state !== "normal"}
          <span class="ft-ctx">{ctx.state.toUpperCase()} in progress</span>
        {/if}
        <span class="ft-legend">
          <span class="lg-dot blue"></span>Left
          <span class="lg-dot green"></span>Right
          <span class="lg-dot red"></span>Conflict
        </span>
      </div>

      <div class="ft-right">
        {#if repoState === "rebasing" || repoState === "merging" || repoState === "cherry-picking" || repoState === "reverting"}
          <button
            type="button"
            class="ft-btn danger"
            disabled={ide.gitBusy}
            onclick={() => void ide.abortCurrentOperation()}
          >
            Abort {repoState === "rebasing"
              ? "Rebase"
              : repoState === "merging"
                ? "Merge"
                : "Operation"}
          </button>
        {/if}
        <button type="button" class="ft-btn" onclick={() => ide.closeConflict()}> Cancel </button>
        <button
          type="button"
          class="ft-btn primary"
          disabled={ide.gitBusy || hasLeftMarkers || totalUnresolved > 0}
          title={totalUnresolved > 0
            ? `Take or ignore every change first (${totalUnresolved} left)`
            : keys("Save merged Result and mark conflict resolved (⌘Enter)")}
          onclick={() => void applyResolution()}
        >
          Apply {totalUnresolved === 0 ? keys("(⌘↵)") : `(${totalUnresolved} left)`}
        </button>
      </div>
    </div>
  </div>
</div>

<style>
  .merge-backdrop {
    position: fixed;
    inset: 0;
    z-index: 120;
    background: rgba(8, 10, 14, 0.72);
    backdrop-filter: blur(2px);
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 20px;
  }

  .merge-backdrop.maximized {
    padding: 0;
  }

  .merge-window {
    width: min(96vw, 1620px);
    height: 88vh;
    display: flex;
    flex-direction: column;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 28px 80px var(--shadow-color);
    overflow: hidden;
    transition:
      width 120ms ease,
      height 120ms ease,
      border-radius 120ms ease;
  }

  .merge-window.maximized {
    width: 100vw;
    height: 100vh;
    border-radius: 0;
    border: none;
  }

  /* Title bar */
  .win-hdr {
    height: 36px;
    padding: 0 10px 0 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    background: var(--bg-hover);
    border-bottom: 1px solid var(--border-strong);
    flex-shrink: 0;
    -webkit-user-select: none;
    user-select: none;
  }

  .win-left {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    flex: 1;
  }

  .win-badge {
    font-family: var(--font-mono);
    font-size: 9.5px;
    font-weight: 700;
    padding: 1px 6px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--red) 20%, transparent);
    color: var(--red);
    border: 1px solid color-mix(in srgb, var(--red) 45%, transparent);
    flex-shrink: 0;
  }

  .win-title {
    font-size: 12.5px;
    color: var(--text-secondary);
    white-space: nowrap;
  }

  .win-title strong {
    color: var(--text-primary);
    font-weight: 600;
  }

  .win-path {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .file-nav {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    margin-left: 6px;
    flex-shrink: 0;
  }

  .fn-btn {
    width: 20px;
    height: 22px;
    border-radius: 3px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    font-size: 13px;
    line-height: 1;
  }

  .fn-btn:hover:not(:disabled) {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .fn-btn:disabled {
    opacity: 0.6;
  }

  .fn-select {
    height: 22px;
    max-width: 240px;
    padding: 0 20px 0 6px;
    border-radius: 3px;
    background-color: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .win-right {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
  }

  .win-icon-btn {
    width: 26px;
    height: 24px;
    border-radius: 4px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 16px;
  }

  .win-icon-btn:hover {
    background: color-mix(in srgb, var(--text-primary) 8%, transparent);
    color: var(--text-primary);
  }

  .win-icon-btn.close:hover {
    background: color-mix(in srgb, var(--red) 25%, transparent);
    color: var(--red);
  }

  /* Toolbar */
  .toolbar {
    min-height: 34px;
    padding: 4px 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-strong);
    flex-shrink: 0;
  }

  .tb-group {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-wrap: wrap;
  }

  .tb-sep {
    width: 1px;
    height: 16px;
    background: var(--bg-active);
    margin: 0 2px;
  }

  .tb-btn {
    height: 24px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }

  .tb-btn:hover:not(:disabled) {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .tb-btn:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .tb-btn.magic {
    background: color-mix(in srgb, var(--accent) 16%, transparent);
    border-color: color-mix(in srgb, var(--accent) 50%, transparent);
    color: var(--accent-text);
    font-weight: 500;
  }

  .tb-btn.magic:hover:not(:disabled) {
    background: color-mix(in srgb, var(--accent) 28%, transparent);
    color: var(--text-bright);
  }

  .stat-pill {
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 600;
    padding: 2px 7px;
    border-radius: 3px;
  }

  .stat-pill.red {
    background: color-mix(in srgb, var(--red) 18%, transparent);
    color: var(--red);
  }

  .stat-pill.blue {
    background: color-mix(in srgb, var(--accent) 16%, transparent);
    color: var(--accent-text);
  }

  .stat-pill.green {
    background: color-mix(in srgb, var(--green) 18%, transparent);
    color: var(--green);
  }

  .pill-btn {
    border: none;
    cursor: var(--cursor-action);
  }

  .pill-btn:hover {
    filter: brightness(1.2);
  }

  /* Overview strip next to the Result */
  .overview {
    position: relative;
    min-height: 0;
    background: var(--bg-surface);
    border-left: 1px solid var(--border-strong);
    cursor: var(--cursor-action);
  }

  .ov-viewport {
    position: absolute;
    left: 0;
    right: 0;
    background: color-mix(in srgb, var(--text-muted) 16%, transparent);
    border-top: 1px solid color-mix(in srgb, var(--text-muted) 35%, transparent);
    border-bottom: 1px solid color-mix(in srgb, var(--text-muted) 35%, transparent);
    pointer-events: none;
  }

  .ov-mark {
    position: absolute;
    left: 2px;
    right: 2px;
    padding: 0;
    border: none;
    border-radius: 1px;
    cursor: var(--cursor-action);
  }

  .ov-mark.conflict {
    background: var(--red);
  }

  .ov-mark.leftOnly {
    background: var(--accent);
  }

  .ov-mark.rightOnly {
    background: var(--green);
  }

  .ov-mark.resolved {
    background: var(--text-muted);
    opacity: 0.35;
  }

  .ov-mark.active {
    outline: 1px solid var(--text-bright);
  }

  .ov-mark:hover {
    filter: brightness(1.3);
  }

  .sync-chk {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 11px;
    color: var(--text-muted);
    cursor: var(--cursor-action);
    -webkit-user-select: none;
    user-select: none;
  }

  /* Warning bar */
  .done-bar {
    padding: 7px 12px;
    background: color-mix(in srgb, var(--green) 14%, transparent);
    border-bottom: 1px solid color-mix(in srgb, var(--green) 40%, transparent);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    font-size: 11.5px;
    color: var(--green);
    flex-shrink: 0;
  }

  .tb-btn.done {
    background: color-mix(in srgb, var(--green) 22%, transparent);
    border-color: color-mix(in srgb, var(--green) 55%, transparent);
    color: var(--green);
  }

  .wb-acts {
    display: flex;
    gap: 6px;
    flex-shrink: 0;
  }

  /* Pane headers */
  .pane-headers {
    height: 26px;
    display: grid;
    grid-template-columns: 1fr 48px 1.15fr 12px 48px 1fr;
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-strong);
    flex-shrink: 0;
  }

  .ph {
    padding: 0 10px;
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    font-size: 11px;
  }

  .ph-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex-shrink: 0;
  }

  .ph-dot.left {
    background: var(--accent-fill);
  }

  .ph-dot.center {
    background: var(--text-secondary);
  }

  .ph-dot.right {
    background: var(--green);
  }

  .ph-title {
    font-weight: 600;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ph-sub {
    margin-left: auto;
    font-size: 10px;
    color: var(--text-muted);
    white-space: nowrap;
  }

  .ph-ov {
    background: var(--bg-surface);
    border-left: 1px solid var(--border-strong);
  }

  .ph-gutter {
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 11px;
    color: var(--text-muted);
    background: var(--bg-surface);
    border-left: 1px solid var(--border-strong);
    border-right: 1px solid var(--border-strong);
  }

  /* 3-pane grid + 2 interactive gutters */
  .panes-grid {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: 1fr 48px 1.15fr 12px 48px 1fr;
    overflow: hidden;
    background: var(--bg-editor);
  }

  .pane-host {
    min-width: 0;
    min-height: 0;
    height: 100%;
    overflow: hidden;
  }

  .pane-host :global(.cm-editor) {
    height: 100%;
  }

  .pane-host :global(.cm-scroller) {
    overflow: auto;
  }

  /* Line diff decorations in all 3 panes */
  .pane-host :global(.cm-m3-conflict) {
    background: color-mix(in srgb, var(--red) 20%, transparent) !important;
  }

  .pane-host :global(.cm-m3-left) {
    background: color-mix(in srgb, var(--accent) 17%, transparent) !important;
  }

  .pane-host :global(.cm-m3-right) {
    background: color-mix(in srgb, var(--green) 17%, transparent) !important;
  }

  .pane-host :global(.cm-m3-resolved) {
    background: color-mix(in srgb, var(--text-primary) 8%, transparent) !important;
  }

  .pane-host :global(.cm-m3-active) {
    box-shadow: inset 3px 0 0 var(--text-bright);
  }

  .pane-host :global(.cm-m3-ins-conflict) {
    box-shadow: inset 0 2px 0 var(--red);
  }

  .pane-host :global(.cm-m3-ins-left) {
    box-shadow: inset 0 2px 0 var(--accent);
  }

  .pane-host :global(.cm-m3-ins-right) {
    box-shadow: inset 0 2px 0 var(--green);
  }

  /* Interactive SVG Connector Gutters */
  .svg-gutter {
    position: relative;
    width: 48px;
    height: 100%;
    overflow: hidden;
    background: var(--bg-surface);
    border-left: 1px solid var(--border-strong);
    border-right: 1px solid var(--border-strong);
    -webkit-user-select: none;
    user-select: none;
  }

  .conn-svg {
    position: absolute;
    inset: 0;
    width: 48px;
    height: 100%;
    display: block;
  }

  .conn-path {
    cursor: var(--cursor-action);
    transition:
      fill 80ms ease,
      stroke 80ms ease;
  }

  .gutter-btns {
    position: absolute;
    left: 2px;
    right: 2px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 2px;
    pointer-events: none;
    z-index: 2;
  }

  .g-arrow {
    pointer-events: auto;
    height: 19px;
    min-width: 20px;
    padding: 0 3px;
    border-radius: 3px;
    font-family: var(--font-mono);
    font-size: 11px;
    font-weight: 700;
    line-height: 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: var(--cursor-action);
    box-shadow: 0 1px 4px var(--shadow-color);
    transition:
      transform 80ms ease,
      background 80ms ease;
  }

  .g-arrow:hover {
    transform: scale(1.08);
  }

  .g-arrow.apply {
    background: var(--accent-fill);
    border: 1px solid var(--blue);
    color: var(--on-accent);
  }

  .g-arrow.apply:hover {
    background: var(--accent-fill);
  }

  .g-arrow.apply.right-side {
    background: color-mix(in srgb, var(--green) 37%, var(--bg-editor));
    border: 1px solid var(--green);
  }

  .g-arrow.apply.right-side:hover {
    background: var(--green);
  }

  .g-arrow.apply.conflict {
    background: var(--red);
    border: 1px solid var(--red);
    color: var(--on-red);
  }

  .g-arrow.apply.conflict:hover {
    background: var(--red);
  }

  .g-arrow.apply.append {
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    font-size: 9.5px;
    padding: 0 2px;
  }

  .g-arrow.apply.append:hover {
    background: var(--accent-fill);
    border-color: var(--blue);
    color: var(--on-accent);
  }

  .g-arrow.ignore {
    background: var(--bg-hover);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    font-size: 12px;
    font-weight: 500;
  }

  .g-arrow.ignore:hover {
    background: var(--border-strong);
    color: var(--text-bright);
  }

  /* Footer */
  .win-footer {
    height: 40px;
    padding: 0 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    background: var(--bg-hover);
    border-top: 1px solid var(--border-strong);
    flex-shrink: 0;
  }

  .ft-left {
    display: flex;
    align-items: center;
    gap: 14px;
    min-width: 0;
  }

  .ft-ctx {
    font-size: 11px;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ft-ctx code {
    font-family: var(--font-mono);
    color: var(--accent-text);
  }

  .ft-legend {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 10.5px;
    color: var(--text-muted);
    white-space: nowrap;
  }

  .lg-dot {
    width: 7px;
    height: 7px;
    border-radius: 2px;
    display: inline-block;
    margin-left: 4px;
  }

  .lg-dot.blue {
    background: var(--accent-fill);
    margin-left: 0;
  }

  .lg-dot.green {
    background: var(--green);
  }

  .lg-dot.red {
    background: var(--red);
  }

  .ft-right {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-shrink: 0;
  }

  .ft-btn {
    height: 26px;
    padding: 0 12px;
    border-radius: 4px;
    font-size: 12px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .ft-btn:hover:not(:disabled) {
    background: var(--border-strong);
  }

  .ft-btn:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .ft-btn.primary {
    background: var(--accent-fill);
    border-color: var(--blue);
    color: var(--on-accent);
    font-weight: 500;
  }

  .ft-btn.primary:hover:not(:disabled) {
    background: var(--accent-fill);
  }

  .ft-btn.danger {
    background: color-mix(in srgb, var(--red) 16%, transparent);
    border-color: color-mix(in srgb, var(--red) 50%, transparent);
    color: var(--red);
  }

  .ft-btn.danger:hover:not(:disabled) {
    background: color-mix(in srgb, var(--red) 28%, transparent);
    color: var(--text-bright);
  }
</style>
