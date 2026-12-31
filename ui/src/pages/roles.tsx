import { Plus } from "@kilantis/sienna/components/icons";
import { Checkbox } from "@kilantis/sienna/components/Checkbox";
import { Button } from "@kilantis/sienna/components/Button";
import { Table } from "@kilantis/sienna/components/Table";
import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Drawer } from "../parts/drawer";
import {
  ActionReport,
  IamPage,
  roleLabel,
  useAccountAction,
  useRoleCatalog,
} from "./iam";
import { useAllowed } from "../shell/permissions";
import {
  deleteRole,
  permissions,
  role as readRole,
  saveRole,
  type PermissionInfo,
  type RoleInfo,
  type RoleSummary,
} from "../api/configuration";

type LoadedRole = Awaited<ReturnType<typeof readRole>>;

export function Roles() {
  const catalog = useRoleCatalog();
  const can = useAllowed();
  const mayUpdate = can("save-role") === true;
  const mayDelete = can("delete-role") === true;
  const mayRead = can("get-role") === true;
  const { busy, notice, error, run } = useAccountAction([["roles"]]);
  const [adding, setAdding] = useState(false);
  const [viewing, setViewing] = useState<string>();
  const [editingRole, setEditingRole] = useState<LoadedRole>();
  const roleList = catalog.data ?? [];
  const viewingRole = roleList.find((one) => one.name === viewing);

  function remove(role: LoadedRole) {
    if (!window.confirm(`Delete the role ${roleLabel(role.name)}?`)) return;
    void run("delete the role", async () => {
      await deleteRole(role.name, role.etag);
      setViewing(undefined);
      return `${roleLabel(role.name)} was deleted.`;
    });
  }

  return (
    <IamPage
      view="roles"
      title="Roles"
      related={
        can("list-iam-bindings") === true && (
          <Link className="ds-button ds-button--quiet" to="/iam/assignments">
            Assign roles
          </Link>
        )
      }
      action={
        mayUpdate && (
          <div className="iam-actions">
            <Button
              variant="quiet"
              aria-expanded={adding}
              onClick={() => setAdding(true)}
            >
              <Plus /> Add a role
            </Button>
          </div>
        )
      }
    >
      {catalog.isError && <p role="alert">Could not read the roles.</p>}
      <Table
        rows={roleList}
        rowKey={(role) => role.name}
        columns={[
          {
            key: "name",
            header: "Role",
            cell: (role) =>
              mayRead ? (
                <button
                  type="button"
                  className="user-name"
                  onClick={() => setViewing(role.name)}
                >
                  {roleLabel(role.name)}
                </button>
              ) : (
                roleLabel(role.name)
              ),
          },
          {
            key: "kind",
            header: "Kind",
            cell: (role) => (role.builtin ? "Builtin" : "Custom"),
          },
        ]}
      />
      {!roleList.length && !catalog.isError && (
        <p className="iam-caption">
          {catalog.isPending ? "Reading the roles…" : "This board has no role."}
        </p>
      )}

      {mayUpdate && adding && (
        <RoleEditor
          error={error}
          busy={busy}
          onClose={() => setAdding(false)}
          save={(name, selected) =>
            void run("create the role", async () => {
              await saveRole(name, selected);
              setAdding(false);
              return `${name} was created.`;
            })
          }
        />
      )}
      {mayRead && viewingRole && (
        <RoleDetail
          summary={viewingRole}
          mayUpdate={mayUpdate}
          mayDelete={mayDelete}
          error={error}
          busy={busy}
          onClose={() => setViewing(undefined)}
          onEdit={(role) => {
            setEditingRole(role);
            setViewing(undefined);
          }}
          onDelete={remove}
        />
      )}
      {mayRead && mayUpdate && editingRole && (
        <RoleEditor
          key={editingRole.name}
          existing={editingRole}
          error={error}
          busy={busy}
          onClose={() => setEditingRole(undefined)}
          save={(name, selected) =>
            void run("save the role", async () => {
              await saveRole(name, selected, editingRole.etag);
              setEditingRole(undefined);
              return `${roleLabel(name)} was saved.`;
            })
          }
        />
      )}

      <ActionReport
        error={adding || viewingRole || editingRole ? "" : error}
        notice={notice}
      />
    </IamPage>
  );
}

function RoleDetail({
  summary,
  mayUpdate,
  mayDelete,
  busy,
  error,
  onClose,
  onEdit,
  onDelete,
}: {
  summary: RoleSummary;
  mayUpdate: boolean;
  mayDelete: boolean;
  busy: boolean;
  error: string;
  onClose: () => void;
  onEdit: (role: LoadedRole) => void;
  onDelete: (role: LoadedRole) => void;
}) {
  const opened = useQuery({
    queryKey: ["roles", summary.name],
    queryFn: () => readRole(summary.name),
    staleTime: 0,
  });
  // Only a successful read since opening can seed the editor.
  const role =
    opened.isFetchedAfterMount && opened.isSuccess ? opened.data : undefined;
  const frame = useRef<HTMLDialogElement>(null);
  const [search, setSearch] = useState("");
  return (
    <Drawer
      frame={frame}
      title={roleLabel(summary.name)}
      error={error}
      busy={busy}
      dirty={false}
      onClose={onClose}
    >
      <p className="drawer-caption">
        {summary.builtin ? "Builtin, read-only." : "Custom role."}
      </p>
      {opened.isError && <p role="alert">Could not read this role.</p>}
      {!role && !opened.isError && (
        <p className="drawer-caption">Reading the role…</p>
      )}
      {role && (
        <RolePermissions role={role} search={search} setSearch={setSearch} />
      )}
      {!summary.builtin && ((mayUpdate && role) || mayDelete) && (
        <div className="drawer-actions">
          {mayUpdate && role && (
            <Button variant="quiet" onClick={() => onEdit(role)}>
              Edit
            </Button>
          )}
          {mayDelete && role && (
            <Button variant="danger" disabled={busy} onClick={() => onDelete(role)}>
              Delete
            </Button>
          )}
        </div>
      )}
    </Drawer>
  );
}

function RolePermissions({
  role,
  search,
  setSearch,
}: {
  role: RoleInfo;
  search: string;
  setSearch: (search: string) => void;
}) {
  return (
    <>
      <label>
        Search permissions
        <input
          type="search"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
      </label>
      <ul className="iam-list">
        {role.permissions
          .filter((permission) =>
            permission.toLowerCase().includes(search.toLowerCase()),
          )
          .map((permission) => (
            <li key={permission}>
              <code>{permission}</code>
            </li>
          ))}
        {role.permissions.length > 0 &&
          !role.permissions.some((permission) =>
            permission.toLowerCase().includes(search.toLowerCase()),
          ) && (
            <li className="iam-caption">No permission matches this search.</li>
          )}
        {!role.permissions.length && (
          <li className="iam-caption">This role grants no permission.</li>
        )}
      </ul>
    </>
  );
}

function RoleEditor({
  existing,
  busy,
  error,
  onClose,
  save,
}: {
  existing?: RoleInfo;
  busy: boolean;
  error: string;
  onClose: () => void;
  save: (name: string, permissions: string[]) => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const catalog = useQuery({ queryKey: ["permissions"], queryFn: permissions });
  const [name, setName] = useState(existing?.name ?? "");
  const [selected, setSelected] = useState<string[]>(
    existing?.permissions ?? [],
  );
  const [search, setSearch] = useState("");
  const initial = existing?.permissions ?? [];
  const dirty =
    name !== (existing?.name ?? "") ||
    JSON.stringify([...selected].sort()) !==
      JSON.stringify([...initial].sort());
  const term = search.trim().toLowerCase();
  const available = (catalog.data ?? []).filter(
    (one: PermissionInfo) =>
      !term ||
      one.name.toLowerCase().includes(term) ||
      one.description.toLowerCase().includes(term),
  );
  function toggle(permission: string) {
    setSelected((current) =>
      current.includes(permission)
        ? current.filter((one) => one !== permission)
        : [...current, permission],
    );
  }
  function requestClose(): void {
    frame.current?.dispatchEvent(new Event("cancel", { cancelable: true }));
  }
  return (
    <Drawer
      frame={frame}
      title={existing ? `Edit ${roleLabel(existing.name)}` : "Add a role"}
      error={error}
      busy={busy}
      dirty={dirty}
      onClose={onClose}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (!busy && !catalog.isPending && !catalog.isError)
            save(name.trim(), selected);
        }}
      >
        <fieldset disabled={busy}>
          <label>
            Name
            {existing ? (
              <p className="drawer-caption">{existing.name}</p>
            ) : (
              <input
                aria-label="New role name"
                value={name}
                onChange={(event) => setName(event.target.value)}
              />
            )}
          </label>
          <label>
            Search permissions
            <input
              type="search"
              aria-label="Search permissions"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
          </label>
          <div className="role-permission-picker" aria-label="Permissions">
            {available.map((permission: PermissionInfo) => (
              <Checkbox
                className="role-permission-row"
                key={permission.name}
                checked={selected.includes(permission.name)}
                onChange={() => toggle(permission.name)}
                label={
                  <>
                    <span>
                      <code>{permission.name}</code>
                      <small>{permission.description}</small>
                    </span>
                  </>
                }
              />
            ))}
            {catalog.isError && (
              <p role="alert">
                Could not read permissions. Close and reopen this form to retry.
              </p>
            )}
            {catalog.isPending && (
              <p className="drawer-caption">Reading permissions…</p>
            )}
            {catalog.data && !available.length && (
              <p className="drawer-caption">
                No permission matches this search.
              </p>
            )}
          </div>
          <div className="drawer-actions">
            <Button
              variant="primary"
              type="submit"
              disabled={
                busy || !name.trim() || catalog.isPending || catalog.isError
              }
            >
              {busy ? "Saving…" : existing ? "Save role" : "Add role"}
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
