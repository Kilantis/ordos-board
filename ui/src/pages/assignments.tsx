import { Plus } from "@kilantis/sienna/components/icons";
import { Properties } from "@kilantis/sienna/components/Properties";
import { Table } from "@kilantis/sienna/components/Table";
import { Menu } from "@kilantis/sienna/components/Menu";
import { Button } from "@kilantis/sienna/components/Button";
import { useRef, useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { useAllowed } from "../shell/permissions";
import { Drawer } from "../parts/drawer";
import { FilterTags } from "../parts/filter-tags";
import type { FilterFieldOption, FilterTag } from "../parts/filter-tags";
import { Pager } from "../parts/pager";
import { usePageCursor } from "../parts/pagination";
import {
  ActionReport,
  IamPage,
  RoleMultiSelect,
  roleLabel,
  rolesLabel,
  useAccountAction,
  useRoleCatalog,
} from "./iam";
import {
  bindingsPage,
  deletePrincipalBindings,
  federations,
  principalString,
  grantPrincipalRoles,
  updatePrincipalRoles,
  type Binding,
  type BoardRole,
  type Federation,
} from "../api/configuration";

function kindLabel(kind: Binding["kind"]): string {
  return kind === "user"
    ? "User"
    : kind === "service"
      ? "Service account"
      : "Federation";
}

// fed:<federation>:<attribute>:<value>, cut on its first three colons; the
// value is the literal remainder and may contain colons or slashes.
function principalDescription(
  one: Pick<Binding, "kind" | "principal">,
  names: Map<string, string>,
): string {
  if (one.kind === "service") return one.principal.slice("sa:".length);
  if (one.kind !== "federation") return one.principal;
  const parts = one.principal.split(":");
  const id = parts[1] ?? "";
  const name = names.get(id) ?? id;
  return `${name} (${parts[2] ?? ""}=${parts.slice(3).join(":")})`;
}

export function Assignments() {
  const [principal, setPrincipal] = useState("");
  const [role, setRole] = useState("");
  const [size, setSize] = useState(20);
  const page = usePageCursor({ principal, role, size });
  const can = useAllowed();
  const mayList = can("list-iam-bindings") === true;
  // Choosing roles needs their list.
  const mayCreate =
    can("patch-principal-roles", "set-principal-roles", "list-roles") === true;
  const mayUpdate = can("patch-principal-roles", "list-roles") === true;
  const mayDelete = can("delete-principal-bindings") === true;
  const catalog = useRoleCatalog();
  const mayReadFederations = can("list-federations") === true;
  const federationList = useQuery({
    queryKey: ["federations", "all"],
    queryFn: () => federations(),
    enabled: mayReadFederations,
  });
  const federationNames = new Map(
    (federationList.data ?? []).map((one) => [one.id, one.name || one.id]),
  );
  const list = useQuery({
    queryKey: ["iam-bindings", principal, role, page.cursor, size],
    queryFn: () => bindingsPage(principal, role, page.cursor, size),
    enabled: mayList,
  });
  const { busy, notice, error, run } = useAccountAction([
    ["iam-bindings"],
    ["users"],
    ["service-accounts"],
  ]);
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<string>();
  const items = list.data?.items ?? [];
  const assignmentFilterFields: FilterFieldOption[] = [
    {
      key: "principal",
      label: "Principal",
      default: true,
      placeholder: "principal:value",
    },
    {
      key: "role",
      label: "Role",
      options: (catalog.data ?? []).map((one) => ({
        value: one.name,
        label: roleLabel(one.name),
      })),
    },
  ];
  const filterTags: FilterTag[] = [
    ...(principal ? [{ field: "principal", value: principal }] : []),
    ...(role ? [{ field: "role", value: role }] : []),
  ];
  const open = mayUpdate
    ? items.find((one) => one.principal === editing)
    : undefined;

  return (
    <IamPage
      view="assignments"
      title="IAM"
      related={
        can("list-roles") === true && (
          <Link className="ds-button ds-button--quiet" to="/iam/roles">
            View permissions
          </Link>
        )
      }
      action={
        mayCreate && (
          <div className="iam-actions">
            <Button
              variant="quiet"
              aria-expanded={adding}
              onClick={() => setAdding(true)}
            >
              <Plus /> Add role assignment
            </Button>
          </div>
        )
      }
    >
      {list.isError && <p role="alert">Could not load the bindings.</p>}
      <FilterTags
        label="Assignment filters"
        fields={assignmentFilterFields}
        tags={filterTags}
        onChange={(next) => {
          setPrincipal(next.find((t) => t.field === "principal")?.value ?? "");
          setRole(next.find((t) => t.field === "role")?.value ?? "");
        }}
      />
      <Table
        caption="Role assignments"
        rows={items}
        rowKey={(one) => one.principal}
        columns={[
          {
            key: "principal",
            header: "Principal",
            cell: (one) =>
              mayUpdate ? (
                <button
                  className="user-name"
                  aria-label={`Change the role for ${one.principal}`}
                  onClick={() => setEditing(one.principal)}
                >
                  {principalDescription(one, federationNames)}
                </button>
              ) : (
                principalDescription(one, federationNames)
              ),
          },
          {
            key: "kind",
            header: "Type",
            secondary: true,
            cell: (one) => kindLabel(one.kind),
          },
          {
            key: "roles",
            header: "Roles",
            cell: (one) =>
              one.roles.length ? (
                <ul className="ds-role-list">
                  {one.roles.map((role) => (
                    <li key={role}>{rolesLabel([role])}</li>
                  ))}
                </ul>
              ) : (
                "No role"
              ),
          },
        ]}
        onRowActivate={
          mayUpdate ? (one) => setEditing(one.principal) : undefined
        }
        rowActions={(one) =>
          mayUpdate || (mayDelete && one.kind === "federation") ? (
            <Menu
              label={`Actions for ${one.principal}`}
              items={[
                ...(mayUpdate
                  ? [
                      {
                        key: "edit",
                        label: "Edit roles",
                        disabled: busy,
                        onSelect: () => setEditing(one.principal),
                      },
                    ]
                  : []),
                ...(mayDelete && one.kind === "federation"
                  ? [
                      {
                        key: "remove",
                        label: "Remove binding",
                        disabled: busy,
                        danger: true,
                        onSelect: () => {
                          if (
                            !window.confirm(
                              `Remove the binding for ${one.principal}?`,
                            )
                          )
                            return;
                          void run("remove the binding", async () => {
                            await deletePrincipalBindings(one.principal);
                            return `${one.principal} was removed.`;
                          });
                        },
                      },
                    ]
                  : []),
              ]}
            />
          ) : null
        }
        empty={
          !list.isError
            ? !mayList
              ? "You cannot list bindings on this board."
              : list.isPending
                ? "Reading the bindings…"
                : "No role assignment matches these filters."
            : undefined
        }
      />
      <Pager
        page={page.page}
        next={list.data?.next}
        size={size}
        onPage={(requested) => page.go(requested, list.data?.next)}
        onSize={setSize}
      />

      {mayCreate && adding && (
        <AddBinding
          error={error}
          busy={busy}
          onClose={() => setAdding(false)}
          add={(principal, roles) =>
            void run("create the binding", async () => {
              const saved = await grantPrincipalRoles(principal, roles);
              setAdding(false);
              return `${principal} now holds ${rolesLabel(saved.roles)}.`;
            })
          }
        />
      )}
      {open && (
        <AssignRole
          key={open.principal}
          binding={open}
          error={error}
          busy={busy}
          onClose={() => setEditing(undefined)}
          save={(add, remove) =>
            void run("change the roles", async () => {
              const saved = await updatePrincipalRoles(
                open.principal,
                add,
                remove,
              );
              setEditing(undefined);
              return `${open.principal} now holds ${saved.roles.length ? rolesLabel(saved.roles) : "no role"}.`;
            })
          }
        />
      )}

      <ActionReport error={adding || open ? "" : error} notice={notice} />
    </IamPage>
  );
}

function AssignRole({
  binding,
  busy,
  error,
  onClose,
  save,
}: {
  binding: Binding;
  busy: boolean;
  error: string;
  onClose: () => void;
  save: (add: BoardRole[], remove: BoardRole[]) => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const [original] = useState(binding.roles);
  const [roles, setRoles] = useState<BoardRole[]>(original);
  const dirty =
    JSON.stringify([...roles].sort()) !== JSON.stringify([...original].sort());
  return (
    <Drawer
      frame={frame}
      title="Edit access"
      error={error}
      busy={busy}
      dirty={dirty}
      onClose={onClose}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          save(
            roles.filter((role) => !original.includes(role)),
            original.filter((role) => !roles.includes(role)),
          );
        }}
      >
        <fieldset disabled={busy}>
          <Properties
            columns={1}
            items={[
              { label: "Principal", value: binding.principal },
              { label: "Type", value: kindLabel(binding.kind) },
            ]}
          />
          <RoleMultiSelect label="Roles" values={roles} onChange={setRoles} />
          <div className="drawer-actions">
            <Button variant="primary" type="submit" disabled={busy || !dirty}>
              {busy ? "Saving…" : "Save roles"}
            </Button>
            <Button
              variant="quiet"
              type="button"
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

function AddBinding({
  busy,
  error,
  onClose,
  add,
}: {
  busy: boolean;
  error: string;
  onClose: () => void;
  add: (principal: string, roles: BoardRole[]) => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const can = useAllowed();
  const mayReadFederations = can("list-federations") === true;
  const federationList = useQuery({
    enabled: mayReadFederations,
    queryKey: ["federations"],
    queryFn: () => federations(),
  });
  const [kind, setKind] = useState<Binding["kind"]>("user");
  const [id, setId] = useState("");
  const [federationID, setFederationID] = useState("");
  const [attribute, setAttribute] = useState("");
  // Claim values are matched exactly, including whitespace.
  const [value, setValue] = useState("");
  const [roles, setRoles] = useState<BoardRole[]>([]);
  const chosen = (federationList.data ?? []).find(
    (one: Federation) => one.id === federationID,
  );
  const reserved = /^(sa|fed):/.test(id.trim());
  const principal =
    kind === "federation"
      ? federationID && attribute && value
        ? principalString("federation", federationID, { attribute, value })
        : ""
      : id.trim() && !reserved
        ? principalString(kind, id.trim())
        : "";
  const dirty =
    id !== "" || federationID !== "" || value !== "" || roles.length > 0;
  function requestClose(): void {
    frame.current?.dispatchEvent(new Event("cancel", { cancelable: true }));
  }
  return (
    <Drawer
      frame={frame}
      title="Add role assignment"
      error={error}
      busy={busy}
      dirty={dirty}
      onClose={onClose}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (principal && roles.length) add(principal, roles);
        }}
      >
        <fieldset disabled={busy}>
          <label>
            Kind
            <select
              aria-label="Principal kind"
              value={kind}
              onChange={(event) =>
                setKind(event.target.value as Binding["kind"])
              }
            >
              <option value="user">User</option>
              <option value="service">Service account</option>
              {mayReadFederations && <option value="federation">Federation</option>}
            </select>
          </label>
          {kind === "federation" ? (
            <>
              <label>
                Federation
                <select
                  aria-label="Federation"
                  value={federationID}
                  onChange={(event) => {
                    setFederationID(event.target.value);
                    setAttribute("");
                    setValue("");
                  }}
                >
                  <option value="">Choose a federation</option>
                  {(federationList.data ?? []).map((one: Federation) => (
                    <option key={one.id} value={one.id}>
                      {one.name || one.id}
                    </option>
                  ))}
                </select>
              </label>
              <p className="drawer-caption">
                Match an attribute exactly. Use &quot;subject&quot; to grant
                access to one identity.
              </p>
              <div className="iam-pair">
                <label>
                  Attribute
                  <select
                    aria-label="Attribute"
                    value={attribute}
                    onChange={(event) => setAttribute(event.target.value)}
                  >
                    <option value="">Choose an attribute</option>
                    <option value="subject">subject</option>
                    {(chosen?.attributes ?? []).map((one) => (
                      <option key={one.name} value={one.name}>
                        {one.name}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  Value
                  <input
                    aria-label="Attribute value"
                    value={value}
                    onChange={(event) => setValue(event.target.value)}
                  />
                </label>
              </div>
            </>
          ) : (
            <label>
              {kind === "user" ? "User login" : "Service account id"}
              <input
                aria-label={
                  kind === "user"
                    ? "New binding user login"
                    : "New binding service account id"
                }
                value={id}
                onChange={(event) => setId(event.target.value)}
              />
              {reserved && <span role="alert">Choose the principal kind and enter the ID without a prefix.</span>}
            </label>
          )}
          <RoleMultiSelect
            label="New binding roles"
            values={roles}
            onChange={setRoles}
          />
          <div className="drawer-actions">
            <Button
              variant="primary"
              type="submit"
              disabled={busy || !principal || !roles.length}
            >
              {busy ? "Adding…" : "Add role assignment"}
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
