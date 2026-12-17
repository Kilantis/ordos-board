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
import { may } from "../api/api";
import { useMay, useSession } from "../shell/queries";
import {
  deleteRole,
  permissions,
  saveRole,
  type PermissionInfo,
  type RoleInfo,
} from "../api/configuration";

export function Roles() {
  const session = useSession();
  if (!session) return null;
  if (!may(session, "iam.roles.list")) {
    return <p role="alert">You do not have permission to view roles.</p>;
  }
  return <RoleCatalog />;
}

function RoleCatalog() {
  const catalog = useRoleCatalog();
  const mayListBindings = useMay("iam.bindings.list");
  const mayUpdate = useMay("iam.roles.update");
  const mayDelete = useMay("iam.roles.delete");
  const { busy, notice, error, run } = useAccountAction([["roles"]]);
  const [adding, setAdding] = useState(false);
  const [viewing, setViewing] = useState<string>();
  const [editing, setEditing] = useState<string>();
  const allRoles = catalog.data ?? [];
  const roleList = allRoles;
  const viewingRole = allRoles.find((one) => one.name === viewing);
  const editingRole = allRoles.find((one) => one.name === editing);

  function remove(role: RoleInfo) {
    if (!window.confirm(`Delete the role ${roleLabel(role.name)}?`)) return;
    void run("delete the role", async () => {
      await deleteRole(role.name);
      setViewing(undefined);
      return `${roleLabel(role.name)} was deleted.`;
    });
  }

  return (
    <IamPage
      view="roles"
      title="Roles"
      related={
        mayListBindings && (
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
            cell: (role) => (
              <button
                type="button"
                className="user-name"
                onClick={() => setViewing(role.name)}
              >
                {roleLabel(role.name)}
              </button>
            ),
          },
          {
            key: "kind",
            header: "Kind",
            cell: (role) => (role.builtin ? "Builtin" : "Custom"),
          },
          {
            key: "permissions",
            header: "Permissions",
            cell: (role) =>
              `${role.permissions.length} permission${role.permissions.length === 1 ? "" : "s"}`,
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
      {viewingRole && (
        <RoleDetail
          role={viewingRole}
          mayUpdate={mayUpdate}
          mayDelete={mayDelete}
          error={error}
          busy={busy}
          onClose={() => setViewing(undefined)}
          onEdit={() => {
            setEditing(viewingRole.name);
            setViewing(undefined);
          }}
          onDelete={() => remove(viewingRole)}
        />
      )}
      {mayUpdate && editingRole && (
        <RoleEditor
          key={editingRole.name}
          existing={editingRole}
          error={error}
          busy={busy}
          onClose={() => setEditing(undefined)}
          save={(name, selected) =>
            void run("save the role", async () => {
              await saveRole(name, selected);
              setEditing(undefined);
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
  role,
  mayUpdate,
  mayDelete,
  busy,
  error,
  onClose,
  onEdit,
  onDelete,
}: {
  role: RoleInfo;
  mayUpdate: boolean;
  mayDelete: boolean;
  busy: boolean;
  error: string;
  onClose: () => void;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const [search, setSearch] = useState("");
  return (
    <Drawer
      frame={frame}
      title={roleLabel(role.name)}
      error={error}
      busy={busy}
      dirty={false}
      onClose={onClose}
    >
      <p className="drawer-caption">
        {role.builtin ? "Builtin, read-only." : "Custom role."}
      </p>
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
      {!role.builtin && (mayUpdate || mayDelete) && (
        <div className="drawer-actions">
          {mayUpdate && (
            <Button variant="quiet" onClick={onEdit}>
              Edit
            </Button>
          )}
          {mayDelete && (
            <Button variant="danger" disabled={busy} onClick={onDelete}>
              Delete
            </Button>
          )}
        </div>
      )}
    </Drawer>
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
