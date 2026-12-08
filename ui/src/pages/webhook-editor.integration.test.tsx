import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { fireEvent, screen, within } from "@testing-library/react";
import { opened } from "../testing/render";
import { start, stop, respondOnce } from "../testing/server";
import { read } from "../api/http";
import { webhooks } from "../api/configuration";

async function openFirstWebhook() {
  const nav = await screen.findByRole("navigation", {
    name: "Configured webhooks",
  });
  fireEvent.click(within(nav).getAllByRole("button")[0]);
}

beforeEach(() => start());
afterEach(() => {
  stop();
  vi.restoreAllMocks();
});

test("invalid JSON blocks saving a webhook", async () => {
  opened("/webhooks");
  await openFirstWebhook();
  fireEvent.change(await screen.findByRole("textbox", { name: "JSON body" }), {
    target: { value: "{" },
  });
  expect(
    (screen.getByRole("button", { name: "Save webhook" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
});

test("invalid YAML blocks saving a webhook", async () => {
  opened("/webhooks");
  await openFirstWebhook();
  fireEvent.click(await screen.findByRole("button", { name: "YAML" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Webhook YAML" }), {
    target: { value: "name: [broken" },
  });
  expect(
    (screen.getByRole("button", { name: "Save webhook" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
});

test("an edited webhook must be saved before testing", async () => {
  opened("/webhooks");
  await openFirstWebhook();
  fireEvent.click(await screen.findByText("Test request"));
  const testButton = screen.getByRole("button", {
    name: "Test webhook",
  }) as HTMLButtonElement;
  expect(testButton.disabled).toBe(false);
  fireEvent.change(screen.getByRole("textbox", { name: "Endpoint" }), {
    target: { value: "https://ordos.example.net/changed" },
  });
  expect(testButton.disabled).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Save webhook" }));
  await screen.findByText("Webhook saved.");
  expect(testButton.disabled).toBe(false);
});

test("resetting invalid webhook YAML preserves other fields", async () => {
  opened("/webhooks");
  await openFirstWebhook();
  const name = (await screen.findByRole("textbox", {
    name: "Webhook name",
  })) as HTMLInputElement;
  fireEvent.change(name, { target: { value: "Renamed webhook" } });
  fireEvent.click(screen.getByRole("button", { name: "YAML" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Webhook YAML" }), {
    target: { value: "name: [broken" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Reset YAML" }));
  fireEvent.click(screen.getByRole("button", { name: "Standard" }));
  expect(
    (screen.getByRole("textbox", { name: "Webhook name" }) as HTMLInputElement)
      .value,
  ).toBe("Renamed webhook");
});

test("canceling webhook removal keeps its draft edits", async () => {
  opened("/webhooks");
  await openFirstWebhook();
  const endpoint = (await screen.findByRole("textbox", {
    name: "Endpoint",
  })) as HTMLInputElement;
  fireEvent.change(endpoint, {
    target: { value: "https://ordos.example.net/changed" },
  });
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  fireEvent.click(screen.getByRole("button", { name: "Remove webhook" }));
  expect(confirm).toHaveBeenCalledOnce();
  expect(endpoint.value).toBe("https://ordos.example.net/changed");
});

test("webhook editor offers events returned by the server", async () => {
  const settings = await read<{ triggers: string[] }>("/settings");
  settings.triggers.push("topic.archived", "intent.updated");
  respondOnce("GET", "/settings", 200, settings);
  opened("/webhooks");
  await openFirstWebhook();
  const select = (await screen.findByRole("combobox", {
    name: "Trigger",
  })) as HTMLInputElement;
  expect(
    Array.from(select.list!.options).map((option) => option.value),
  ).toContain("topic.archived");
  fireEvent.change(select, { target: { value: "intent.updated" } });
  fireEvent.click(screen.getByRole("button", { name: "Save webhook" }));
  await screen.findByText("Webhook saved.");
  const saved = await webhooks();
  expect(saved.some((call) => call.trigger === "intent.updated")).toBe(true);
});

test("a new webhook is created only once saved", async () => {
  opened("/webhooks");
  const before = (await webhooks()).length;
  fireEvent.click(await screen.findByRole("button", { name: "Add webhook" }));
  await screen.findByRole("textbox", { name: "Webhook name" });
  expect((await webhooks()).length).toBe(before);
  fireEvent.change(screen.getByRole("textbox", { name: "Endpoint" }), {
    target: { value: "http://127.0.0.1:8080/api/v1/hooks/ordos-board" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Create webhook" }));
  await screen.findByText("Webhook created.");
  expect((await webhooks()).length).toBe(before + 1);
});

test("Back confirms before discarding a webhook draft", async () => {
  opened("/webhooks");
  await openFirstWebhook();
  fireEvent.change(screen.getByRole("textbox", { name: "Webhook name" }), { target: { value: "Keep draft" } });
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  fireEvent.click(screen.getByRole("button", { name: "Back to webhooks" }));
  expect(confirm).toHaveBeenCalledOnce();
  expect((screen.getByRole("textbox", { name: "Webhook name" }) as HTMLInputElement).value).toBe("Keep draft");
  confirm.mockReturnValue(true);
  fireEvent.click(screen.getByRole("button", { name: "Back to webhooks" }));
  expect(screen.getByRole("navigation", { name: "Configured webhooks" })).toBeDefined();
  expect((await webhooks()).some((one) => one.name === "Keep draft")).toBe(false);
});

test("Back asks about a new webhook only once it is edited", async () => {
  opened("/webhooks");
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  fireEvent.click(await screen.findByRole("button", { name: "Add webhook" }));
  await screen.findByRole("textbox", { name: "Webhook name" });
  fireEvent.click(screen.getByRole("button", { name: "Back to webhooks" }));
  expect(confirm).not.toHaveBeenCalled();
  await screen.findByRole("navigation", { name: "Configured webhooks" });

  fireEvent.click(screen.getByRole("button", { name: "Add webhook" }));
  fireEvent.change(
    await screen.findByRole("textbox", { name: "Webhook name" }),
    { target: { value: "Unsaved hook" } },
  );
  fireEvent.click(screen.getByRole("button", { name: "Back to webhooks" }));
  expect(confirm).toHaveBeenCalledOnce();
  expect(
    (screen.getByRole("textbox", { name: "Webhook name" }) as HTMLInputElement)
      .value,
  ).toBe("Unsaved hook");
});

test("changing authentication to None removes the hidden audience", async () => {
  opened("/webhooks");
  fireEvent.click(await screen.findByRole("button", { name: "Add webhook" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Endpoint" }), { target: { value: "https://example.test/hook" } });
  fireEvent.change(screen.getByRole("combobox", { name: "Authentication" }), { target: { value: "none" } });
  expect(screen.queryByRole("textbox", { name: "API audience" })).toBeNull();
  expect((screen.getByRole("button", { name: "Create webhook" }) as HTMLButtonElement).disabled).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Create webhook" }));
  await screen.findByText("Webhook created.");
  expect((await webhooks()).find((one) => one.endpoint === "https://example.test/hook")?.audience).toBeUndefined();
});

test("YAML cannot change while its save is pending", async () => {
  opened("/webhooks");
  await openFirstWebhook();
  fireEvent.click(screen.getByRole("button", { name: "YAML" }));
  const box = screen.getByRole("textbox", { name: "Webhook YAML" }) as HTMLTextAreaElement;
  fireEvent.change(box, { target: { value: box.value.replace("Refine an intent", "Updated name") } });
  const originalFetch = globalThis.fetch;
  let release!: () => void;
  const pending = new Promise<void>((resolve) => { release = resolve; });
  vi.stubGlobal("fetch", async (...args: Parameters<typeof fetch>) => {
    if (args[1]?.method === "PUT") await pending;
    return originalFetch(...args);
  });
  fireEvent.click(screen.getByRole("button", { name: "Save webhook" }));
  expect(box.disabled).toBe(true);
  release();
  await screen.findByText("Webhook saved.");
});
