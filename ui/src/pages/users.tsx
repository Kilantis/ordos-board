import { Checkbox } from "@kilantis/sienna/components/Checkbox";
import { SelectionActions } from "@kilantis/sienna/components/SelectionActions";
import { useTrail } from "../shell/breadcrumbs";
import { IconButton } from "@kilantis/sienna/components/IconButton";
import { Menu } from "@kilantis/sienna/components/Menu";
import { Button } from "@kilantis/sienna/components/Button";
import {
  Preview,
  usePreviewFits,
} from "@kilantis/sienna/components/Preview";
import { Status } from "@kilantis/sienna/components/Status";
import { Table } from "@kilantis/sienna/components/Table";
import { useEffect, useRef, useState } from "react";
import { Link, useLocation, useRouter } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { formatRelativeDate } from "../format";
import { useSession } from "../shell/queries";
import { useAllowed } from "../shell/permissions";
import { Drawer } from "../parts/drawer";
import { FilterTags } from "../parts/filter-tags";
import type { FilterFieldOption, FilterTag } from "../parts/filter-tags";
import { Pager } from "../parts/pager";
import { usePageCursor } from "../parts/pagination";
import { ActionReport, IamPage, rolesLabel, useAccountAction } from "./iam";
import {
  createUser,
  deleteUser,
  resetUserPassword,
  revokeSession,
  sessionsOf,
  updateUser,
  userPage,
  type BoardUser,
} from "../api/configuration";

type Panel = {
  login: string;
  showing: "password" | "sessions" | "remove" | "edit";
};

const userFilterFields: FilterFieldOption[] = [
  { key: "name", label: "Name", default: true, placeholder: "Search name…" },
];

export function Users() {
  const [name, setName] = useState("");
  const [size, setSize] = useState(20);
  const page = usePageCursor({ name, size });
  const listed = useQuery({
    queryKey: ["users", name, page.cursor, size],
    queryFn: () => userPage(name, page.cursor, size),
  });
  const signedIn = useSession()?.account ?? "";
  const can = useAllowed();
  const mayCreate = can("create-user") === true;
  const mayUpdate = can("update-user") === true;
  const mayResetPassword = can("reset-user-password") === true;
  const mayRemove = can("delete-user") === true;
  const maySeeSessions = can("list-user-sessions") === true;
  const { busy, notice, error, run } = useAccountAction([
    ["users"],
    ["sessions"],
  ]);
  const router = useRouter();
  const detail = useLocation({
    select: (location) =>
      (location.state as typeof location.state & { userDetail?: string })
        .userDetail,
  });
  const [previewView, setPreviewView] = useState<{
    login: string;
    full: boolean;
  }>();
  const view = detail ? { login: detail, full: true } : previewView;
  function setView(next: { login: string; full: boolean } | undefined): void {
    if (next?.full) {
      setPreviewView(undefined);
      const state = { ...router.state.location.state, userDetail: next.login };
      if (detail) router.history.replace(router.state.location.href, state);
      else router.history.push(router.state.location.href, state);
    } else {
      setPreviewView(next);
      if (detail) router.history.back();
    }
  }
  useTrail(view?.full ? view.login : null, () => setView(undefined));
  const [selected, setSelected] = useState<string[]>([]);
  const preview = usePreviewFits({ minListWidth: 360, minPanelWidth: 340 });
  useEffect(() => {
    if (view && !view.full && !preview.fits) setView({ ...view, full: true });
  }, [preview.fits]);
  const forms = useLocation({
    select: (location) =>
      (
        location.state as typeof location.state & {
          userForms?: { adding?: boolean; panel?: Panel };
        }
      ).userForms,
  });
  const adding = forms?.adding === true;
  const panel = forms?.panel;
  function setAdding(next: boolean): void {
    if (!next) {
      if (adding) router.history.back({ ignoreBlocker: true });
      return;
    }
    const state = {
      ...router.state.location.state,
      userForms: { ...forms, adding: true },
    };
    router.history.push(router.state.location.href, state, {
      ignoreBlocker: true,
    });
  }
  function setPanel(next: Panel | undefined): void {
    if (!next) {
      if (panel) router.history.back({ ignoreBlocker: true });
      return;
    }
    const state = {
      ...router.state.location.state,
      userForms: { ...forms, panel: next },
    };
    if (panel)
      router.history.replace(router.state.location.href, state, {
        ignoreBlocker: true,
      });
    else
      router.history.push(router.state.location.href, state, {
        ignoreBlocker: true,
      });
  }
  const detailFrame = useRef<HTMLDialogElement>(null);
  const filterTags: FilterTag[] = name ? [{ field: "name", value: name }] : [];

  const accounts = listed.data?.items ?? [];
  // A panel shows only while its account is listed and its action is allowed;
  // a hidden panel must not hide the page's own errors either.
  const allowed: Record<Panel["showing"], boolean> = {
    edit: mayUpdate,
    remove: mayRemove,
    sessions: maySeeSessions,
    password: mayResetPassword && panel?.login !== signedIn,
  };
  const open =
    panel &&
    allowed[panel.showing] &&
    accounts.some((one) => one.login === panel.login)
      ? panel
      : undefined;

  const viewing = accounts.find((one) => one.login === view?.login);
  function openUser(one: BoardUser, full = false) {
    setView({ login: one.login, full: full || !preview.fits });
  }
  function changeEnabled(one: BoardUser, enabled: boolean) {
    void run("change the account", async () => {
      await updateUser(one.login, { enabled });
      return enabled
        ? `${one.login} may sign in again.`
        : `${one.login} can no longer sign in.`;
    });
  }
  function userActions(one: BoardUser, editing = true) {
    return (
      <div className="user-actions">
        {editing && mayUpdate && (
          <IconButton
            label={`Edit ${one.login}`}
            disabled={busy}
            onClick={() => show(one.login, "edit")}
          >
            <svg
              width="16"
              height="16"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.7"
              aria-hidden="true"
            >
              <path d="m16 3 5 5-12 12-6 1 1-6Z M14 5l5 5" />
            </svg>
          </IconButton>
        )}
        <Menu
          label={`Actions for ${one.login}`}
          items={[
            {
              key: "view",
              label: `View ${one.login}`,
              onSelect: () => openUser(one, true),
            },
            ...(mayUpdate
              ? [
                  {
                    key: "edit",
                    label: `Edit ${one.login}`,
                    disabled: busy,
                    onSelect: () => show(one.login, "edit"),
                  },
                  {
                    key: "enabled",
                    label: one.enabled
                      ? `Suspend ${one.login}`
                      : `Restore ${one.login}`,
                    disabled: busy,
                    onSelect: () => changeEnabled(one, !one.enabled),
                  },
                ]
              : []),
            ...(mayResetPassword && one.login !== signedIn
              ? [
                  {
                    key: "password",
                    label: `Reset password of ${one.login}`,
                    disabled: busy,
                    onSelect: () => show(one.login, "password"),
                  },
                ]
              : []),
            ...(maySeeSessions
              ? [
                  {
                    key: "sessions",
                    label: `Sessions of ${one.login}`,
                    disabled: busy,
                    onSelect: () => show(one.login, "sessions"),
                  },
                ]
              : []),
            ...(mayRemove
              ? [
                  {
                    key: "remove",
                    label: `Remove ${one.login}`,
                    danger: true,
                    disabled: busy,
                    onSelect: () => show(one.login, "remove"),
                  },
                ]
              : []),
          ]}
        />
      </div>
    );
  }
  function properties(one: BoardUser) {
    return (
      <dl className="user-properties">
        <dt>Login</dt>
        <dd>{one.login}</dd>
        <dt>Roles</dt>
        <dd>{rolesLabel(one.roles)}</dd>
        <dt>Access</dt>
        <dd>
          <Status tone={one.enabled ? "success" : "neutral"}>
            {one.enabled ? "Active" : "Suspended"}
          </Status>
        </dd>
      </dl>
    );
  }

  function show(login: string, showing: Panel["showing"]) {
    setPanel(
      open?.login === login && open.showing === showing
        ? undefined
        : { login, showing },
    );
  }

  return (
    <IamPage
      view="users"
      title="Users"
      action={
        view?.full && viewing ? (
          <>
            <Button variant="quiet" onClick={() => setView(undefined)}>
              ← Back to users
            </Button>
            <div className="user-page-actions">{userActions(viewing)}</div>
          </>
        ) : mayUpdate && selected.length ? (
          <SelectionActions
            count={selected.length}
            onClear={() => setSelected([])}
          >
            <Button
              variant="quiet"
              disabled={busy}
              onClick={() => {
                if (
                  !window.confirm(
                    `Suspend access for ${selected.length} selected users?`,
                  )
                )
                  return;
                void run("suspend accounts", async () => {
                  for (const one of accounts.filter((one) =>
                    selected.includes(one.login),
                  ))
                    await updateUser(one.login, { enabled: false });
                  setSelected([]);
                  return "Selected accounts suspended.";
                });
              }}
            >
              Suspend…
            </Button>
          </SelectionActions>
        ) : (
          mayCreate && (
            <Button
              variant="quiet"
              aria-expanded={adding}
              onClick={() => setAdding(true)}
            >
              <svg
                width="16"
                height="16"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.7"
                aria-hidden="true"
              >
                <path d="M12 5v14M5 12h14" />
              </svg>{" "}
              Add a user
            </Button>
          )
        )
      }
    >
      {mayCreate && adding && (
        <AddUser
          error={error}
          busy={busy}
          onClose={() => setAdding(false)}
          add={(login, password) =>
            void run("create the account", async () => {
              await createUser(login, password);
              setAdding(false);
              return `${login} can now sign in. Assign a role from Assignments.`;
            })
          }
        />
      )}

      <div
        className="user-results"
        ref={preview.ref}
        data-preview={Boolean(viewing && !view?.full)}
      >
        {view?.full && viewing ? (
          <section className="user-detail" aria-label={`User ${viewing.login}`}>
            <h2>{viewing.name || viewing.login}</h2>
            {properties(viewing)}
          </section>
        ) : (
          <>
            <div className="user-list">
              <FilterTags
                label="User filters"
                fields={userFilterFields}
                tags={filterTags}
                onChange={(next) => {
                  setName(next.find((t) => t.field === "name")?.value ?? "");
                  setSelected([]);
                  setView(undefined);
                }}
              />
              <div className="iam-users-table">
                <Table
                  caption="Users"
                  rows={accounts}
                  rowKey={(one) => one.login}
                  selectable={mayUpdate}
                  selected={selected}
                  onSelectionChange={setSelected}
                  onRowActivate={(one) => openUser(one)}
                  isRowSelected={(one) =>
                    selected.includes(one.login) || one.login === viewing?.login
                  }
                  columns={[
                    {
                      key: "user",
                      header: "User",
                      cell: (one) => (
                        <div className="user-person">
                          <span className="user-initials" aria-hidden="true">
                            {(one.name || one.login)
                              .split(/[ ._-]+/)
                              .map((part) => part[0])
                              .join("")
                              .slice(0, 2)
                              .toUpperCase()}
                          </span>
                          <div>
                            <button
                              className="user-name"
                              onClick={() => openUser(one, true)}
                            >
                              {one.name || one.login}
                            </button>
                            {one.name && one.name !== one.login && (
                              <span className="user-secondary">
                                {one.login}
                              </span>
                            )}
                          </div>
                        </div>
                      ),
                    },
                    {
                      key: "role",
                      secondary: true,
                      header: "Role",
                      width: "25%",
                      cell: (one) => rolesLabel(one.roles),
                    },
                    {
                      key: "status",
                      secondary: true,
                      header: "Status",
                      width: "20%",
                      cell: (one) => (
                        <Status tone={one.enabled ? "success" : "neutral"}>
                          {one.enabled ? "Active" : "Suspended"}
                        </Status>
                      ),
                    },
                  ]}
                  mobileMetadata={(one) => (
                    <span>
                      {rolesLabel(one.roles)} ·{" "}
                      {one.enabled ? "Active" : "Suspended"}
                    </span>
                  )}
                  rowActions={(one) => userActions(one, false)}
                />
              </div>
              {!accounts.length && (
                <p className="iam-caption">
                  {listed.isError
                    ? "Could not read the accounts."
                    : listed.isPending
                      ? "Reading the accounts…"
                      : "No users match this filter."}
                </p>
              )}
              <Pager
                rowCount={listed.data ? accounts.length : undefined}
                page={page.page}
                next={listed.data?.next}
                size={size}
                onPage={(requested) => {
                  page.go(requested, listed.data?.next);
                  setSelected([]);
                  setView(undefined);
                }}
                onSize={(value) => {
                  setSize(value);
                  setSelected([]);
                  setView(undefined);
                }}
              />
            </div>
            {viewing && (
              <Preview
                title={viewing.name || viewing.login}
                onClose={() => setView(undefined)}
                onOpenFullPage={() => openUser(viewing, true)}
                actions={userActions(viewing)}
                defaultWidth={280}
                minWidth={240}
                maxWidth={Math.max(240, preview.width - 360)}
                onPrevious={
                  accounts.indexOf(viewing) > 0
                    ? () => openUser(accounts[accounts.indexOf(viewing) - 1])
                    : undefined
                }
                onNext={
                  accounts.indexOf(viewing) < accounts.length - 1
                    ? () => openUser(accounts[accounts.indexOf(viewing) + 1])
                    : undefined
                }
              >
                {properties(viewing)}
              </Preview>
            )}
          </>
        )}
      </div>

      {open?.showing === "edit" && (
        <EditUser
          key={open.login}
          user={accounts.find((one) => one.login === open.login)!}
          busy={busy}
          error={error}
          onClose={() => setPanel(undefined)}
          onSave={(change) =>
            void run("change the account", async () => {
              await updateUser(open.login, change);
              setPanel(undefined);
              return `${open.login} updated.`;
            })
          }
        />
      )}
      {open?.showing === "remove" && (
        <Drawer
          frame={detailFrame}
          title={`Remove ${open.login}`}
          error={error}
          busy={busy}
          dirty={false}
          onClose={() => setPanel(undefined)}
        >
          <p className="iam-caption">
            {open.login} loses access at once and every session it holds ends.
            The work it wrote stays on the board.
          </p>
          <div className="iam-actions">
            <Button variant="quiet" onClick={() => setPanel(undefined)}>
              Cancel
            </Button>
            <Button
              variant="primary"
              disabled={busy}
              onClick={() =>
                void run("remove the account", async () => {
                  await deleteUser(open.login);
                  setPanel(undefined);
                  return `${open.login} was removed.`;
                })
              }
            >
              Confirm removal
            </Button>
          </div>
        </Drawer>
      )}

      {open?.showing === "sessions" && (
        <Sessions
          onClose={() => setPanel(undefined)}
          login={open.login}
          error={error}
          busy={busy}
          revoke={(session, opened) =>
            void run("revoke the session", async () => {
              await revokeSession(open.login, session);
              return `Session opened ${opened} revoked.`;
            })
          }
        />
      )}

      {open?.showing === "password" && (
        <Password
          key={open.login}
          login={open.login}
          error={error}
          busy={busy}
          onClose={() => setPanel(undefined)}
          change={(password) =>
            void run("reset the password", async () => {
              await resetUserPassword(open.login, password);
              setPanel(undefined);
              return "The password was reset, and its sessions ended.";
            })
          }
        />
      )}

      <ActionReport error={adding || open ? "" : error} notice={notice} />
    </IamPage>
  );
}

function AddUser({
  busy,
  error,
  onClose,
  add,
}: {
  busy: boolean;
  error: string;
  onClose: () => void;
  add: (login: string, password: string) => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const matching = password !== "" && password === confirm;
  const dirty = login !== "" || password !== "" || confirm !== "";
  // Use the same close confirmation as Escape.
  function requestClose() {
    frame.current?.dispatchEvent(new Event("cancel", { cancelable: true }));
  }
  return (
    <Drawer
      frame={frame}
      title="Add a user"
      error={error}
      busy={busy}
      dirty={dirty}
      onClose={onClose}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          add(login.trim(), password);
        }}
      >
        <fieldset disabled={busy}>
          <label>
            Username
            <input
              aria-label="Username"
              value={login}
              onChange={(event) => setLogin(event.target.value)}
            />
          </label>
          <div className="iam-pair">
            <label>
              Password
              <input
                type="password"
                aria-label="New user password"
                autoComplete="new-password"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
              />
            </label>
            <label>
              Confirm password
              <input
                type="password"
                aria-label="Confirm new user password"
                autoComplete="new-password"
                value={confirm}
                onChange={(event) => setConfirm(event.target.value)}
              />
            </label>
          </div>
          {confirm !== "" && !matching && (
            <p role="alert">Passwords do not match</p>
          )}
          <div className="iam-actions">
            <Button
              variant="primary"
              type="submit"
              disabled={busy || !login.trim() || !matching}
            >
              {busy ? "Adding…" : "Add user"}
            </Button>
            <Button variant="quiet" type="button" onClick={requestClose}>
              Cancel
            </Button>
          </div>
        </fieldset>
      </form>
    </Drawer>
  );
}

function Sessions({
  login,
  busy,
  error,
  revoke,
  onClose,
}: {
  login: string;
  onClose: () => void;
  busy: boolean;
  error: string;
  revoke: (session: string, opened: string) => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const sessionQuery = useQuery({
    queryKey: ["sessions", login],
    queryFn: () => sessionsOf(login),
  });
  const sessions = sessionQuery.data ?? [];
  const can = useAllowed();
  const mayRevoke = can("revoke-user-session") === true;
  return (
    <Drawer
      frame={frame}
      title={`Sessions · ${login}`}
      error={error}
      busy={busy}
      dirty={false}
      onClose={onClose}
    >
      <p className="iam-caption">
        Revoking a session signs out that browser without changing the account.
      </p>
      <ul className="iam-list">
        {sessions.map((one) => (
          <li key={one.id}>
            <span>
              opened {formatRelativeDate(one.created)} · expires{" "}
              {new Date(one.expires).toLocaleString()}
            </span>
            {mayRevoke && (
              <Button
                variant="quiet"
                disabled={busy}
                aria-label={`Revoke the session opened ${formatRelativeDate(one.created)}`}
                onClick={() => revoke(one.id, formatRelativeDate(one.created))}
              >
                Revoke
              </Button>
            )}
          </li>
        ))}
        {!sessions.length && (
          <li
            className="iam-caption"
            role={sessionQuery.isError ? "alert" : undefined}
          >
            {sessionQuery.isError
              ? // The board says why; a person needs that to act on it.
                sessionQuery.error instanceof Error
                ? sessionQuery.error.message
                : "Could not read the sessions."
              : sessionQuery.isPending
                ? "Reading the sessions…"
                : "Nobody is signed in with this account."}
          </li>
        )}
      </ul>
    </Drawer>
  );
}

function Password({
  login,
  busy,
  error,
  onClose,
  change,
}: {
  login: string;
  busy: boolean;
  error: string;
  onClose: () => void;
  change: (password: string) => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const matching = password !== "" && password === confirm;
  const dirty = password !== "" || confirm !== "";
  function requestClose() {
    frame.current?.dispatchEvent(new Event("cancel", { cancelable: true }));
  }
  return (
    <Drawer
      frame={frame}
      title={`Reset password · ${login}`}
      error={error}
      busy={busy}
      dirty={dirty}
      onClose={onClose}
    >
      <p className="iam-caption">
        Resetting the password signs this user out of every session.
      </p>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          change(password);
        }}
      >
        <fieldset disabled={busy}>
          <div className="iam-pair">
            <label>
              New password
              <input
                type="password"
                aria-label="New password"
                autoComplete="new-password"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
              />
            </label>
            <label>
              Confirm password
              <input
                type="password"
                aria-label="Confirm password"
                autoComplete="new-password"
                value={confirm}
                onChange={(event) => setConfirm(event.target.value)}
              />
            </label>
          </div>
          {confirm !== "" && !matching && (
            <p role="alert">Passwords do not match</p>
          )}
          <div className="iam-actions">
            <Button
              variant="primary"
              type="submit"
              disabled={busy || !matching}
            >
              {busy ? "Resetting…" : "Reset password"}
            </Button>
            <Button variant="quiet" type="button" onClick={requestClose}>
              Cancel
            </Button>
          </div>
        </fieldset>
      </form>
    </Drawer>
  );
}

function EditUser({
  user,
  busy,
  error,
  onClose,
  onSave,
}: {
  user: BoardUser;
  busy: boolean;
  error: string;
  onClose: () => void;
  onSave: (change: { name?: string; enabled?: boolean }) => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const [nameDraft, setName] = useState<string>();
  const [enabledDraft, setEnabled] = useState<boolean>();
  const name = nameDraft ?? user.name;
  const enabled = enabledDraft ?? user.enabled;
  const dirty = name !== user.name || enabled !== user.enabled;
  return (
    <Drawer
      frame={frame}
      title={`Edit ${user.login}`}
      busy={busy}
      dirty={dirty}
      error={error}
      onClose={onClose}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          onSave({
            ...(nameDraft !== undefined ? { name: nameDraft.trim() } : {}),
            ...(enabledDraft !== undefined ? { enabled: enabledDraft } : {}),
          });
        }}
      >
        <fieldset disabled={busy}>
          <label>
            Username
            <input value={user.login} readOnly />
          </label>
          <label>
            Display name
            <input
              aria-label="Display name"
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </label>
          <p className="iam-caption">
            Roles: {rolesLabel(user.roles)} ·{" "}
            <Link to="/iam/assignments">Change in Assignments</Link>
          </p>
          <Checkbox
            className="iam-check"
            checked={enabled}
            onChange={(event) => setEnabled(event.target.checked)}
            label={<>May sign in</>}
          />
          <div className="iam-actions">
            <Button variant="primary" type="submit">
              Save changes
            </Button>
            <Button
              variant="outline"
              onClick={() =>
                frame.current?.dispatchEvent(
                  new Event("cancel", { cancelable: true }),
                )
              }
            >
              Cancel
            </Button>
          </div>
        </fieldset>
      </form>
    </Drawer>
  );
}
