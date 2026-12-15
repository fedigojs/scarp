import type { Listener } from "../../../bindings/scarp/internal/ports/models";

export interface PortFilter {
  /** Free text: port, process, pid, command, address or owner. */
  query: string;
  /** Hide other users' processes and OS daemons (AirPlay, Handoff, ...). */
  hideSystem: boolean;
}

/**
 * The rows to show. A query that is a port number shows that port even when it belongs to a
 * system process: someone looking for "who holds 5000" wants the answer (AirPlay on macOS).
 */
export function filterListeners(list: Listener[], f: PortFilter): Listener[] {
  const q = f.query.trim().toLowerCase();
  const exactPort = /^:?\d{1,5}$/.test(q) ? Number(q.replace(":", "")) : 0;
  return list.filter((l) => {
    if (exactPort) return l.port === exactPort;
    if (f.hideSystem && l.system) return false;
    if (!q) return true;
    return [
      String(l.port),
      String(l.pid),
      l.process,
      l.command,
      l.user,
      l.owner.label,
      ...(l.addresses ?? []),
    ].some((v) => v.toLowerCase().includes(q));
  });
}

/** "All interfaces", or the addresses the port is bound to ("127.0.0.1, ::1"). */
export function formatAddresses(addrs: string[] | null): string {
  const list = addrs ?? [];
  if (list.includes("0.0.0.0") || list.includes("::")) return "All interfaces";
  return list.join(", ") || "—";
}

/** The URL to open for a listener (localhost reaches both loopback families). */
export function listenerUrl(l: Listener): string {
  return `http://localhost:${l.port}`;
}
