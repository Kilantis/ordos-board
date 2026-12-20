import { afterEach, expect, test, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { operationPermissions } from "../api/operations";
import { pageAllowed, useAllowed } from "./permissions";

afterEach(() => vi.unstubAllGlobals());

function signedIn(permissions: string[]) {
  vi.stubGlobal(
    "fetch",
    vi.fn(() =>
      Promise.resolve(
        Response.json({
          account: { id: "ana", name: "Ana", roles: [], kind: "user" },
          expires: "2030-01-01T00:00:00Z",
          csrf: "token",
          permissions,
        }),
      ),
    ),
  );
}

function wrapper({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      {children}
    </QueryClientProvider>
  );
}

test("operations are allowed from the permissions the contract declares for them", async () => {
  signedIn(["intents.list"]);
  const { result } = renderHook(() => useAllowed(), { wrapper });
  expect(result.current("list-intents")).toBeUndefined();
  await waitFor(() => expect(result.current("list-intents")).toBe(true));
  expect(operationPermissions["list-intents"]).toBe("intents.list");
  expect(result.current("create-intent")).toBe(false);
  expect(result.current("list-intents", "create-intent")).toBe(false);
  expect(operationPermissions["me"]).toBeNull();
  expect(result.current("me")).toBe(true);
});

test("a page access is one operation, one of several, or chosen by its search", async () => {
  signedIn(["topics.list"]);
  const { result } = renderHook(() => useAllowed(), { wrapper });
  const either = { anyOf: ["list-intents", "list-topics"] } as const;
  const bySection = (search: Record<string, unknown>) =>
    search.section === "topics"
      ? ("list-topics" as const)
      : ("list-intents" as const);
  expect(pageAllowed(result.current, { anyOf: [...either.anyOf] }, {})).toBe(
    undefined,
  );
  await waitFor(() =>
    expect(pageAllowed(result.current, { anyOf: [...either.anyOf] }, {})).toBe(
      true,
    ),
  );
  expect(pageAllowed(result.current, "list-intents", {})).toBe(false);
  expect(pageAllowed(result.current, bySection, { section: "topics" })).toBe(
    true,
  );
  expect(pageAllowed(result.current, bySection, {})).toBe(false);
  expect(pageAllowed(result.current, undefined, {})).toBe(true);
});
