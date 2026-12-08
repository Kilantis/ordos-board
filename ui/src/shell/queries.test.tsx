import { ApiFailure } from "../api/http";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { expect, test } from "vitest";
import { useApiQuery } from "./queries";

test.each([
  {
    error: new Error("private adapter diagnostic"),
    expected: {
      code: "INTERNAL",
      message: "Unexpected response handling error",
    },
  },
  {
    error: new ApiFailure({
      code: "UNREACHABLE",
      message: "The board could not be reached.",
    }),
    expected: {
      code: "UNREACHABLE",
      message: "The board could not be reached.",
      args: {},
    },
  },
])(
  "a rejected request preserves the error category: $expected.code",
  async ({ error, expected }) => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    try {
      const { result } = renderHook(
        () =>
          useApiQuery(["failed"], async () => {
            throw error;
          }),
        {
          wrapper: ({ children }: { children: ReactNode }) => (
            <QueryClientProvider client={client}>
              {children}
            </QueryClientProvider>
          ),
        },
      );
      await waitFor(() =>
        expect(result.current.data).toEqual({
          ok: false,
          error: expected,
        }),
      );
      expect(result.current.isFetching).toBe(false);
    } finally {
      cleanup();
      client.clear();
    }
  },
);
