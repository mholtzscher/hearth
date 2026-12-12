import { QueryClient } from "@tanstack/react-query";
import type { QueryKey } from "@tanstack/react-query";

// Invalidation alone can reuse a still-pending first read with no cached data.
export const refreshAfterEdit = async (
  client: QueryClient,
  queryKey: QueryKey
) => {
  await client.cancelQueries({ queryKey });
  await client.invalidateQueries({ queryKey });
};

export const createHearthQueryClient = (): QueryClient =>
  new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        retryOnMount: false,
        staleTime: 0,
        gcTime: 0,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
        refetchIntervalInBackground: true,
        networkMode: "always",
      },
      mutations: { retry: false, networkMode: "always" },
    },
  });
