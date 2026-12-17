<script lang="ts">
  import { keys, terminalClipboardKey } from "../ui/keys";
  import { getContext, onDestroy, onMount } from "svelte";
  import { Clipboard, Events } from "@wailsio/runtime";
  import { Terminal } from "@xterm/xterm";
  import { FitAddon } from "@xterm/addon-fit";
  import { SearchAddon } from "@xterm/addon-search";
  import { Unicode11Addon } from "@xterm/addon-unicode11";
  import { WebLinksAddon } from "@xterm/addon-web-links";
  import { WebglAddon } from "@xterm/addon-webgl";
  import "@xterm/xterm/css/xterm.css";
  import * as TerminalService from "../../../bindings/scarp/internal/terminal/service";
  import type { DataEvent, ExitEvent } from "../../../bindings/scarp/internal/terminal/models";
  import { ide } from "../state/ide.svelte";
  import { terminalTheme, theme } from "../theme/theme.svelte";
  import { SmartHighlighter } from "../terminal/smartHighlight";
  import { createFileLinkProvider } from "../terminal/fileLinks";
  import { loadNerdSymbols, withNerdSymbols } from "../terminal/fonts";
  import { glyphAtlasRefresher } from "../terminal/atlas";
  import { editingKeySequence } from "../terminal/macKeys";
  import { isExternalHttpUrl } from "../security/sanitize";
  import { work } from "../diag/diagnostics";
  import * as PathPickService from "../../../bindings/scarp/internal/pathpick/service";
  import { CommandBlocks, type CommandBlock } from "../terminal/commandBlocks";
  import CommandBlocksOverlay from "./CommandBlocksOverlay.svelte";
  import { isHandingOff, sessionsToClose } from "../terminal/handoff";

  export interface RunSpec {
    command: string;
    env: Record<string, string>;
  }

  interface Props {
    cwd: string;
    active: boolean;
    focused?: boolean;
    program?: "ssh" | "docker";
    args?: string[];
    /** Run Configuration: run `command` in the user's login shell instead of an interactive shell. */
    run?: RunSpec;
    /** Project the session belongs to; defaults to the enclosing TerminalPanel's project. */
    projectKey?: string;
    /** Show this existing session (moved from another window) instead of starting one. */
    attach?: string;
    onFocus?: () => void;
    /** Called when a process starts (with its terminal session id) and when it exits (with its exit code). */
    onStart?: (sessionId: string) => void;
    /** output: the last screenful or so of plain text, for explaining failures. */
    onExit?: (code: number, output?: string) => void;
    /** Replaces the built-in Rerun of a finished run (the Run tool window reruns the config). */
    onRerun?: () => void;
  }

  let {
    cwd,
    active,
    focused = active,
    program,
    args,
    run,
    projectKey,
    attach,
    onFocus,
    onStart,
    onExit,
    onRerun,
  }: Props = $props();

  const contextProjectKey = getContext<(() => string) | undefined>("scarp-terminal-project");
  const terminalProjectKey = () => projectKey ?? contextProjectKey?.() ?? "__default__";

  function trackSession(id: string | null) {
    if (sessionId) ide.unregisterTerminalSession(sessionId);
    sessionId = id;
    if (id) {
      const label = run ? run.command : program ? [program, ...(args ?? [])].join(" ") : "";
      ide.registerTerminalSession(id, terminalProjectKey(), label);
    }
  }

  let hostEl: HTMLDivElement | undefined = $state();
  let wrapEl: HTMLDivElement | undefined = $state();
  let searchInputEl: HTMLInputElement | undefined = $state();
  let sessionId = $state<string | null>(null);
  // The session that ended last: Go keeps its output so the pane can move to another window.
  let lastSessionId: string | null = null;
  // Output sequence of the shown session (see TerminalService.Attach): events at or below it
  // are already on screen.
  let lastSeq = 0;
  // Events that arrive while attaching wait here until the replayed output is written.
  let attachQueue: Array<{ kind: "data"; ev: DataEvent } | { kind: "exit"; ev: ExitEvent }> | null =
    null;
  let term: Terminal | null = null;
  let fitAddon: FitAddon | null = null;
  let searchAddon: SearchAddon | null = null;
  let webglAddon: WebglAddon | null = null;
  let highlighter: SmartHighlighter | null = null;
  let resizeObserver: ResizeObserver | null = null;
  // Command blocks (shell integration marks): see lib/terminal/commandBlocks.ts.
  let blocks = $state<CommandBlocks | null>(null);
  let blocksTick = $state(0);
  let blocksFrame = 0;
  let selectedBlockId = $state<number | null>(null);
  let blocksOn = $state(false); // the shell sends marks
  let overlayTerm = $state.raw<Terminal | null>(null);
  let unsubs: Array<() => void> = [];

  // Find-in-terminal bar (⌘F)
  let searchOpen = $state(false);
  let searchQuery = $state("");
  let searchCase = $state(false);
  let searchRegex = $state(false);
  let searchResult = $state<{ index: number; count: number } | null>(null);
  let exited = $state<{ code: number } | null>(null);

  const DEFAULT_FONT = "SF Mono, Menlo, Monaco, Consolas, monospace";

  function fontFamily(): string {
    return withNerdSymbols(
      ide.settings.terminalFontFamily || ide.settings.editorFontFamily || DEFAULT_FONT,
    );
  }

  export function clear() {
    term?.clear();
    blocks?.reset();
  }

  function redrawBlocks() {
    if (blocksFrame) return;
    blocksFrame = requestAnimationFrame(() => {
      blocksFrame = 0;
      blocksTick++;
    });
  }

  function selectBlock(b: CommandBlock) {
    if (!term || !blocks) return;
    const last = blocks.lastLine(b);
    term.selectLines(b.prompt.line, last);
    selectedBlockId = b.id;
    const buf = term.buffer.active;
    if (b.prompt.line < buf.viewportY || last >= buf.viewportY + term.rows) {
      term.scrollToLine(Math.max(0, b.prompt.line - 1));
    }
  }

  /** ⌘↑ / ⌘↓: select the previous / next command with its output. */
  function jumpBlock(dir: -1 | 1): boolean {
    if (!term || !blocks?.active) return false;
    const buf = term.buffer.active;
    const current = blocks.blocks.find((b) => b.id === selectedBlockId);
    const from = current ? current.prompt.line : dir < 0 ? buf.baseY + buf.cursorY : buf.viewportY;
    const next = blocks.neighbor(from, dir);
    if (next) {
      selectBlock(next);
    } else if (dir > 0) {
      term.clearSelection();
      selectedBlockId = null;
      term.scrollToBottom();
    }
    return true;
  }

  function copyText(text: string) {
    void navigator.clipboard?.writeText(text).catch((err) => {
      ide.notify(`Copy failed: ${ide.cleanErr(err)}`);
    });
  }

  async function saveBlockOutput(b: CommandBlock) {
    if (!blocks) return;
    const text = blocks.outputText(b);
    const base =
      (blocks.commandText(b).split(/\s+/).slice(0, 3).join("-") || "output")
        .replace(/[^\w.-]+/g, "-")
        .replace(/^-+|-+$/g, "")
        .slice(0, 60) || "output";
    try {
      const dest = await PathPickService.PickSave({
        title: "Save Command Output",
        fileName: `${base}.txt`,
        startDir: "~/Downloads",
      });
      if (!dest) return;
      await TerminalService.SaveOutput(dest, text.endsWith("\n") ? text : `${text}\n`);
      ide.notify(`Saved the output to ${dest}`);
    } catch (err) {
      ide.notify(`Save output failed: ${ide.cleanErr(err)}`);
    }
  }

  /** The session this pane shows (running or ended), for moving it to another window. */
  export function currentSession(): string | null {
    return sessionId ?? lastSessionId;
  }

  /** Drops the output Go keeps for the session that ended last. */
  function forgetEnded() {
    if (!lastSessionId) return;
    const old = lastSessionId;
    lastSessionId = null;
    void TerminalService.CloseSession(old);
  }

  export function scrollToBottom() {
    term?.scrollToBottom();
  }

  /** Stops the running process; the terminal keeps its output. */
  export async function stop() {
    if (!sessionId) return;
    const old = sessionId;
    trackSession(null);
    if (run) {
      // Keep the output in Go: the Run tool may move to another window and show it there.
      // Closing the pane (or the next start) frees it.
      lastSessionId = old;
      await TerminalService.StopSession(old);
    } else {
      await TerminalService.CloseSession(old);
    }
    if (!exited) {
      exited = { code: 130 };
      term?.writeln("\r\n\x1b[33m■ Stopped\x1b[0m");
      onExit?.(130);
    }
  }

  export function focus() {
    fitAddon?.fit();
    term?.focus();
  }

  export function openSearch() {
    searchOpen = true;
    const sel = term?.getSelection();
    if (sel && !sel.includes("\n")) searchQuery = sel;
    requestAnimationFrame(() => {
      searchInputEl?.focus();
      searchInputEl?.select();
    });
  }

  function closeSearch() {
    searchOpen = false;
    searchAddon?.clearDecorations();
    searchResult = null;
    term?.focus();
  }

  function searchDecorations() {
    const t = terminalTheme(theme.current);
    return {
      matchBackground: t.selectionBackground,
      matchBorder: "#00000000",
      matchOverviewRuler: t.yellow,
      activeMatchBackground: t.yellow,
      activeMatchBorder: t.yellow,
      activeMatchColorOverviewRuler: t.yellow,
    };
  }

  function findNext(prev = false) {
    if (!searchAddon || !searchQuery) {
      searchAddon?.clearDecorations();
      searchResult = null;
      return;
    }
    const opts = {
      caseSensitive: searchCase,
      regex: searchRegex,
      incremental: !prev,
      decorations: searchDecorations(),
    };
    if (prev) searchAddon.findPrevious(searchQuery, opts);
    else searchAddon.findNext(searchQuery, opts);
  }

  function onSearchKey(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      closeSearch();
    } else if (e.key === "Enter") {
      e.preventDefault();
      findNext(e.shiftKey);
    }
  }

  export async function restart(nextCwd?: string) {
    if (sessionId) {
      const old = sessionId;
      trackSession(null);
      await TerminalService.CloseSession(old);
    }
    forgetEnded();
    if (!term || !fitAddon) return;
    term.reset();
    lastSeq = 0;
    blocks?.reset();
    selectedBlockId = null;
    highlighter?.reset();
    exited = null;
    fitAddon.fit();
    const targetCwd = nextCwd || cwd || ide.workspace?.root || ide.defaultFolder || "";
    try {
      let info;
      if (run) {
        term.writeln(`\x1b[90m▶ ${run.command}\x1b[0m`);
        info = await TerminalService.CreateRunSession(
          targetCwd,
          run.command,
          run.env ?? {},
          term.cols || 100,
          term.rows || 20,
        );
      } else if (program) {
        info = await TerminalService.CreateCommandSession(
          targetCwd,
          program,
          args ?? [],
          term.cols || 100,
          term.rows || 20,
        );
      } else {
        info = await TerminalService.CreateSession(targetCwd, term.cols || 100, term.rows || 20);
      }
      if (info) {
        if (info.warning) term.writeln(`\x1b[33m⚠ ${info.warning}\x1b[0m`);
        trackSession(info.id);
        onStart?.(info.id);
      }
      term.focus();
    } catch (err) {
      term.writeln(`\r\n\x1b[31mFailed to start terminal: ${String(err)}\x1b[0m`);
    }
  }

  function loadWebgl() {
    if (!term || webglAddon) return;
    try {
      const addon = new WebglAddon();
      // GPU context can be lost (sleep, driver reset): fall back to the DOM renderer.
      addon.onContextLoss(() => {
        addon.dispose();
        webglAddon = null;
      });
      term.loadAddon(addon);
      webglAddon = addon;
    } catch {
      webglAddon = null; // WebGL2 unavailable — DOM renderer keeps working
    }
  }

  $effect(() => {
    const t = terminalTheme(theme.current);
    if (term) term.options.theme = t;
  });

  $effect(() => {
    const fs = ide.settings.terminalFontSize || 12;
    const ff = fontFamily();
    if (!term) return;
    let changed = false;
    if (term.options.fontSize !== fs) {
      term.options.fontSize = fs;
      changed = true;
    }
    if (term.options.fontFamily !== ff) {
      term.options.fontFamily = ff;
      changed = true;
    }
    if (changed) fitAddon?.fit();
  });

  $effect(() => {
    const style = (ide.settings.terminalCursorStyle || "bar") as "bar" | "block" | "underline";
    const scrollback = ide.settings.terminalScrollback || 10000;
    if (!term) return;
    term.options.cursorStyle = style;
    term.options.scrollback = scrollback;
  });

  /** Rebuilds the WebGL glyph atlas and repaints: see lib/terminal/atlas.ts. */
  function redrawGlyphs() {
    if (!term) return;
    webglAddon?.clearTextureAtlas();
    term.refresh(0, term.rows - 1);
  }
  const atlasRefresher = glyphAtlasRefresher(redrawGlyphs);

  /** Redraws when the window moves to a display with another pixel ratio. */
  function watchPixelRatio() {
    if (typeof matchMedia !== "function") return;
    let mq: MediaQueryList | null = null;
    const onChange = () => {
      mq?.removeEventListener("change", onChange);
      redrawGlyphs();
      watch();
    };
    const watch = () => {
      mq = matchMedia(`(resolution: ${window.devicePixelRatio}dppx)`);
      mq.addEventListener("change", onChange);
    };
    watch();
    unsubs.push(() => mq?.removeEventListener("change", onChange));
  }

  $effect(() => {
    if (!active) atlasRefresher.setShown(false);
    if (active && fitAddon && term) {
      const shouldFocus = focused;
      requestAnimationFrame(() => {
        fitAddon?.fit();
        atlasRefresher.setShown(true);
        if (sessionId && term) {
          void TerminalService.Resize(sessionId, term.cols, term.rows);
        }
        if (shouldFocus) {
          term?.focus();
        }
      });
    }
  });

  onMount(() => {
    if (!hostEl) return;

    term = new Terminal({
      cursorBlink: true,
      cursorStyle: (ide.settings.terminalCursorStyle || "bar") as "bar" | "block" | "underline",
      cursorInactiveStyle: "outline",
      fontFamily: fontFamily(),
      fontSize: ide.settings.terminalFontSize || 12,
      fontWeight: "normal",
      fontWeightBold: "bold",
      lineHeight: 1.3,
      letterSpacing: 0,
      scrollback: ide.settings.terminalScrollback || 10000,
      smoothScrollDuration: 80,
      fastScrollSensitivity: 5,
      drawBoldTextInBrightColors: true,
      minimumContrastRatio: 4.5,
      macOptionIsMeta: true,
      macOptionClickForcesSelection: true,
      rightClickSelectsWord: true,
      allowProposedApi: true,
      theme: terminalTheme(theme.current),
    });

    fitAddon = new FitAddon();
    searchAddon = new SearchAddon();
    term.loadAddon(fitAddon);
    term.loadAddon(searchAddon);
    term.loadAddon(new Unicode11Addon());
    term.unicode.activeVersion = "11";
    // Clickable http(s) links → system browser
    term.loadAddon(
      new WebLinksAddon((_ev, uri) => {
        if (isExternalHttpUrl(uri)) void ide.openExternalURL(uri);
      }),
    );
    term.open(hostEl);
    loadWebgl();
    fitAddon.fit();
    // Glyphs drawn before the bundled Nerd symbols font loaded are cached as boxes: redraw.
    void loadNerdSymbols().then(redrawGlyphs);
    watchPixelRatio();

    // Clickable file paths (src/app.ts:12:5, Python tracebacks) → open in editor
    term.registerLinkProvider(
      createFileLinkProvider(term, {
        baseDir: () => cwd || ide.workspace?.root || ide.defaultFolder || "",
        open: (abs, line, col) => ide.openFileFromTerminal(abs, line, col),
      }),
    );

    overlayTerm = term;
    blocks = new CommandBlocks(term, () => {
      blocksOn = !!blocks?.active;
      redrawBlocks();
    });
    term.onRender(redrawBlocks);
    term.onScroll(redrawBlocks);
    term.onResize(redrawBlocks);

    highlighter = new SmartHighlighter({
      isAlternateScreen: () => term?.buffer.active.type === "alternate",
    });

    searchAddon.onDidChangeResults((r) => {
      searchResult = r ? { index: r.resultIndex, count: r.resultCount } : null;
    });

    term.onSelectionChange(() => {
      if (!term?.hasSelection()) selectedBlockId = null;
      if (!ide.settings.terminalCopyOnSelect) return;
      const sel = term?.getSelection();
      if (sel) void navigator.clipboard?.writeText(sel).catch(() => {});
    });

    // Terminal-local shortcuts. Returning false stops xterm from sending the key to the shell.
    term.attachCustomKeyEventHandler((e) => {
      if (e.type !== "keydown") return true;
      const mod = e.metaKey || (e.ctrlKey && e.shiftKey);
      if (mod && e.key.toLowerCase() === "f") {
        e.preventDefault();
        openSearch();
        return false;
      }
      if (e.metaKey && e.key.toLowerCase() === "k") {
        e.preventDefault();
        clear();
        return false;
      }
      if (e.metaKey && !e.shiftKey && !e.altKey && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
        if (jumpBlock(e.key === "ArrowUp" ? -1 : 1)) {
          e.preventDefault();
          return false;
        }
      }
      const clip = terminalClipboardKey(e);
      if (clip === "copy") {
        e.preventDefault();
        if (term?.hasSelection()) {
          void navigator.clipboard?.writeText(term.getSelection()).catch(() => {});
        }
        return false;
      }
      if (clip === "paste") {
        e.preventDefault();
        void Clipboard.Text()
          .then((text) => {
            if (text) term?.paste(text);
          })
          .catch(() => {});
        return false;
      }
      if (e.metaKey && e.key.toLowerCase() === "c" && term?.hasSelection()) {
        void navigator.clipboard?.writeText(term.getSelection()).catch(() => {});
        return false;
      }
      // Option/⌘ + ←/→ (word / line jumps): see editingKeySequence.
      const seq = term ? editingKeySequence(e, term.buffer.active.type === "alternate") : null;
      if (seq !== null) {
        e.preventDefault();
        term?.input(seq, true);
        return false;
      }
      return true;
    });

    term.onData((data) => {
      if (sessionId) {
        void TerminalService.Write(sessionId, data);
      }
    });

    unsubs.push(
      Events.On("terminal:data", (ev: { data?: DataEvent }) => {
        if (ev?.data && ev.data.sessionId === sessionId) {
          work.event("terminal:data");
          if (attachQueue) attachQueue.push({ kind: "data", ev: ev.data });
          else applyData(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("terminal:exit", (ev: { data?: ExitEvent }) => {
        if (ev?.data && ev.data.sessionId === sessionId) {
          if (attachQueue) attachQueue.push({ kind: "exit", ev: ev.data });
          else applyExit(ev.data.exitCode ?? 0);
        }
      }),
    );

    resizeObserver = new ResizeObserver(() => {
      if (!active || !fitAddon || !term) return;
      fitAddon.fit();
      if (sessionId) {
        void TerminalService.Resize(sessionId, term.cols, term.rows);
      }
    });
    resizeObserver.observe(hostEl);

    if (attach) void attachTo(attach);
    else void restart(cwd);
  });

  function writeOutput(raw: string) {
    term?.write(
      ide.settings.terminalSmartHighlight && highlighter ? highlighter.transform(raw) : raw,
    );
  }

  function applyData(ev: DataEvent) {
    // Already on screen: part of the output replayed by attachTo.
    if (ev.seq && ev.seq <= lastSeq) return;
    if (ev.seq) lastSeq = ev.seq;
    writeOutput(ev.data);
  }

  function applyExit(code: number) {
    if (!sessionId) return;
    lastSessionId = sessionId;
    trackSession(null);
    exited = { code };
    onExit?.(code, run && code !== 0 ? outputTail(120) : "");
    if (run) {
      const color = code === 0 ? "32" : "31";
      term?.writeln(`\r\n\x1b[${color}m■ Process finished with exit code ${code}\x1b[0m`);
    } else {
      term?.writeln("\r\n\x1b[90m[shell exited — click Restart to open a new session]\x1b[0m");
    }
  }

  /**
   * Shows a session that was running in another window: replays its recent output, then
   * continues with live output. Events that arrive meanwhile are queued, and those already in
   * the replay are skipped by their sequence number, so nothing is lost or shown twice.
   */
  async function attachTo(id: string) {
    attachQueue = [];
    sessionId = id;
    let res: Awaited<ReturnType<typeof TerminalService.Attach>> | null;
    try {
      res = await TerminalService.Attach(id);
    } catch {
      res = null;
    }
    const queued = attachQueue ?? [];
    attachQueue = null;
    if (!res?.found) {
      sessionId = null;
      if (run) {
        // Never start a run configuration again just because its output is gone: that is the
        // user's call (Rerun).
        exited = { code: -1 };
        term?.writeln("\x1b[90m■ The output of this run is no longer available\x1b[0m");
        onExit?.(-1);
        return;
      }
      // The session is gone (e.g. stopped with its project): start a new one like a new pane.
      await restart(cwd);
      return;
    }
    if (res.data) writeOutput(res.data);
    lastSeq = res.seq;
    if (res.exited) {
      sessionId = null;
      lastSessionId = id;
      exited = { code: res.exitCode };
      if (run) {
        if (res.exitCode === 130) {
          term?.writeln("\r\n\x1b[33m■ Stopped\x1b[0m");
        } else {
          const color = res.exitCode === 0 ? "32" : "31";
          term?.writeln(
            `\r\n\x1b[${color}m■ Process finished with exit code ${res.exitCode}\x1b[0m`,
          );
        }
        // It may have ended while no window showed it.
        onExit?.(res.exitCode);
      }
    } else {
      trackSession(id);
    }
    for (const q of queued) {
      if (q.kind === "data") applyData(q.ev);
      else applyExit(q.ev.exitCode ?? 0);
    }
    // The new window may have another size: the shell (and a full-screen program) redraws.
    if (fitAddon && term) {
      fitAddon.fit();
      if (sessionId) void TerminalService.Resize(sessionId, term.cols, term.rows);
    }
  }

  /** The last `lines` lines of the terminal as plain text (wrapped rows joined back). */
  function outputTail(lines: number): string {
    const buf = term?.buffer.active;
    if (!buf) return "";
    const out: string[] = [];
    for (let i = Math.max(0, buf.length - lines * 2); i < buf.length; i++) {
      const line = buf.getLine(i);
      if (!line) continue;
      const text = line.translateToString(true);
      if (line.isWrapped && out.length > 0) out[out.length - 1] += text;
      else out.push(text);
    }
    return out.slice(-lines).join("\n");
  }

  onDestroy(() => {
    for (const off of unsubs) off();
    resizeObserver?.disconnect();
    // Moving to another window: the session keeps running there.
    const handingOff = isHandingOff();
    const close = sessionsToClose({ handingOff, sessionId, lastSessionId });
    if (sessionId && !handingOff) ide.unregisterTerminalSession(sessionId);
    for (const id of close) void TerminalService.CloseSession(id);
    if (blocksFrame) cancelAnimationFrame(blocksFrame);
    blocks?.dispose();
    webglAddon?.dispose();
    term?.dispose();
  });
</script>

<div class="term-wrap" class:hidden={!active} bind:this={wrapEl}>
  {#if searchOpen}
    <div class="term-search" role="search">
      <input
        bind:this={searchInputEl}
        bind:value={searchQuery}
        class="ts-input"
        placeholder="Find in terminal"
        spellcheck="false"
        oninput={() => findNext()}
        onkeydown={onSearchKey}
      />
      <button
        type="button"
        class="ts-opt"
        class:on={searchCase}
        title="Match Case"
        onclick={() => {
          searchCase = !searchCase;
          findNext();
        }}
      >
        Aa
      </button>
      <button
        type="button"
        class="ts-opt"
        class:on={searchRegex}
        title="Regex"
        onclick={() => {
          searchRegex = !searchRegex;
          findNext();
        }}
      >
        .*
      </button>
      <span class="ts-count">
        {#if searchQuery && searchResult}
          {searchResult.count === 0
            ? "No results"
            : `${searchResult.index + 1} of ${searchResult.count}`}
        {/if}
      </span>
      <button
        type="button"
        class="ts-btn"
        title={keys("Previous (⇧Enter)")}
        onclick={() => findNext(true)}
      >
        ↑
      </button>
      <button type="button" class="ts-btn" title="Next (Enter)" onclick={() => findNext()}>
        ↓
      </button>
      <button type="button" class="ts-btn" title="Close (Esc)" onclick={closeSearch}>×</button>
    </div>
  {/if}
  {#if run && exited}
    <div class="run-bar" class:fail={exited.code !== 0}>
      <span>{exited.code === 0 ? "✓ Finished" : `✗ Exit code ${exited.code}`}</span>
      <button
        type="button"
        class="ts-btn rerun"
        onclick={() => (onRerun ? onRerun() : void restart(cwd))}
      >
        ▶ Rerun
      </button>
    </div>
  {/if}
  <div
    class="term-host"
    role="presentation"
    onmousedown={() => onFocus?.()}
    bind:this={hostEl}
  ></div>
  {#if overlayTerm && blocks && wrapEl && blocksOn}
    <CommandBlocksOverlay
      term={overlayTerm}
      {blocks}
      wrap={wrapEl}
      tick={blocksTick}
      selectedId={selectedBlockId}
      onSelect={selectBlock}
      onCopy={copyText}
      onSave={(b) => void saveBlockOutput(b)}
    />
  {/if}
</div>

<style>
  .term-wrap {
    position: relative;
    flex: 1;
    min-height: 0;
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
  }

  .term-wrap.hidden {
    display: none;
  }

  .term-host {
    flex: 1;
    min-height: 0;
    width: 100%;
    padding: 6px 4px 4px 10px;
    overflow: hidden;
    -webkit-user-select: text;
    user-select: text;
  }

  .term-host :global(.xterm) {
    height: 100%;
  }

  .term-host :global(.xterm-viewport) {
    scrollbar-width: thin;
  }

  .term-search {
    position: absolute;
    top: 6px;
    right: 14px;
    z-index: 5;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px 6px;
    border-radius: 6px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    box-shadow: 0 6px 18px rgba(0, 0, 0, 0.35);
    font-size: 12px;
  }

  .ts-input {
    width: 200px;
    height: 22px;
    padding: 0 6px;
    border-radius: 4px;
    border: 1px solid var(--border-strong);
    background: var(--bg-input);
    color: inherit;
    font: inherit;
    outline: none;
  }

  .ts-input:focus {
    border-color: var(--accent);
  }

  .ts-opt,
  .ts-btn {
    height: 22px;
    min-width: 22px;
    padding: 0 5px;
    border: 1px solid transparent;
    border-radius: 4px;
    background: transparent;
    color: var(--text-muted);
    font: inherit;
    cursor: var(--cursor-action);
  }

  .ts-opt:hover,
  .ts-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .ts-opt.on {
    border-color: var(--accent);
    color: var(--text-primary);
  }

  .ts-count {
    min-width: 64px;
    text-align: center;
    color: var(--text-muted);
    font-variant-numeric: tabular-nums;
  }

  .run-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 3px 10px;
    font-size: 12px;
    color: var(--green);
    border-bottom: 1px solid var(--border-strong);
  }

  .run-bar.fail {
    color: var(--red);
  }

  .rerun {
    color: var(--text-primary);
  }
</style>
