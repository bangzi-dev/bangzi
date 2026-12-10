import { useCallback, useEffect, useState } from "react";
import { readAsyncCache, writeAsyncCache } from "./async-cache";

type AsyncState<T> = {
  data: T | undefined;
  error: unknown;
  loading: boolean;
  reloading: boolean;
  reload: () => void;
};

type AsyncOptions = {
  pollMs?: number;
  // Stable identity of the query, including every input that changes the
  // result (ids, selected plugin, ...). When given, the last successful
  // payload seeds the first paint on remount and the fetch behind it
  // revalidates — navigating back to a visited page shows its previous
  // content immediately instead of a skeleton. Leave unset for queries
  // whose key would change on every poll (e.g. a sliding time window).
  cacheKey?: string;
};

// Polling keeps the previous payload visible so a refresh never blanks the page.
export function useAsync<T>(load: () => Promise<T>, deps: readonly unknown[], options: AsyncOptions = {}): AsyncState<T> {
  const { pollMs, cacheKey } = options;
  const seed = cacheKey ? readAsyncCache<T>(cacheKey) : { hit: false as const };
  const [data, setData] = useState<T | undefined>(() => (seed.hit ? seed.value : undefined));
  const [error, setError] = useState<unknown>(undefined);
  const [loading, setLoading] = useState(() => !seed.hit);
  const [reloading, setReloading] = useState(false);
  const [tick, setTick] = useState(0);
  const reload = useCallback(() => {
    setReloading(true);
    setTick((value) => value + 1);
  }, []);

  // A new key is a new query: swap in its cached payload (if any) instead of
  // briefly showing the previous query's data under the new identity.
  const [activeKey, setActiveKey] = useState(cacheKey);
  if (activeKey !== cacheKey) {
    setActiveKey(cacheKey);
    setData(seed.hit ? seed.value : undefined);
    setError(undefined);
    setLoading(!seed.hit);
    setReloading(false);
  }

  useEffect(() => {
    let cancelled = false;
    let running = false;
    const run = async () => {
      if (running) return;
      running = true;
      try {
        const result = await load();
        if (!cancelled) {
          if (cacheKey) writeAsyncCache(cacheKey, result);
          setData(result);
          setError(undefined);
        }
      } catch (cause) {
        if (!cancelled) setError(cause);
      } finally {
        running = false;
        if (!cancelled) {
          setLoading(false);
          setReloading(false);
        }
      }
    };
    void run();
    const timer = pollMs ? window.setInterval(() => void run(), pollMs) : undefined;
    return () => {
      cancelled = true;
      if (timer !== undefined) window.clearInterval(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick, pollMs, cacheKey]);

  return { data, error, loading, reloading, reload };
}
