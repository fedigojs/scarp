<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { Terminal } from "@xterm/xterm";
  import { FitAddon } from "@xterm/addon-fit";
  import "@xterm/xterm/css/xterm.css";
  import * as TerminalService from "../../../bindings/scarp/internal/terminal/service";
  import type { DataEvent, ExitEvent } from "../../../bindings/scarp/internal/terminal/models";
  import { ide } from "../state/ide.svelte";

  interface Props {
    cwd: string;
    active: boolean;
    focused?: boolean;
    program?: "ssh" | "docker";
    args?: string[];
    onFocus?: () => void;
  }

  let { cwd, active, focused = active, program, args, onFocus }: Props = $props();

  let hostEl: HTMLDivElement | undefined = $state();
  let sessionId = $state<string | null>(null);
  let term: Terminal | null = null;
  let fitAddon: FitAddon | null = null;
  let resizeObserver: ResizeObserver | null = null;
  let unsubs: Array<() => void> = [];

  export function clear() {
    term?.clear();
  }

  export function focus() {
    fitAddon?.fit();
    term?.focus();
  }

  export async function restart(nextCwd?: string) {
    if (sessionId) {
      await TerminalService.CloseSession(sessionId);
      sessionId = null;
    }
    if (!term || !fitAddon) return;
    term.reset();
    fitAddon.fit();
    const targetCwd = nextCwd || cwd || ide.workspace?.root || ide.defaultFolder || "";
    try {
      const info = program
        ? await TerminalService.CreateCommandSession(
            targetCwd,
            program,
            args ?? [],
            term.cols || 100,
            term.rows || 20
          )
        : await TerminalService.CreateSession(
            targetCwd,
            term.cols || 100,
            term.rows || 20
          );
      if (info) {
        sessionId = info.id;
      }
      term.focus();
    } catch (err) {
      term.writeln(`\r\n\x1b[31mFailed to start terminal: ${String(err)}\x1b[0m`);
    }
  }

  $effect(() => {
    const fs = ide.settings.terminalFontSize || 12;
    if (term && term.options.fontSize !== fs) {
      term.options.fontSize = fs;
      fitAddon?.fit();
    }
  });

  $effect(() => {
    if (active && fitAddon && term) {
      const shouldFocus = focused;
      requestAnimationFrame(() => {
        fitAddon?.fit();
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
      fontFamily: "JetBrains Mono, SF Mono, Menlo, monospace",
      fontSize: ide.settings.terminalFontSize || 12,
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
      if (!active || !fitAddon || !term) return;
      fitAddon.fit();
      if (sessionId) {
        void TerminalService.Resize(sessionId, term.cols, term.rows);
      }
    });
    resizeObserver.observe(hostEl);

    void restart(cwd);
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

<div
  class="term-host"
  class:hidden={!active}
  role="presentation"
  onmousedown={() => onFocus?.()}
  bind:this={hostEl}
></div>

<style>
  .term-host {
    flex: 1;
    min-height: 0;
    width: 100%;
    height: 100%;
    padding: 6px 8px;
    overflow: hidden;
    user-select: text;
  }

  .term-host.hidden {
    display: none;
  }

  .term-host :global(.xterm) {
    height: 100%;
  }
</style>
