// Live updates from /api/v1/stream (Server-Sent Events). The server only
// sends events of tenants the user may see.
import { useEffect, useRef, useState } from "react";

export type LiveEvent = { type: "device" | "alert"; tenant_id: number; data: Record<string, unknown> };
type Listener = (e: LiveEvent) => void;

const listeners = new Set<Listener>();
const stateListeners = new Set<(on: boolean) => void>();
let source: EventSource | null = null;
let connected = false;

function setConnected(v: boolean) {
  connected = v;
  stateListeners.forEach((f) => f(v));
}

export function startLive() {
  if (source) return;
  source = new EventSource("/api/v1/stream");
  source.onopen = () => setConnected(true);
  source.onerror = () => setConnected(false);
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
  setConnected(false);
}

/** useLive calls fn (debounced) whenever a live event of the given types arrives. */
export function useLive(types: LiveEvent["type"][], fn: (e: LiveEvent) => void, debounceMs = 800) {
  const ref = useRef(fn);
  ref.current = fn;
  const key = types.join(",");
  useEffect(() => {
    let timer: number | undefined;
    let last: LiveEvent | null = null;
    const l: Listener = (e) => {
      if (!key.split(",").includes(e.type)) return;
      last = e;
      window.clearTimeout(timer);
      timer = window.setTimeout(() => last && ref.current(last), debounceMs);
    };
    listeners.add(l);
    return () => {
      listeners.delete(l);
      window.clearTimeout(timer);
    };
  }, [key, debounceMs]);
}

export function useLiveState(): boolean {
  const [on, setOn] = useState(connected);
  useEffect(() => {
    stateListeners.add(setOn);
    setOn(connected); // the stream may have opened between render and this effect
    return () => {
      stateListeners.delete(setOn);
    };
  }, []);
  return on;
}
