import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "./api";

export type Async<T> = {
  data: T | undefined;
  error: ApiError | null;
  loading: boolean;
  reload: () => void;
  setData: (v: T) => void;
};

/** useAsync runs fn whenever key changes and on reload(); stale responses are dropped. */
export function useAsync<T>(fn: () => Promise<T>, key: unknown[]): Async<T> {
  const [data, setData] = useState<T>();
  const [error, setError] = useState<ApiError | null>(null);
  const [loading, setLoading] = useState(true);
  const [tick, setTick] = useState(0);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const seq = useRef(0);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const k = JSON.stringify(key);
  useEffect(() => {
    const my = ++seq.current;
    setLoading(true);
    fnRef
      .current()
      .then((v) => {
        if (my !== seq.current) return;
        setData(v);
        setError(null);
      })
      .catch((e: unknown) => {
        if (my !== seq.current) return;
        setError(e instanceof ApiError ? e : new ApiError(0, String(e)));
      })
      .finally(() => {
        if (my === seq.current) setLoading(false);
      });
  }, [k, tick]);
  const reload = useCallback(() => setTick((t) => t + 1), []);
  return { data, error, loading, reload, setData };
}

/** useInterval calls fn every ms while the tab is visible. */
export function useInterval(fn: () => void, ms: number) {
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => {
    const id = window.setInterval(() => {
      if (document.visibilityState === "visible") ref.current();
    }, ms);
    return () => window.clearInterval(id);
  }, [ms]);
}
