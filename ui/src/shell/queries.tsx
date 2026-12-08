import { ApiFailure } from "../api/http";
import type { ApiResult, Session } from "../api/api";
import { may, session } from "../api/api";
import { QueryClient, useQuery } from "@tanstack/react-query";

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      retry: false,
      refetchOnWindowFocus: true,
      refetchInterval: 10_000,
    },
  },
});

export function useApiQuery<T>(
  queryKey: readonly unknown[],
  queryFn: () => Promise<ApiResult<T>>,
) {
  return useQuery({
    queryKey,
    queryFn: async (): Promise<ApiResult<T>> => {
      try {
        return await queryFn();
      } catch (error) {
        // Keep API failures distinct from unexpected adapter errors.
        return {
          ok: false,
          error:
            error instanceof ApiFailure
              ? error.error
              : {
                  code: "INTERNAL",
                  message: "Unexpected response handling error",
                },
        };
      }
    },
  });
}

/** Share the current session and its permissions across pages. */
export function useSession(): Session | undefined {
  const answer = useApiQuery(["session"], session);
  return answer.data?.ok ? answer.data.value : undefined;
}

/** Whether the caller holds a permission, while the session is still loading. */
export function useMay(permission: string): boolean {
  return may(useSession(), permission);
}
