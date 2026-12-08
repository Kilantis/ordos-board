import { QueryClientProvider } from "@tanstack/react-query";
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { cleanup, configure, render } from "@testing-library/react";
import { onTestFinished, vi } from "vitest";
import { router } from "../router";
import { queryClient } from "../shell/queries";
import { running, start, stop } from "./server";

// Render the real router and API adapters against the fetch fake.
configure({ asyncUtilTimeout: 4000 });

// jsdom needs these dialog methods; browser tests exercise native modal
// behavior. The drawer (parts/drawer.tsx) is built on <dialog>.
if (
  typeof HTMLDialogElement !== "undefined" &&
  HTMLDialogElement.prototype.showModal === undefined
) {
  HTMLDialogElement.prototype.showModal = function opens(
    this: HTMLDialogElement,
  ): void {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function closes(
    this: HTMLDialogElement,
  ): void {
    this.open = false;
    this.dispatchEvent(new Event("close"));
  };
}

export function opened(at: string): typeof router {
  // A test that prepared the board keeps what it set up.
  if (!running()) start();
  onTestFinished(() => {
    stop();
    cleanup();
    vi.unstubAllGlobals();
    queryClient.clear();
    document.title = "";
    document.body.removeAttribute("data-side");
  });
  document.title = "";
  // These browser APIs are unavailable in the test DOM.
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  vi.stubGlobal("scrollTo", () => {});

  const testRouter = createRouter({
    ...router.options,
    history: createMemoryHistory({ initialEntries: [at] }),
  });
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={testRouter} />
    </QueryClientProvider>,
  );
  return testRouter;
}
