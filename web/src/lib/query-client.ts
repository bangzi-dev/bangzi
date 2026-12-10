import { QueryClient } from "@tanstack/react-query";

// Global query defaults. Decisions worth remembering:
// - staleTime 0 + refetchOnMount: revisiting a page paints cached data and
//   revalidates behind it (the previous hand-rolled cache behaved the same).
// - refetchOnWindowFocus off: lists that matter poll explicitly, and the
//   settings/status-page forms must not be reset by a focus refetch while
//   the operator is editing (see docs/tanstack-query-migration-plan.md §7).
// - retry off: preserves "fail fast into the error block with a manual
//   retry" UX; the market endpoint already retries server-side across
//   registries, so client retries would only multiply its latency.
export function createQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 0,
        gcTime: 5 * 60_000,
        refetchOnWindowFocus: false,
        refetchOnMount: true,
        retry: false,
      },
    },
  });
}

// The slice of QueryClient the invalidation helpers in lib/queries/*
// need. Structural so tests can pass a recording fake instead of a real
// client, and so domain modules never depend on a concrete instance.
export type QueryClientLike = Pick<QueryClient, "invalidateQueries" | "setQueryData">;
