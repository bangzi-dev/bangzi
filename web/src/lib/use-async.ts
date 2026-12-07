import { useCallback, useEffect, useState } from "react";

type AsyncState<T> = {
  data: T | undefined;
  error: unknown;
  loading: boolean;
  reloading: boolean;
  reload: () => void;
};

// Polling keeps the previous payload visible so a refresh never blanks the page.
export function useAsync<T>(load: () => Promise<T>, deps: readonly unknown[], options: { pollMs?: number } = {}): AsyncState<T> {
  const { pollMs } = options;
  const [data, setData] = useState<T | undefined>(undefined);
  const [error, setError] = useState<unknown>(undefined);
  const [loading, setLoading] = useState(true);
  const [reloading, setReloading] = useState(false);
  const [tick, setTick] = useState(0);
  const reload = useCallback(() => {
    setReloading(true);
    setTick((value) => value + 1);
  }, []);

  useEffect(() => {
    let cancelled = false;
    let running = false;
    const run = async () => {
      if (running) return;
      running = true;
      try {
        const result = await load();
        if (!cancelled) {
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
  }, [...deps, tick, pollMs]);

  return { data, error, loading, reloading, reload };
}
