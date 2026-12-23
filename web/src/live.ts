// Live updates from /api/v1/stream (Server-Sent Events). The server only
// sends events of tenants the user may see.
import { useEffect, useRef, useSyncExternalStore } from "react";

export type LiveEvent = { type: "device" | "alert"; tenant_id: number; data: Record<string, unknown> };
type Listener = (e: LiveEvent) => void;

const listeners = new Set<Listener>();
/** "reconnecting" turns into "down" when the stream stays closed for DOWN_AFTER_MS. */
export type LiveStatus = "live" | "reconnecting" | "down";
const DOWN_AFTER_MS = 30_000;
const RETRY_MS = 5_000;

const stateListeners = new Set<() => void>();
let source: EventSource | null = null;
let status: LiveStatus = "down";
let downTimer: number | undefined;
let retryTimer: number | undefined;

function setStatus(v: LiveStatus) {
  status = v;
  stateListeners.forEach((f) => f());
}

function lost() {
  if (status !== "down") setStatus("reconnecting");
  downTimer ??= window.setTimeout(() => setStatus("down"), DOWN_AFTER_MS);
}

function found() {
  window.clearTimeout(downTimer);
  downTimer = undefined;
  setStatus("live");
}

export function startLive() {
  if (source) return;
  setStatus("reconnecting");
  lost();
  connect();
}

function connect() {
  source = new EventSource("/api/v1/stream");
  source.onopen = found;
  source.onerror = () => {
    lost();
    // The browser gives up on a refused stream (a proxy answering 502 while
    // the server restarts), so open a new one.
    if (source?.readyState === EventSource.CLOSED) {
      window.clearTimeout(retryTimer);
      retryTimer = window.setTimeout(connect, RETRY_MS);
    }
  };
  const handle = (ev: MessageEvent) => {
    try {
      const e = JSON.parse(ev.data) as LiveEvent;
      listeners.forEach((f) => f(e));
    } catch {
      /* ignore malformed frames */
    }
  };
  source.addEventListener("device", handle as EventListener);
  source.addEventListener("alert", handle as EventListener);
}

export function stopLive() {
  source?.close();
  source = null;
  window.clearTimeout(retryTimer);
  window.clearTimeout(downTimer);
  downTimer = undefined;
  setStatus("down");
}

/**
 * debounced is useLive's listener. Events of other types, and those that
 * match refuses, are dropped before the debounce, so they never replace a
 * pending one.
 */
export function debounced(types: string[], fn: Listener, debounceMs: number, match?: (e: LiveEvent) => boolean) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  return {
    listener: (e: LiveEvent) => {
      if (!types.includes(e.type) || (match && !match(e))) return;
      clearTimeout(timer);
      timer = setTimeout(() => fn(e), debounceMs);
    },
    cancel: () => clearTimeout(timer),
  };
}

/** useLive calls fn (debounced) whenever a live event of the given types arrives that match accepts. */
export function useLive(types: LiveEvent["type"][], fn: (e: LiveEvent) => void, debounceMs = 800, match?: (e: LiveEvent) => boolean) {
  const ref = useRef(fn);
  ref.current = fn;
  const wanted = useRef(match);
  wanted.current = match;
  const key = types.join(",");
  useEffect(() => {
    const d = debounced(key.split(","), (e) => ref.current(e), debounceMs, (e) => wanted.current?.(e) ?? true);
    listeners.add(d.listener);
    return () => {
      listeners.delete(d.listener);
      d.cancel();
    };
  }, [key, debounceMs]);
}

function subscribeStatus(changed: () => void) {
  stateListeners.add(changed);
  return () => {
    stateListeners.delete(changed);
  };
}

export function useLiveStatus(): LiveStatus {
  return useSyncExternalStore(subscribeStatus, () => status);
}

export function useLiveState(): boolean {
  return useLiveStatus() === "live";
}
