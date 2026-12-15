/**
 * State of the Ports tool window: the listening ports of this machine and how to stop the
 * process behind one (its run configuration, its container, or the process itself).
 */
import * as PortsService from "../../../bindings/scarp/internal/ports/service";
import * as RemoteService from "../../../bindings/scarp/internal/remote/service";
import type { Listener, Snapshot } from "../../../bindings/scarp/internal/ports/models";
import { ide } from "../state/ide.svelte";
import { confirmDelete } from "../state/confirm.svelte";

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

class PortsState {
  snapshot = $state<Snapshot | null>(null);
  loading = $state(false);
  /** Pid + port of a stop in progress, so its row can show it. */
  stopping = $state<string | null>(null);
  private inFlight: Promise<void> | null = null;

  /** Reads the listening ports again (one request at a time; callers share it). */
  refresh(): Promise<void> {
    if (this.inFlight) return this.inFlight;
    this.loading = true;
    this.inFlight = (async () => {
      try {
        this.snapshot = await PortsService.List();
      } catch (err) {
        this.snapshot = {
          supported: true,
          error: ide.cleanErr(err),
          listeners: [],
          dockerError: "",
        };
      } finally {
        this.loading = false;
        this.inFlight = null;
      }
    })();
    return this.inFlight;
  }

  /** The run configuration a listener belongs to, when it was started from the Run tool window. */
  runOf(l: Listener) {
    return l.owner.kind === "run" && l.owner.sessionId
      ? ide.runSessionBySessionId(l.owner.sessionId)
      : null;
  }

  /**
   * Stops what holds a port, after asking: a run configuration through its Stop, a container
   * through `docker stop`, anything else with SIGTERM and, when it is still alive after three
   * seconds, an offer to SIGKILL it. With rerunKey, the run configuration starts again once
   * the port is free.
   */
  async stopListener(l: Listener, opts: { rerunKey?: string } = {}): Promise<boolean> {
    if (l.protected) {
      ide.notify(l.protected);
      return false;
    }
    const name = l.process || `pid ${l.pid}`;
    const run = this.runOf(l);
    const label = opts.rerunKey ? "Stop & Rerun" : "Stop";
    const id = `${l.pid}:${l.port}`;
    try {
      if (run) {
        const ok = await confirmDelete({
          title: "Stop Run Configuration",
          message: `Stop the run configuration '${run.name}'? It is listening on port ${l.port}.`,
          items: [run.command],
          confirmLabel: label,
        });
        if (!ok) return false;
        this.stopping = id;
        await ide.stopRunSession(run.key);
      } else if (l.owner.kind === "docker" && l.owner.container) {
        const ok = await confirmDelete({
          title: "Stop Container",
          message: `Stop the Docker container '${l.owner.container}'? It publishes port ${l.port}.`,
          items: [l.owner.container],
          confirmLabel: label,
        });
        if (!ok) return false;
        this.stopping = id;
        await RemoteService.ContainerAction("", l.owner.container, "stop");
      } else {
        const ok = await confirmDelete({
          title: "Stop Process",
          message: `Stop ${name} (pid ${l.pid}), which is listening on port ${l.port}? Scarp sends it SIGTERM.`,
          items: [l.command || name],
          detail: "Unsaved work in that program may be lost.",
          confirmLabel: label,
        });
        if (!ok) return false;
        this.stopping = id;
        await PortsService.KillPortProcess(l.pid, l.port, false);
        if (!(await this.waitForExit(l.pid, 3000))) {
          this.stopping = null;
          const force = await confirmDelete({
            title: "Force Kill",
            message: `${name} (pid ${l.pid}) is still running three seconds after SIGTERM. Kill it with SIGKILL?`,
            items: [l.command || name],
            detail: "The process gets no chance to save or clean up.",
            confirmLabel: "Force Kill",
          });
          if (!force) return false;
          this.stopping = id;
          await PortsService.KillPortProcess(l.pid, l.port, true);
          await this.waitForExit(l.pid, 2000);
        }
      }
    } catch (err) {
      ide.pushNotification({
        type: "error",
        title: `Could not stop ${name}`,
        body: ide.cleanErr(err),
        group: "Ports",
      });
      return false;
    } finally {
      this.stopping = null;
    }
    if (opts.rerunKey) {
      await this.waitForPortFree(l.port, 5000);
      ide.rerunSession(opts.rerunKey);
    }
    void this.refresh();
    return true;
  }

  private async waitForExit(pid: number, ms: number): Promise<boolean> {
    const until = Date.now() + ms;
    while (Date.now() < until) {
      if (!(await PortsService.ProcessAlive(pid))) return true;
      await sleep(200);
    }
    return !(await PortsService.ProcessAlive(pid));
  }

  private async waitForPortFree(port: number, ms: number) {
    const until = Date.now() + ms;
    while (Date.now() < until) {
      if (!(await PortsService.ListenerOnPort(port))) return;
      await sleep(250);
    }
  }
}

export const ports = new PortsState();
