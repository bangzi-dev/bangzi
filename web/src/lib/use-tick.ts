import { useCallback, useEffect, useState } from "react";

// A manual + interval tick; time-window queries depend on it so they refetch on a schedule, not on every render.
export function useTick(intervalMs: number): [number, () => void] {
  const [tick, setTick] = useState(0);
  const bump = useCallback(() => setTick((value) => value + 1), []);

  useEffect(() => {
    const timer = window.setInterval(bump, intervalMs);
    return () => window.clearInterval(timer);
  }, [bump, intervalMs]);

  return [tick, bump];
}
