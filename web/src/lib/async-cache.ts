// Last successful payload per query, kept for the life of the page.
//
// This is a stale-while-revalidate cache, not a data store: a hit only seeds
// the first paint, and useAsync always refetches on mount and overwrites the
// entry. Mutations therefore do not need a central invalidation registry —
// the owning page calls reload() (which rewrites its entry) and every other
// page freshening on mount covers the rest. Entries are wrapped so a cached
// `undefined` (a query that legitimately resolves to nothing) still counts
// as a hit instead of looking like a miss.
const entries = new Map<string, { value: unknown }>();

export function readAsyncCache<T>(key: string): { hit: true; value: T } | { hit: false } {
  const entry = entries.get(key);
  return entry ? { hit: true, value: entry.value as T } : { hit: false };
}

export function writeAsyncCache<T>(key: string, value: T): void {
  entries.set(key, { value });
}

// Signed-out state must not seed the next sign-in's first paint.
export function clearAsyncCache(): void {
  entries.clear();
}
