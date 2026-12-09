<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { Terminal } from "@xterm/xterm";
  import { FitAddon } from "@xterm/addon-fit";
  import "@xterm/xterm/css/xterm.css";
  import * as TerminalService from "../../../bindings/scarp/internal/terminal/service";
  import type { DataEvent, ExitEvent } from "../../../bindings/scarp/internal/terminal/models";
  import { ide } from "../state/ide.svelte";

  let hostEl: HTMLDivElement | undefined = $state();
  let sessionId = $state<string | null>(null);
  let sessionCwd = $state<string>("");
  let term: Terminal | null = null;
  let fitAddon: FitAddon | null = null;
  let resizeObserver: ResizeObserver | null = null;
  let unsubs: Array<() => void> = [];

  async function startSession(cwd?: string) {
    if (sessionId) {
      await TerminalService.CloseSession(sessionId);
      sessionId = null;
    }
    if (!term || !fitAddon) return;

    term.reset();
    fitAddon.fit();
    const targetCwd = cwd || ide.workspace?.root || ide.defaultFolder || "";
    try {
      const info = await TerminalService.CreateSession(
        targetCwd,
        term.cols || 100,
        term.rows || 20
      );
      if (info) {
        sessionId = info.id;
        sessionCwd = info.cwd;
      }
      term.focus();
    } catch (err) {
      term.writeln(`\r\n\x1b[31mFailed to start terminal: ${String(err)}\x1b[0m`);
    }
  }

  onMount(() => {
    if (!hostEl) return;

    term = new Terminal({
      cursorBlink: true,
      fontFamily: "JetBrains Mono, SF Mono, Menlo, monospace",
      fontSize: 12.5,
      lineHeight: 1.35,
      theme: {
        background: "#0e1013",
        foreground: "#d8dde8",
        cursor: "#4e8ef7",
        selectionBackground: "rgba(78, 142, 247, 0.3)",
        black: "#1b1f27",
        red: "#de5d68",
        green: "#4fb878",
        yellow: "#d8ad5e",
        blue: "#4e8ef7",
        magenta: "#a77ef2",
        cyan: "#5cb9c9",
        white: "#d8dde8",
        brightBlack: "#5c6578",
        brightRed: "#eb7882",
        brightGreen: "#6cd192",
        brightYellow: "#e6c077",
        brightBlue: "#72a8fa",
        brightMagenta: "#be9cf7",
        brightCyan: "#7ad1df",
        brightWhite: "#ffffff",
      },
    });

    fitAddon = new FitAddon();
    term.loadAddon(fitAddon);
    term.open(hostEl);
    fitAddon.fit();

    term.onData((data) => {
      if (sessionId) {
        void TerminalService.Write(sessionId, data);
      }
    });

    unsubs.push(
      Events.On("terminal:data", (ev: { data?: DataEvent }) => {
        if (ev?.data && ev.data.sessionId === sessionId) {
          term?.write(ev.data.data);
        }
      })
    );

    unsubs.push(
      Events.On("terminal:exit", (ev: { data?: ExitEvent }) => {
        if (ev?.data && ev.data.sessionId === sessionId) {
          sessionId = null;
          term?.writeln("\r\n\x1b[90m[shell exited — click Restart to open a new session]\x1b[0m");
        }
      })
    );

    resizeObserver = new ResizeObserver(() => {
      if (!fitAddon || !term) return;
      fitAddon.fit();
      if (sessionId) {
        void TerminalService.Resize(sessionId, term.cols, term.rows);
      }
    });
    resizeObserver.observe(hostEl);

    void startSession();
  });

  onDestroy(() => {
    for (const off of unsubs) off();
    resizeObserver?.disconnect();
    if (sessionId) {
      void TerminalService.CloseSession(sessionId);
    }
    term?.dispose();
  });
</script>

<div class="term-shell">
  <div class="term-bar">
    <span class="cwd" title={sessionCwd}>{sessionCwd || "shell"}</span>
    <div class="acts">
      <button type="button" class="tbtn" onclick={() => term?.clear()}>Clear</button>
      <button type="button" class="tbtn" onclick={() => void startSession(ide.workspace?.root)}>
        Restart in {ide.workspace?.name || "cwd"}
      </button>
    </div>
  </div>
  <div class="term-host" bind:this={hostEl}></div>
</div>

<style>
  .term-shell {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: #0e1013;
    overflow: hidden;
  }

  .term-bar {
    height: 24px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .cwd {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .acts {
    display: flex;
    gap: 5px;
  }

  .tbtn {
    height: 18px;
    padding: 0 6px;
    border-radius: 2px;
    font-size: 10.5px;
    color: var(--text-secondary);
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
  }

  .tbtn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .term-host {
    flex: 1;
    min-height: 0;
    padding: 6px 8px;
    overflow: hidden;
    user-select: text;
  }

  .term-host :global(.xterm) {
    height: 100%;
  }
</style>
