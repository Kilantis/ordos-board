import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { opened } from "../testing/render";
import { allows, respondOnce, start, stop } from "../testing/server";
import { queryClient } from "../shell/queries";
import { session } from "../api/api";
import {
  bindings,
  createFederation,
  createServiceAccount,
  readFederation,
  saveRole,
  updateFederation,
  createUser,
  federations,
  sessionsOf,
  serviceAccounts,
  grantPrincipalRoles,
  updateServiceAccount,
  updateUser,
  users,
} from "../api/configuration";

let signedIn: string;

beforeEach(async () => {
  start();
  const answered = await session();
  if (!answered.ok) throw new Error("could not read the session");
  signedIn = answered.value.account;
});

afterEach(() => stop());

/** Open the add-user form, fill it in and submit it. The account starts
 * with no role; roles are granted afterward, from Assignments. */
async function addUser(login: string) {
  fireEvent.click(await screen.findByRole("button", { name: "Add a user" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Username" }), {
    target: { value: login },
  });
  for (const field of ["New user password", "Confirm new user password"]) {
    fireEvent.change(screen.getByLabelText(field), {
      target: { value: "a long enough password" },
    });
  }
  fireEvent.click(screen.getByRole("button", { name: "Add user" }));
  await screen.findByText(new RegExp(`${login} can now sign in`));
}

/** Open a federation's drawer and start editing the version it read. */
async function editFederation(id: string): Promise<void> {
  opened("/iam/federations");
  fireEvent.click(await screen.findByRole("button", { name: id }));
  const edit = await screen.findByRole("button", { name: "Edit federation" });
  await waitFor(() => expect((edit as HTMLButtonElement).disabled).toBe(false));
  fireEvent.click(edit);
}

async function userAction(account: string, action: string): Promise<void> {
  fireEvent.click(
    await screen.findByRole("button", { name: `Actions for ${account}` }),
  );
  fireEvent.click(await screen.findByRole("menuitem", { name: action }));
}

test("each identity concern has its own page, reached from the sidebar", async () => {
  opened("/iam/users");
  await screen.findByRole("region", { name: "Users" });
  const sidebar = within(screen.getByRole("navigation", { name: "Sections" }));
  for (const group of ["Work", "IAM", "Configuration"]) {
    expect(sidebar.getByRole("heading", { name: group })).toBeTruthy();
  }

  for (const page of ["Service accounts", "Identity federations", "Roles"]) {
    fireEvent.click(sidebar.getByRole("link", { name: page }));
    await screen.findByRole("region", { name: page });
  }
  fireEvent.click(sidebar.getByRole("link", { name: "Role assignments" }));
  await screen.findByRole("region", { name: "IAM" });
});

test("the IAM section is ordered Users, Service accounts, Identity federations, Role assignments, Roles", async () => {
  opened("/iam/users");
  const sidebar = within(
    await screen.findByRole("navigation", { name: "Sections" }),
  );
  await sidebar.findByRole("link", { name: "Roles" });
  const group = sidebar
    .getByRole("heading", { name: "IAM" })
    .closest(".ds-nav-section");
  const labels = Array.from(group?.querySelectorAll("a") ?? []).map(
    (link) => link.textContent,
  );
  expect(labels).toEqual([
    "Users",
    "Service accounts",
    "Identity federations",
    "Role assignments",
    "Roles",
  ]);
});

test("a federation is trusted, configured and grants a role via a binding", async () => {
  opened("/iam/federations");
  await screen.findByRole("region", { name: "Identity federations" });
  expect(
    await screen.findByText(
      "This board trusts no external identity provider yet.",
    ),
  ).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Add a federation" }));
  const drawer = within(
    await screen.findByRole("dialog", { name: "Add a federation" }),
  );
  fireEvent.change(
    drawer.getByRole("textbox", { name: "Federation identifier" }),
    {
      target: { value: "github" },
    },
  );
  fireEvent.change(drawer.getByRole("textbox", { name: "Federation name" }), {
    target: { value: "GitHub Actions" },
  });
  fireEvent.change(drawer.getByRole("textbox", { name: "Issuer" }), {
    target: { value: "https://token.actions.githubusercontent.com" },
  });
  fireEvent.change(drawer.getByRole("textbox", { name: "Add an audience" }), {
    target: { value: "https://board.example" },
  });
  fireEvent.click(drawer.getByRole("button", { name: "Add audience" }));
  fireEvent.click(drawer.getByRole("button", { name: "Add an attribute" }));
  fireEvent.change(drawer.getByRole("textbox", { name: "Attribute 1 name" }), {
    target: { value: "team" },
  });
  fireEvent.change(drawer.getByRole("textbox", { name: "Attribute 1 value" }), {
    target: { value: "{{team}}" },
  });
  fireEvent.click(drawer.getByRole("button", { name: "Add federation" }));
  await screen.findByRole("button", { name: "GitHub Actions" });
  expect(screen.getByText(/https:\/\/token\.actions/)).toBeTruthy();
  expect((await federations()).find((f) => f.id === "github")?.issuer).toBe(
    "https://token.actions.githubusercontent.com",
  );

  // Grant a role to callers from this federation via Assignments.
  fireEvent.click(
    within(screen.getByRole("navigation", { name: "Sections" })).getByRole(
      "link",
      { name: "Role assignments" },
    ),
  );
  fireEvent.click(
    await screen.findByRole("button", { name: "Add role assignment" }),
  );
  const bindingDrawer = within(
    await screen.findByRole("dialog", { name: "Add role assignment" }),
  );
  fireEvent.change(
    bindingDrawer.getByRole("combobox", { name: "Principal kind" }),
    {
      target: { value: "federation" },
    },
  );
  fireEvent.change(
    bindingDrawer.getByRole("combobox", { name: "Federation" }),
    {
      target: { value: "github" },
    },
  );
  fireEvent.change(bindingDrawer.getByRole("combobox", { name: "Attribute" }), {
    target: { value: "team" },
  });
  fireEvent.change(
    bindingDrawer.getByRole("textbox", { name: "Attribute value" }),
    { target: { value: "core" } },
  );
  fireEvent.change(bindingDrawer.getByRole("combobox", { name: "Add role" }), {
    target: { value: "reader" },
  });
  fireEvent.click(
    bindingDrawer.getByRole("button", { name: "Add role assignment" }),
  );
  await screen.findByText(/fed:github:team:core now holds Reader/);
  expect(
    (await bindings()).find((one) => one.principal === "fed:github:team:core")
      ?.roles,
  ).toEqual(["reader"]);
});

test("a binding on the rendered identity targets one exact caller", async () => {
  await createFederation({
    id: "github",
    issuer: "https://token.actions.githubusercontent.com",
    audiences: [],
    attributes: [],
    subject: { value: "{{repository}}:{{ref}}" },
  });
  await grantPrincipalRoles("fed:github:subject:org/name:refs/heads/main", [
    "reader",
  ]);
  opened("/iam/assignments");
  await screen.findByText("github (subject=org/name:refs/heads/main)");
});

test("a federated binding offers the identity and every declared attribute", async () => {
  await createFederation({
    id: "github",
    issuer: "https://token.actions.githubusercontent.com",
    audiences: [],
    attributes: [{ name: "team", value: "{{team}}" }],
    subject: { value: "{{sub}}" },
  });
  opened("/iam/assignments");
  fireEvent.click(
    await screen.findByRole("button", { name: "Add role assignment" }),
  );
  const drawer = within(
    await screen.findByRole("dialog", { name: "Add role assignment" }),
  );
  fireEvent.change(drawer.getByRole("combobox", { name: "Principal kind" }), {
    target: { value: "federation" },
  });
  fireEvent.change(drawer.getByRole("combobox", { name: "Federation" }), {
    target: { value: "github" },
  });
  const choices = within(
    await drawer.findByRole("combobox", { name: "Attribute" }),
  )
    .getAllByRole("option")
    .map((one) => (one as HTMLOptionElement).value);
  expect(choices).toEqual(["", "subject", "team"]);
});

test("the old accounts address leads to the users page", async () => {
  opened("/accounts");
  await screen.findByRole("region", { name: "Users" });
});

test("a role is assigned from the assignments page's drawer, not from the account page", async () => {
  opened("/iam/users");
  await addUser("beatriz");
  expect(
    screen.queryByRole("button", { name: /Change the role for beatriz/ }),
    "the users page does not assign roles",
  ).toBeNull();

  fireEvent.click(
    within(screen.getByRole("navigation", { name: "Sections" })).getByRole(
      "link",
      { name: "Role assignments" },
    ),
  );
  expect(await bindings("beatriz")).toEqual([]);
  fireEvent.click(
    await screen.findByRole("button", { name: "Add role assignment" }),
  );
  const drawer = within(
    await screen.findByRole("dialog", { name: "Add role assignment" }),
  );
  fireEvent.change(drawer.getByLabelText("New binding user login"), {
    target: { value: "beatriz" },
  });
  await drawer.findByRole("option", { name: "Editor" });
  fireEvent.change(drawer.getByRole("combobox", { name: "Add role" }), {
    target: { value: "editor" },
  });
  fireEvent.click(drawer.getByRole("button", { name: "Add role assignment" }));
  await screen.findByText(/beatriz now holds Editor/);
  expect(
    screen.queryByRole("dialog"),
    "the drawer closes on success",
  ).toBeNull();
  expect((await users()).find((one) => one.login === "beatriz")?.roles).toEqual(
    ["editor"],
  );
});

test("a refused assignment displays the server error and changes nothing", async () => {
  opened("/iam/assignments");
  respondOnce(
    "PATCH",
    `/iam/bindings/principals/${encodeURIComponent(signedIn)}`,
    409,
    {
      code: "CONFLICT",
      message: "the last administrator cannot be demoted",
    },
  );
  fireEvent.click(
    await screen.findByRole("button", {
      name: `Change the role for ${signedIn}`,
    }),
  );
  const drawer = within(
    await screen.findByRole("dialog", {
      name: "Edit access",
    }),
  );
  await drawer.findByRole("option", { name: "Reader" });
  fireEvent.change(drawer.getByRole("combobox", { name: "Add another role" }), {
    target: { value: "reader" },
  });
  fireEvent.click(drawer.getByRole("button", { name: "Save roles" }));
  await waitFor(() =>
    expect(screen.getByRole("alert").textContent).toContain("administrator"),
  );
  expect(screen.getByRole("dialog"), "the drawer stays open").toBeDefined();
  expect(
    (await users()).find((one) => one.login === signedIn)?.roles,
    "the account was left as it was",
  ).toEqual(["admin"]);
});

test("users can be narrowed by a name filter", async () => {
  await createUser("bob", "a long enough password");
  opened("/iam/users");
  await screen.findByRole("button", { name: "Actions for bob" });
  fireEvent.change(screen.getByRole("searchbox", { name: "Search" }), {
    target: { value: signedIn },
  });
  fireEvent.keyDown(screen.getByRole("searchbox", { name: "Search" }), {
    key: "Enter",
  });
  await waitFor(() => expect(screen.queryByText("bob")).toBeNull());
  expect(await screen.findByText(signedIn)).toBeTruthy();
});

test("built-in roles are shown read-only; a custom role can be added", async () => {
  opened("/iam/roles");
  await screen.findByRole("region", { name: "Roles" });
  for (const role of ["Reader", "Editor", "Admin", "Integration"]) {
    fireEvent.click(
      await screen.findByRole("button", { name: new RegExp(`^${role}\\b`) }),
    );
    const dialog = within(await screen.findByRole("dialog", { name: role }));
    expect(dialog.getByText(/read-only/)).toBeTruthy();
    // A builtin role's drawer offers neither Edit nor Delete.
    expect(dialog.queryByRole("button", { name: "Edit" })).toBeNull();
    expect(dialog.queryByRole("button", { name: "Delete" })).toBeNull();
    fireEvent.click(dialog.getByRole("button", { name: "Close" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  }

  fireEvent.click(screen.getByRole("button", { name: "Add a role" }));
  const drawer = within(
    await screen.findByRole("dialog", { name: "Add a role" }),
  );
  fireEvent.change(drawer.getByRole("textbox", { name: "New role name" }), {
    target: { value: "release-approver" },
  });
  fireEvent.click(await drawer.findByRole("checkbox", { name: /runs\.get/ }));
  fireEvent.click(drawer.getByRole("button", { name: "Add role" }));
  await screen.findByRole("button", { name: /release-approver/ });
});

test("a custom role can be edited and deleted from its permissions drawer", async () => {
  opened("/iam/roles");
  fireEvent.click(await screen.findByRole("button", { name: "Add a role" }));
  const adding = within(
    await screen.findByRole("dialog", { name: "Add a role" }),
  );
  fireEvent.change(adding.getByRole("textbox", { name: "New role name" }), {
    target: { value: "release-approver" },
  });
  fireEvent.click(adding.getByRole("button", { name: "Add role" }));
  await screen.findByRole("button", { name: /release-approver/ });

  fireEvent.click(
    await screen.findByRole("button", { name: /^release-approver\b/ }),
  );
  const detail = within(
    await screen.findByRole("dialog", { name: "release-approver" }),
  );
  fireEvent.click(await detail.findByRole("button", { name: "Edit" }));
  const editing = within(
    await screen.findByRole("dialog", { name: "Edit release-approver" }),
  );
  fireEvent.click(await editing.findByRole("checkbox", { name: /runs\.get/ }));
  fireEvent.click(editing.getByRole("button", { name: "Save role" }));
  await screen.findByText("release-approver was saved.");

  fireEvent.click(
    await screen.findByRole("button", { name: /^release-approver\b/ }),
  );
  vi.spyOn(window, "confirm").mockReturnValue(true);
  fireEvent.click(await screen.findByRole("button", { name: "Delete" }));
  await screen.findByText("release-approver was deleted.");
  expect(
    screen.queryByRole("button", { name: /^release-approver\b/ }),
  ).toBeNull();
});

test("a new user is created with no role and can be removed", async () => {
  opened("/iam/users");
  await addUser("beatriz");
  expect((await users()).find((one) => one.login === "beatriz")?.roles).toEqual(
    [],
  );

  await userAction("beatriz", "Remove beatriz");
  expect(
    (await users()).map((one) => one.login),
    "nothing is removed before the confirmation",
  ).toContain("beatriz");
  fireEvent.click(screen.getByRole("button", { name: "Confirm removal" }));
  await screen.findByText("beatriz was removed.");
  expect((await users()).map((one) => one.login)).not.toContain("beatriz");
});

test("a mistyped password is caught before it is sent", async () => {
  opened("/iam/users");
  fireEvent.click(await screen.findByRole("button", { name: "Add a user" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Username" }), {
    target: { value: "beatriz" },
  });
  fireEvent.change(screen.getByLabelText("New user password"), {
    target: { value: "a long enough password" },
  });
  fireEvent.change(screen.getByLabelText("Confirm new user password"), {
    target: { value: "a different password" },
  });
  expect(screen.getByRole("alert").textContent).toContain("do not match");
  expect(
    (screen.getByRole("button", { name: "Add user" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
});

test("an account's sessions can be seen and revoked", async () => {
  opened("/iam/users");
  await userAction(signedIn, `Sessions of ${signedIn}`);
  await screen.findByText(`Sessions · ${signedIn}`);
  const open = await sessionsOf(signedIn);
  expect(open.length).toBeGreaterThan(1);

  const revoke = await screen.findAllByRole("button", {
    name: /Revoke the session/,
  });
  fireEvent.click(revoke[0]);
  await screen.findByText(/Session opened .* revoked\./);
  expect((await sessionsOf(signedIn)).length).toBe(open.length - 1);
});

test("a service account is created, listed and given a key once", async () => {
  const downloaded: string[] = [];
  URL.createObjectURL = () => "blob:credentials";
  URL.revokeObjectURL = () => {};
  HTMLAnchorElement.prototype.click = function click(this: HTMLAnchorElement) {
    downloaded.push(this.download);
  };

  opened("/iam/service-accounts");
  fireEvent.click(
    await screen.findByRole("button", { name: "Add a service account" }),
  );
  fireEvent.change(
    screen.getByRole("textbox", { name: "New service account" }),
    { target: { value: "ordos" } },
  );
  fireEvent.click(screen.getByRole("button", { name: "Add service account" }));
  const drawer = within(await screen.findByRole("dialog", { name: "ordos" }));
  await drawer.findByRole("heading", { name: "Keys" });
  expect((await serviceAccounts()).map((one) => one.id)).toContain("ordos");

  fireEvent.click(screen.getByRole("button", { name: "Generate key" }));
  await screen.findByText(/private key cannot be retrieved again/);
  expect(downloaded, "the credential file was handed over").toEqual([
    "ordos-board-ordos-credentials.json",
  ]);
  expect(document.body.textContent).not.toContain("PRIVATE KEY");

  const jwksURL = screen.getByRole("textbox", {
    name: "JWKS URL for ordos",
  }) as HTMLInputElement;
  // Built from the board's configured API origin, not the browser's.
  await waitFor(() =>
    expect(jwksURL.value).toBe(
      "https://ordos-board.example/api/v1/iam/serviceAccounts/ordos/jwks.json",
    ),
  );
  expect(jwksURL.readOnly).toBe(true);
});

test("the users page offers a password reset for other accounts only", async () => {
  await createUser("bob", "a long enough password");
  opened("/iam/users");
  await screen.findByRole("region", { name: "Users" });
  await screen.findByRole("button", { name: "Actions for bob" });
  fireEvent.click(screen.getByRole("button", { name: "Actions for bob" }));
  expect(
    await screen.findByRole("menuitem", { name: "Reset password of bob" }),
  ).toBeDefined();
  fireEvent.click(screen.getByRole("button", { name: "Actions for bob" }));
  fireEvent.click(
    screen.getByRole("button", { name: `Actions for ${signedIn}` }),
  );
  expect(
    screen.queryByRole("menuitem", {
      name: `Reset password of ${signedIn}`,
    }),
    "self password change happens from the account menu, not here",
  ).toBeNull();
});

test("the add-user form and a password change keep separate drafts", async () => {
  await createUser("bob", "a long enough password");
  opened("/iam/users");
  fireEvent.click(await screen.findByRole("button", { name: "Add a user" }));
  for (const field of ["New user password", "Confirm new user password"]) {
    fireEvent.change(screen.getByLabelText(field), {
      target: { value: "new account password" },
    });
  }
  await userAction("bob", "Reset password of bob");
  expect(
    (screen.getByLabelText("New user password") as HTMLInputElement).value,
  ).toBe("new account password");
  expect(
    (screen.getByLabelText("New password") as HTMLInputElement).value,
  ).toBe("");
  fireEvent.change(screen.getByLabelText("New password"), {
    target: { value: "replacement password" },
  });
  expect(
    (screen.getByLabelText("New user password") as HTMLInputElement).value,
  ).toBe("new account password");
});

test("a failed sessions read says so and offers nothing to revoke", async () => {
  await createUser("bob", "a long enough password");
  opened("/iam/users");
  await userAction(signedIn, `Sessions of ${signedIn}`);
  await screen.findByText(`Sessions · ${signedIn}`);
  expect(
    (await screen.findAllByRole("button", { name: /Revoke the session/ }))
      .length,
  ).toBeGreaterThan(0);

  respondOnce("GET", "/iam/users/bob/sessions", 500, {
    code: "INTERNAL",
    message: "Sessions unavailable",
  });
  await userAction("bob", "Sessions of bob");
  await screen.findByText("Sessions unavailable");
  expect(screen.queryByText(`Sessions · ${signedIn}`)).toBeNull();
  expect(
    screen.queryByRole("button", { name: /Revoke the session/ }),
  ).toBeNull();
});

test("assignments can be narrowed by principal or by role", async () => {
  await createUser("bob", "a long enough password");
  await grantPrincipalRoles("bob", ["reader"]);
  opened("/iam/assignments");
  await screen.findByText("bob");
  const rows = () =>
    within(screen.getByRole("table", { name: "Role assignments" }));
  expect(rows().getByText(signedIn)).toBeTruthy();

  fireEvent.change(screen.getByRole("combobox", { name: "Filter" }), {
    target: { value: "principal:bob" },
  });
  fireEvent.submit(
    screen.getByLabelText("Filter", { selector: "input" }).closest("form")!,
  );
  await waitFor(() => expect(rows().queryByText(signedIn)).toBeNull());
  await rows().findByText("bob");

  fireEvent.click(
    screen.getByRole("button", { name: /Remove filter Principal/ }),
  );
  await rows().findByText(signedIn);

  const filter = screen.getByRole("combobox", { name: "Filter" });
  fireEvent.focus(filter);
  fireEvent.change(filter, { target: { value: "role:" } });
  await waitFor(() =>
    expect(screen.queryByRole("option", { name: "Reader" })).not.toBeNull(),
  );
  fireEvent.change(filter, { target: { value: "role:reader" } });
  fireEvent.submit(
    screen.getByLabelText("Filter", { selector: "input" }).closest("form")!,
  );
  await waitFor(() => expect(rows().queryByText(signedIn)).toBeNull());
  await rows().findByText("bob");
});

test("a failed bindings list is reported, not silently empty", async () => {
  respondOnce("GET", "/iam/bindings", 500, {
    code: "INTERNAL",
    message: "Bindings unavailable",
  });
  opened("/iam/assignments");
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Could not load the bindings.",
  );
});

test("user details preserve the list and return through its breadcrumb", async () => {
  opened("/iam/users");
  fireEvent.click(await screen.findByRole("button", { name: signedIn }));
  expect(screen.getByRole("region", { name: `User ${signedIn}` })).toBeTruthy();
  expect(screen.queryByRole("table")).toBeNull();
  fireEvent.click(
    within(screen.getByRole("navigation", { name: "Breadcrumb" })).getByRole(
      "link",
      { name: "Users" },
    ),
  );
  expect(await screen.findByRole("table", { name: "Users" })).toBeTruthy();
});

test("the user editor updates the display name and sign-in access, not roles", async () => {
  await createUser("editor-check", "a long enough password");
  await grantPrincipalRoles("editor-check", ["reader"]);
  opened("/iam/users");
  await userAction("editor-check", "Edit editor-check");
  const editor = within(
    await screen.findByRole("dialog", { name: "Edit editor-check" }),
  );
  expect(
    editor.queryByRole("combobox", { name: /role/i }),
    "roles are not editable from here",
  ).toBeNull();
  fireEvent.change(editor.getByRole("textbox", { name: "Display name" }), {
    target: { value: "Editor Check" },
  });
  fireEvent.click(editor.getByRole("checkbox", { name: "May sign in" }));
  fireEvent.click(editor.getByRole("button", { name: "Save changes" }));
  await screen.findByText("editor-check updated.");
  const saved = (await users()).find((one) => one.login === "editor-check");
  expect(saved?.enabled).toBe(false);
  expect(saved?.name).toBe("Editor Check");
  expect(saved?.roles).toEqual(["reader"]);
});

test("selection suspends only the selected user and preserves roles", async () => {
  await createUser("selected-user", "a long enough password");
  await grantPrincipalRoles("selected-user", ["reader"]);
  opened("/iam/users");
  const user = await screen.findByRole("button", { name: "selected-user" });
  fireEvent.click(
    within(user.closest("tr")!).getByRole("checkbox", { name: "Select row" }),
  );
  expect(screen.getByText("1 selected")).toBeTruthy();
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
  try {
    fireEvent.click(screen.getByRole("button", { name: "Suspend…" }));
    await screen.findByText("Selected accounts suspended.");
    const current = await users();
    expect(current.find((one) => one.login === "selected-user")).toMatchObject({
      enabled: false,
      roles: ["reader"],
    });
    expect(current.find((one) => one.login === signedIn)?.enabled).toBe(true);
  } finally {
    confirm.mockRestore();
  }
});

test("role creation stays disabled when permissions cannot be loaded", async () => {
  respondOnce("GET", "/iam/permissions", 500, {
    code: "INTERNAL",
    message: "Permissions unavailable",
  });
  opened("/iam/roles");
  fireEvent.click(await screen.findByRole("button", { name: "Add a role" }));
  fireEvent.change(screen.getByLabelText("New role name"), {
    target: { value: "cannot-save" },
  });
  await screen.findByText(/Could not read permissions/);
  expect(
    (screen.getByRole("button", { name: "Add role" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
});

test("service-account refresh preserves an open name draft", async () => {
  await createServiceAccount("poll-check");
  opened("/iam/service-accounts");
  fireEvent.click(await screen.findByRole("button", { name: "poll-check" }));
  const name = screen.getByRole("textbox", {
    name: "Name of poll-check",
  }) as HTMLInputElement;
  fireEvent.change(name, { target: { value: "My unsaved name" } });
  await updateServiceAccount("poll-check", { name: "Someone else's name" });
  await queryClient.invalidateQueries({ queryKey: ["service-accounts"] });
  // The list shows the refreshed account before the drawer is checked.
  await screen.findByText("Someone else's name");
  expect(screen.getByRole("textbox", { name: "Name of poll-check" })).toBe(
    name,
  );
  expect(name.value).toBe("My unsaved name");
});

test("saving a service account keeps another administrator's change to fields left untouched", async () => {
  await createServiceAccount("shared-account");
  opened("/iam/service-accounts");
  fireEvent.click(
    await screen.findByRole("button", { name: "shared-account" }),
  );
  await updateServiceAccount("shared-account", {
    name: "Renamed elsewhere",
    enabled: false,
  });
  await queryClient.invalidateQueries({ queryKey: ["service-accounts"] });
  await screen.findByText("Renamed elsewhere");
  const name = screen.getByRole("textbox", {
    name: "Name of shared-account",
  }) as HTMLInputElement;
  const active = screen.getByRole("checkbox", {
    name: "shared-account may authenticate",
  }) as HTMLInputElement;
  expect(name.value).toBe("Renamed elsewhere");
  expect(active.checked).toBe(false);

  fireEvent.change(name, { target: { value: "My name" } });
  fireEvent.click(screen.getByRole("button", { name: "Save account" }));
  await screen.findByText("shared-account was saved.");
  const saved = (await serviceAccounts()).find(
    (one) => one.id === "shared-account",
  );
  expect(saved).toMatchObject({ name: "My name", enabled: false });
});

test("service-account deletion does not require update permission", async () => {
  await createServiceAccount("delete-only");
  allows("iam.serviceAccounts.list", "iam.serviceAccounts.delete");
  opened("/iam/service-accounts");
  fireEvent.click(await screen.findByRole("button", { name: "delete-only" }));
  fireEvent.click(
    await screen.findByRole("button", { name: "Remove delete-only" }),
  );
  fireEvent.click(screen.getByRole("button", { name: "Confirm removal" }));
  await screen.findByText("delete-only was removed, with its keys and tokens.");
});

test("saving a user's name does not overwrite an unseen access change", async () => {
  await createUser("concurrent-user", "a long enough password");
  opened("/iam/users");
  await userAction("concurrent-user", "Edit concurrent-user");
  fireEvent.change(screen.getByRole("textbox", { name: "Display name" }), {
    target: { value: "My edited name" },
  });
  await updateUser("concurrent-user", { enabled: false });
  // Do not refresh the list: the PATCH must omit the untouched access field.
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  await screen.findByText("concurrent-user updated.");
  expect(
    (await users()).find((one) => one.login === "concurrent-user"),
  ).toMatchObject({ name: "My edited name", enabled: false });
});

test.each([
  ["Edit", "Edit", "iam.users.update"],
  ["Remove", "Remove", "iam.users.delete"],
  ["Sessions of", "Sessions ·", "iam.users.sessions.list"],
  ["Reset password of", "Reset password ·", "iam.users.resetPassword"],
])(
  "%s panel is unavailable when permission is revoked",
  async (action, title, permission) => {
    await createUser("permission-user", "a long enough password");
    allows("iam.users.list", permission);
    opened("/iam/users");
    await userAction("permission-user", `${action} permission-user`);
    await screen.findByRole("dialog", { name: `${title} permission-user` });
    allows("iam.users.list");
    await queryClient.invalidateQueries({ queryKey: ["session"] });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  },
);

test("a pending federation audience is protected by the close guard", async () => {
  await createFederation({
    id: "audience-draft",
    issuer: "https://issuer.example",
    audiences: [],
    attributes: [],
    subject: { value: "{{sub}}" },
  });
  await editFederation("audience-draft");
  fireEvent.change(screen.getByRole("textbox", { name: "Add an audience" }), {
    target: { value: "https://unsaved.example" },
  });
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  try {
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(confirm).toHaveBeenCalledOnce();
    const audience = screen.getByRole("textbox", {
      name: "Add an audience",
    }) as HTMLInputElement;
    expect(audience.value).toBe("https://unsaved.example");
  } finally {
    confirm.mockRestore();
  }
});

test("a public-key draft is protected even without account update permission", async () => {
  await createServiceAccount("key-draft");
  allows("iam.serviceAccounts.list", "iam.serviceAccounts.keys.create");
  opened("/iam/service-accounts");
  fireEvent.click(await screen.findByRole("button", { name: "key-draft" }));
  fireEvent.click(screen.getByText("Register an existing public key"));
  fireEvent.change(screen.getByRole("textbox", { name: "Key ID" }), {
    target: { value: "unsaved-key" },
  });
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  try {
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(confirm).toHaveBeenCalledOnce();
    const keyID = screen.getByRole("textbox", {
      name: "Key ID",
    }) as HTMLInputElement;
    expect(keyID.value).toBe("unsaved-key");
  } finally {
    confirm.mockRestore();
  }
});

test("saving a service-account name keeps unseen access changes and a key draft", async () => {
  await createServiceAccount("pending-key");
  opened("/iam/service-accounts");
  fireEvent.click(await screen.findByRole("button", { name: "pending-key" }));
  fireEvent.change(
    screen.getByRole("textbox", { name: "Name of pending-key" }),
    { target: { value: "Edited name" } },
  );
  fireEvent.click(screen.getByText("Register an existing public key"));
  fireEvent.change(screen.getByRole("textbox", { name: "Key ID" }), {
    target: { value: "keep-this-key" },
  });
  await updateServiceAccount("pending-key", { enabled: false });
  fireEvent.click(screen.getByRole("button", { name: "Save account" }));
  await screen.findByText("pending-key was saved.");
  expect(
    (await serviceAccounts()).find((one) => one.id === "pending-key"),
  ).toMatchObject({ name: "Edited name", enabled: false });
  const keyID = screen.getByRole("textbox", {
    name: "Key ID",
  }) as HTMLInputElement;
  expect(keyID.value).toBe("keep-this-key");
  await updateServiceAccount("pending-key", {
    name: "Another administrator's name",
  });
  fireEvent.click(
    screen.getByRole("checkbox", { name: "pending-key may authenticate" }),
  );
  fireEvent.click(screen.getByRole("button", { name: "Save account" }));
  await waitFor(() =>
    expect(
      screen
        .getByRole("button", { name: "Save account" })
        .hasAttribute("disabled"),
    ).toBe(false),
  );
  expect(
    (await serviceAccounts()).find((one) => one.id === "pending-key"),
  ).toMatchObject({ name: "Another administrator's name", enabled: true });
});

test("a saved service-account name shows at once, even when the refresh fails", async () => {
  await createServiceAccount("fresh-name");
  opened("/iam/service-accounts");
  fireEvent.click(await screen.findByRole("button", { name: "fresh-name" }));
  // A key draft keeps the drawer open after the save.
  fireEvent.click(screen.getByText("Register an existing public key"));
  fireEvent.change(screen.getByRole("textbox", { name: "Key ID" }), {
    target: { value: "pending-key" },
  });
  fireEvent.change(
    screen.getByRole("textbox", { name: "Name of fresh-name" }),
    { target: { value: "Saved name" } },
  );
  respondOnce("GET", "/iam/serviceAccounts", 500, {
    code: "INTERNAL",
    message: "List unavailable",
  });
  fireEvent.click(screen.getByRole("button", { name: "Save account" }));
  await screen.findByText("fresh-name was saved.");
  const name = screen.getByRole("textbox", {
    name: "Name of fresh-name",
  }) as HTMLInputElement;
  expect(name.value).toBe("Saved name");
});

test("an ordinary service-account save closes its drawer", async () => {
  await createServiceAccount("closes-after-save");
  opened("/iam/service-accounts");
  fireEvent.click(
    await screen.findByRole("button", { name: "closes-after-save" }),
  );
  fireEvent.change(
    screen.getByRole("textbox", { name: "Name of closes-after-save" }),
    { target: { value: "Renamed" } },
  );
  fireEvent.click(screen.getByRole("button", { name: "Save account" }));
  await screen.findByText("closes-after-save was saved.");
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

test("revoking update permission withdraws the suspend action from a selection", async () => {
  await createUser("kept-selection", "a long enough password");
  opened("/iam/users");
  const user = await screen.findByRole("button", { name: "kept-selection" });
  fireEvent.click(
    within(user.closest("tr")!).getByRole("checkbox", { name: "Select row" }),
  );
  expect(screen.getByRole("button", { name: "Suspend…" })).toBeTruthy();
  allows("iam.users.list");
  await queryClient.invalidateQueries({ queryKey: ["session"] });
  await waitFor(() =>
    expect(screen.queryByRole("button", { name: "Suspend…" })).toBeNull(),
  );
});

test("the signed-in account's password panel does not open, even from history", async () => {
  const router = opened("/iam/users");
  await screen.findByRole("button", { name: `Actions for ${signedIn}` });
  router.history.push("/iam/users", {
    userForms: { panel: { login: signedIn, showing: "password" } },
  });
  await screen.findByRole("button", { name: `Actions for ${signedIn}` });
  expect(
    screen.queryByRole("dialog", {
      name: `Reset password · ${signedIn}`,
    }),
  ).toBeNull();
});

test("a panel hidden by a revoked permission does not hide the page's errors", async () => {
  await createUser("quiet-error", "a long enough password");
  allows("iam.users.list", "iam.users.update", "iam.users.delete");
  opened("/iam/users");
  await userAction("quiet-error", "Remove quiet-error");
  await screen.findByRole("dialog", { name: "Remove quiet-error" });
  allows("iam.users.list", "iam.users.update");
  await queryClient.invalidateQueries({ queryKey: ["session"] });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  respondOnce("PATCH", "/iam/users/quiet-error", 409, {
    code: "CONFLICT",
    message: "Suspension refused by the server",
  });
  await userAction("quiet-error", "Suspend quiet-error");
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Suspension refused by the server",
  );
});

test("an audience typed but not added is saved with the federation", async () => {
  await createFederation({
    id: "typed-audience",
    issuer: "https://issuer.example",
    audiences: [],
    attributes: [],
    subject: { value: "{{sub}}" },
  });
  await editFederation("typed-audience");
  fireEvent.change(screen.getByRole("textbox", { name: "Add an audience" }), {
    target: { value: " https://typed.example " },
  });
  fireEvent.click(screen.getByRole("button", { name: "Save federation" }));
  await screen.findByText("typed-audience was saved.");
  expect(
    (await federations()).find((one) => one.id === "typed-audience")?.audiences,
  ).toEqual(["https://typed.example"]);
});

test("revoking the update permission returns a federation edit to the read-only view", async () => {
  await createFederation({
    id: "revoked-edit",
    issuer: "https://issuer.example",
    audiences: [],
    attributes: [],
    subject: { value: "{{sub}}" },
  });
  allows("federations.list", "federations.get", "federations.update");
  await editFederation("revoked-edit");
  fireEvent.change(screen.getByRole("textbox", { name: "Federation name" }), {
    target: { value: "Unsaved name" },
  });
  allows("federations.list", "federations.get");
  await queryClient.invalidateQueries({ queryKey: ["session"] });
  await waitFor(() =>
    expect(
      screen.queryByRole("button", { name: "Save federation" }),
    ).toBeNull(),
  );
  const drawer = within(screen.getByRole("dialog", { name: "revoked-edit" }));
  expect(drawer.queryByRole("textbox", { name: "Federation name" })).toBeNull();
  expect(drawer.queryByRole("button", { name: "Edit federation" })).toBeNull();
  expect(drawer.getByText("https://issuer.example")).toBeTruthy();
});

test("saving a federation another administrator changed meanwhile is refused", async () => {
  await createFederation({
    id: "concurrent",
    issuer: "https://issuer.example",
    audiences: [],
    attributes: [],
    subject: { value: "{{sub}}" },
  });
  await editFederation("concurrent");
  fireEvent.change(screen.getByRole("textbox", { name: "Federation name" }), {
    target: { value: "Stale edit" },
  });
  const { federation, etag } = await readFederation("concurrent");
  await updateFederation(
    {
      id: federation.id,
      name: "Other administrator",
      issuer: federation.issuer,
      audiences: federation.audiences,
      attributes: federation.attributes,
      subject: federation.subject,
      enabled: federation.enabled,
    },
    etag,
  );
  fireEvent.click(screen.getByRole("button", { name: "Save federation" }));
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Someone else changed this federation",
  );
  expect(
    (await federations()).find((one) => one.id === "concurrent")?.name,
  ).toBe("Other administrator");
});

test("roles are named without their permissions unless one may be read", async () => {
  allows("iam.roles.list");
  opened("/iam/roles");
  await screen.findByText("Reader");
  expect(screen.queryByRole("button", { name: /^Reader\b/ })).toBeNull();
  expect(screen.queryByText(/permissions?$/)).toBeNull();
});

test("assignments are not edited without the list of roles", async () => {
  allows(
    "iam.bindings.list",
    "iam.bindings.get",
    "iam.bindings.update",
    "iam.users.list",
  );
  opened("/iam/assignments");
  await waitFor(() =>
    expect(screen.getAllByRole("row").length).toBeGreaterThan(1),
  );
  expect(
    screen.queryByRole("button", { name: /Change the role for/ }),
  ).toBeNull();
  expect(
    screen.queryByRole("button", { name: "Add role assignment" }),
  ).toBeNull();
  expect(screen.queryByRole("link", { name: "View permissions" })).toBeNull();
});

test("a failed role read cannot open an editor with cached permissions", async () => {
  await saveRole("ops", ["runs.get"]);
  queryClient.setQueryData(
    ["roles", "ops"],
    {
      name: "ops",
      builtin: false,
      permissions: ["runs.get"],
    },
    { updatedAt: 1 },
  );
  respondOnce("GET", "/iam/roles/ops", 500, {
    code: "INTERNAL",
    message: "Role unavailable",
  });
  opened("/iam/roles");
  fireEvent.click(await screen.findByRole("button", { name: "ops" }));
  await screen.findByText("Could not read this role.");
  expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
  expect(screen.queryByText("runs.get")).toBeNull();
});

test("losing role read access closes the role editor", async () => {
  await saveRole("ops", ["runs.get"]);
  opened("/iam/roles");
  fireEvent.click(await screen.findByRole("button", { name: "ops" }));
  await screen.findByText("runs.get");
  fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
  await screen.findByRole("dialog", { name: "Edit ops" });
  allows("iam.roles.list", "iam.roles.update");
  await queryClient.invalidateQueries({ queryKey: ["session"] });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

test("losing the role list closes the assignment editor", async () => {
  opened("/iam/assignments");
  fireEvent.click(
    await screen.findByRole("button", {
      name: `Change the role for ${signedIn}`,
    }),
  );
  await screen.findByRole("dialog", { name: "Edit access" });
  allows("iam.bindings.list", "iam.bindings.update");
  await queryClient.invalidateQueries({ queryKey: ["session"] });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

test("user assignments cannot target service accounts or federations", async () => {
  opened("/iam/assignments");
  fireEvent.click(await screen.findByRole("button", {name: "Add role assignment"}));
  const form = within(await screen.findByRole("dialog", {name: "Add role assignment"}));
  await form.findByRole("option", {name: "Reader"});
  fireEvent.change(form.getByRole("combobox", {name: "Add role"}), {target:{value:"reader"}});
  for (const value of ["sa:agent", "fed:issuer:subject:alice"]) {
    fireEvent.change(form.getByLabelText("New binding user login"), {target:{value}});
    expect((form.getByRole("button", {name:"Add role assignment"}) as HTMLButtonElement).disabled).toBe(true);
  }
});

test("an incomplete attribute is never silently removed on save", async () => {
  await createFederation({
    id: "incomplete", issuer: "https://issuer.example", audiences: [],
    attributes: [{name:"team",value:"{{team}}"}], subject: {value:"{{sub}}"},
  });
  await editFederation("incomplete");
  fireEvent.change(screen.getByLabelText("Attribute 1 value"), {target:{value:""}});
  expect((screen.getByRole("button",{name:"Save federation"}) as HTMLButtonElement).disabled).toBe(true);
});
