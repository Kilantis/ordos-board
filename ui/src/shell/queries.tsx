import { ApiFailure } from "../api/http";
import type { ApiResult, Session } from "../api/api";
import { session } from "../api/api";
import {
  QueryClient,
  replaceEqualDeep,
  useQuery,
} from "@tanstack/react-query";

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
  enabled = true,
) {
  return useQuery({
    queryKey,
    enabled,
    structuralSharing: (previous, next) => {
      const result = next as ApiResult<T>;
      // Only a refusal ends the session. Any other failure keeps the page and
      // what is being typed on it.
      if (
        queryKey[0] === "session" &&
        !result.ok &&
        result.error.code !== "FORBIDDEN" &&
        (previous as ApiResult<T> | undefined)?.ok
      )
        return previous;
      return replaceEqualDeep(previous, next);
    },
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

export function useStorageKey() {
  const account = useSession()?.account;
  return (name: string) => JSON.stringify(["ordos-board", account, name]);
}
