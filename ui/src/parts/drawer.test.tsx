import { useRef, useState } from "react";
import type { ReactElement } from "react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeAll, beforeEach, expect, test, vi } from "vitest";
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
  useRouter,
} from "@tanstack/react-router";
import { Drawer } from "./drawer";

// jsdom does not implement <dialog>'s modal methods.
beforeAll(() => {
  if (HTMLDialogElement.prototype.showModal !== undefined) return;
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
});

beforeEach(() => {
  vi.stubGlobal("scrollTo", () => {});
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function Harness({
  busy = false,
  dirty = false,
  selectField = false,
}: {
  busy?: boolean;
  dirty?: boolean;
  selectField?: boolean;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const router = useRouter();
  return (
    <div>
      <a
        href="/elsewhere"
        onClick={(event) => {
          event.preventDefault();
          void router.navigate({ to: "/elsewhere" as never });
        }}
      >
        Elsewhere
      </a>
      <button
        onClick={(event) => {
          event.currentTarget.focus();
          setOpen(true);
        }}
      >
        Add a user
      </button>
      {open && (
        <Drawer
          frame={frame}
          title="Add a user"
          busy={busy}
          dirty={dirty}
          onClose={() => setOpen(false)}
        >
          {selectField ? (
            <label>
              Role
              <select aria-label="New user role">
                <option>Reader</option>
              </select>
            </label>
          ) : (
            <label>
              Login
              <input aria-label="New user login" />
            </label>
          )}
        </Drawer>
      )}
    </div>
  );
}

/** Render inside a router: `Drawer` blocks navigation via `useBlocker`. */
async function renderInRouter(element: ReactElement) {
  const root = createRootRoute({ component: () => element });
  const elsewhere = createRoute({
    getParentRoute: () => root,
    path: "/elsewhere",
    component: () => <p>Elsewhere</p>,
  });
  const router = createRouter({
    routeTree: root.addChildren([elsewhere]),
    history: createMemoryHistory({ initialEntries: ["/"] }),
  });
  render(<RouterProvider router={router} />);
  await screen.findByRole("button", { name: "Add a user" });
  return router;
}

test("names the drawer, focuses the first field, and returns focus on close", async () => {
  await renderInRouter(<Harness />);
  const opener = screen.getByRole("button", { name: "Add a user" });
  fireEvent.click(opener);
  expect(
    await screen.findByRole("dialog", { name: "Add a user" }),
  ).toBeDefined();
  expect(document.activeElement).toBe(screen.getByLabelText("New user login"));
  fireEvent(
    screen.getByRole("dialog"),
    new Event("cancel", { cancelable: true }),
  );
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(document.activeElement).toBe(opener);
});

test("a select-only form still receives initial focus", async () => {
  await renderInRouter(<Harness selectField />);
  fireEvent.click(screen.getByRole("button", { name: "Add a user" }));
  await screen.findByRole("dialog", { name: "Add a user" });
  expect(document.activeElement).toBe(
    screen.getByRole("combobox", { name: "New user role" }),
  );
});

test("Escape is refused while a save is in flight", async () => {
  await renderInRouter(<Harness busy />);
  fireEvent.click(screen.getByRole("button", { name: "Add a user" }));
  const dialog = screen.getByRole("dialog", { name: "Add a user" });
  fireEvent(dialog, new Event("cancel", { cancelable: true }));
  expect(screen.getByRole("dialog"), "still open while busy").toBeDefined();
});

test("Escape and the close button confirm before discarding unsaved edits", async () => {
  const confirmSpy = vi.spyOn(window, "confirm");
  await renderInRouter(<Harness dirty />);
  fireEvent.click(screen.getByRole("button", { name: "Add a user" }));
  const dialog = screen.getByRole("dialog", { name: "Add a user" });

  confirmSpy.mockReturnValueOnce(false);
  fireEvent(dialog, new Event("cancel", { cancelable: true }));
  expect(
    screen.getByRole("dialog"),
    "refusing the confirmation keeps it open",
  ).toBeDefined();

  confirmSpy.mockReturnValueOnce(true);
  fireEvent.click(screen.getByRole("button", { name: "Close" }));
  expect(
    screen.queryByRole("dialog"),
    "accepting the confirmation closes it",
  ).toBeNull();
  confirmSpy.mockRestore();
});

test("navigating away with unsaved edits is confirmed, same as Escape", async () => {
  const confirmSpy = vi.spyOn(window, "confirm");
  await renderInRouter(<Harness dirty />);
  fireEvent.click(screen.getByRole("button", { name: "Add a user" }));
  await screen.findByRole("dialog", { name: "Add a user" });

  confirmSpy.mockReturnValueOnce(false);
  fireEvent.click(screen.getByRole("link", { name: "Elsewhere" }));
  expect(
    await screen.findByRole("dialog"),
    "a refused confirmation keeps the drawer's page",
  ).toBeDefined();

  confirmSpy.mockReturnValueOnce(true);
  fireEvent.click(screen.getByRole("link", { name: "Elsewhere" }));
  await screen.findByText("Elsewhere");
  confirmSpy.mockRestore();
});
