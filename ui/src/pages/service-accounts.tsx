import { Plus } from "@kilantis/sienna/components/icons";
import { Checkbox } from "@kilantis/sienna/components/Checkbox";
import { Table } from "@kilantis/sienna/components/Table";
import { Menu } from "@kilantis/sienna/components/Menu";
import { Status } from "@kilantis/sienna/components/Status";
import { Button } from "@kilantis/sienna/components/Button";
import { useRef, useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useAllowed } from "../shell/permissions";
import { Drawer } from "../parts/drawer";
import { FilterTags } from "../parts/filter-tags";
import type { FilterFieldOption, FilterTag } from "../parts/filter-tags";
import { Pager } from "../parts/pager";
import { usePageCursor } from "../parts/pagination";
import { ActionReport, IamPage, rolesLabel, useAccountAction } from "./iam";
import {
  readSettings,
  createServiceAccount,
  deleteServiceAccount,
  generateServiceKey,
  registerServiceKey,
  revokeServiceKey,
  serviceAccountJWKSURL,
  serviceAccountKeys,
  serviceAccountPage,
  updateServiceAccount,
  type ServiceAccount,
} from "../api/configuration";
import type { Page } from "../api/http";

const serviceAccountFilterFields: FilterFieldOption[] = [
  { key: "name", label: "Name", default: true, placeholder: "Search name…" },
];

export function ServiceAccounts() {
  const [name, setName] = useState("");
  const [size, setSize] = useState(20);
  const page = usePageCursor({ name, size });
  const listed = useQuery({
    queryKey: ["service-accounts", name, page.cursor, size],
    queryFn: () => serviceAccountPage(name, page.cursor, size),
  });
  const can = useAllowed();
  const mayReadSettings = can("get-settings") === true;
  const settings = useQuery({
    queryKey: ["settings"],
    queryFn: readSettings,
    enabled: mayReadSettings,
  });
  const mayCreate = can("create-service-account") === true;
  const mayUpdate = can("update-service-account") === true;
  const mayRemove = can("delete-service-account") === true;
  const cache = useQueryClient();
  const { busy, notice, error, run } = useAccountAction([
    ["service-accounts"],
    ["service-account-keys"],
  ]);
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState("");
  const filterTags: FilterTag[] = name ? [{ field: "name", value: name }] : [];

  const accounts = listed.data?.items ?? [];
  const selected = accounts.find((one) => one.id === editing);

  return (
    <IamPage
      view="service-accounts"
      title="Service accounts"
      action={
        mayCreate && (
          <div className="iam-actions">
            <Button
              variant="quiet"
              aria-expanded={adding}
              onClick={() => setAdding(true)}
            >
              <Plus /> Add a service account
            </Button>
          </div>
        )
      }
    >
      {mayCreate && adding && (
        <AddServiceAccount
          error={error}
          busy={busy}
          onClose={() => setAdding(false)}
          add={(id) =>
            void run("create the service account", async () => {
              await createServiceAccount(id);
              setEditing(id);
              setAdding(false);
              return `${id} was created. Assign roles from Assignments, then generate a key below.`;
            })
          }
        />
      )}

      <FilterTags
        label="Service account filters"
        fields={serviceAccountFilterFields}
        tags={filterTags}
        onChange={(next) =>
          setName(next.find((t) => t.field === "name")?.value ?? "")
        }
      />

      <Table
        caption="Service accounts"
        rows={accounts}
        rowKey={(one) => one.id}
        columns={[
          {
            key: "account",
            header: "Account",
            cell: (one) => (
              <>
                <button
                  className="user-name"
                  onClick={() => setEditing(one.id)}
                >
                  {one.id}
                </button>
                {one.name && (
                  <small className="service-account-name">{one.name}</small>
                )}
              </>
            ),
          },
          {
            key: "roles",
            header: "Roles",
            cell: (one) => rolesLabel(one.roles),
          },
          {
            key: "status",
            header: "Status",
            cell: (one) => (
              <Status tone={one.enabled ? "success" : "neutral"}>
                {one.enabled ? "Active" : "Disabled"}
              </Status>
            ),
          },
        ]}
        onRowActivate={(one) => setEditing(one.id)}
        rowActions={(one) => (
          <Menu
            label={`Actions for ${one.id}`}
            items={[
              {
                key: "open",
                label: "View",
                onSelect: () => setEditing(one.id),
              },
            ]}
          />
        )}
        empty={
          listed.isError
            ? "Could not read the service accounts."
            : listed.isPending
              ? "Loading service accounts…"
              : name
                ? "No service account matches this search."
                : "No service accounts yet."
        }
      />
      <Pager
        page={page.page}
        rowCount={accounts.length}
        next={listed.data?.next}
        size={size}
        onPage={(requested) => page.go(requested, listed.data?.next)}
        onSize={setSize}
      />

      {selected && (
        <Account
          key={selected.id}
          account={selected}
          error={error}
          busy={busy}
          mayUpdate={mayUpdate}
          mayRemove={mayRemove}
          apiURL={settings.data?.apiURL}
          run={run}
          onClose={() => setEditing("")}
          save={(change, onSaved) =>
            void run("update the service account", async () => {
              await updateServiceAccount(selected.id, change);
              // Show the saved values at once, even if the refresh that
              // follows fails; the refresh then confirms them.
              cache.setQueriesData<Page<ServiceAccount>>(
                { queryKey: ["service-accounts"] },
                (listed) =>
                  listed && {
                    ...listed,
                    items: listed.items.map((one) =>
                      one.id === selected.id ? { ...one, ...change } : one,
                    ),
                  },
              );
              onSaved();
              return `${selected.id} was saved.`;
            })
          }
          remove={() =>
            void run("delete the service account", async () => {
              await deleteServiceAccount(selected.id);
              setEditing("");
              return `${selected.id} was removed, with its keys and tokens.`;
            })
          }
        />
      )}

      <ActionReport error={adding || selected ? "" : error} notice={notice} />
    </IamPage>
  );
}

function AddServiceAccount({
  busy,
  error,
  onClose,
  add,
}: {
  busy: boolean;
  error: string;
  onClose: () => void;
  add: (id: string) => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const [id, setId] = useState("");
  const dirty = id !== "";
  function requestClose() {
    frame.current?.dispatchEvent(new Event("cancel", { cancelable: true }));
  }
  return (
    <Drawer
      frame={frame}
      title="Add a service account"
      error={error}
      busy={busy}
      dirty={dirty}
      onClose={onClose}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          add(id.trim());
        }}
      >
        <fieldset disabled={busy}>
          <label>
            Name
            <input
              aria-label="New service account"
              placeholder="ordos"
              value={id}
              onChange={(event) => setId(event.target.value)}
            />
          </label>
          <p className="iam-caption">
            It cannot authenticate until you generate a key below. Grant it
            roles from Assignments.
          </p>
          <div className="iam-actions">
            <Button
              variant="primary"
              type="submit"
              disabled={busy || !id.trim()}
            >
              {busy ? "Adding…" : "Add service account"}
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

function Account({
  account,
  busy,
  error,
  mayUpdate,
  mayRemove,
  apiURL,
  run,
  onClose,
  save,
  remove,
}: {
  account: ServiceAccount;
  busy: boolean;
  error: string;
  mayUpdate: boolean;
  mayRemove: boolean;
  apiURL?: string;
  run: (what: string, doing: () => Promise<string>) => void;
  onClose: () => void;
  save: (
    change: { name?: string; enabled?: boolean },
    onSaved: () => void,
  ) => void;
  remove: () => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  // Fields the user has not edited follow the account as it refreshes, so
  // saving never reverts another administrator's change to them.
  const [nameDraft, setName] = useState<string>();
  const [enabledDraft, setEnabled] = useState<boolean>();
  const mayAssign = useAllowed()("list-iam-bindings");
  const name = nameDraft ?? account.name;
  const enabled = enabledDraft ?? account.enabled;
  const [confirming, setConfirming] = useState(false);
  const [keyDraftDirty, setKeyDraftDirty] = useState(false);
  const dirty =
    keyDraftDirty ||
    (mayUpdate && (name !== account.name || enabled !== account.enabled));
  const removeButton = mayRemove && (
    <Button
      variant="quiet"
      type="button"
      disabled={busy}
      aria-label={`Remove ${account.id}`}
      onClick={() => setConfirming(!confirming)}
    >
      Remove
    </Button>
  );
  function requestClose() {
    frame.current?.dispatchEvent(new Event("cancel", { cancelable: true }));
  }
  return (
    <Drawer
      frame={frame}
      title={account.id}
      error={error}
      busy={busy}
      dirty={dirty}
      onClose={onClose}
    >
      <p className="iam-caption">
        Roles: {rolesLabel(account.roles)}
        {mayAssign && <> · <Link to="/iam/assignments">Change in Assignments</Link></>}
      </p>
      {mayUpdate ? (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            save(
              {
                ...(nameDraft !== undefined
                  ? { name: nameDraft.trim() || account.id }
                  : {}),
                ...(enabledDraft !== undefined ? { enabled: enabledDraft } : {}),
              },
              () => {
                setName(undefined);
                setEnabled(undefined);
                if (!keyDraftDirty) onClose();
              },
            );
          }}
        >
          <fieldset disabled={busy}>
            <div className="iam-pair">
              <label>
                Name
                <input
                  aria-label={`Name of ${account.id}`}
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                />
              </label>
              <Checkbox
                className="iam-check"
                aria-label={`${account.id} may authenticate`}
                checked={enabled}
                onChange={(event) => setEnabled(event.target.checked)}
                label={<>Active</>}
              />
            </div>
            <div className="iam-actions">
              <Button variant="primary" type="submit" disabled={busy}>
                Save account
              </Button>
              <Button variant="quiet" type="button" onClick={requestClose}>
                Cancel
              </Button>
              {removeButton}
            </div>
          </fieldset>
        </form>
      ) : (
        <p className="iam-caption">
          {account.name} · {account.enabled ? "Active" : "Disabled"}
        </p>
      )}
      {!mayUpdate && removeButton}
      {confirming && (
        <p className="iam-actions">
          Remove {account.id}, its keys and the tokens they issued?{" "}
          <Button variant="primary" disabled={busy} onClick={remove}>
            Confirm removal
          </Button>
        </p>
      )}
      <Keys
        account={account.id}
        apiURL={apiURL}
        busy={busy}
        run={run}
        onDirtyChange={setKeyDraftDirty}
      />
    </Drawer>
  );
}

function Keys({
  account,
  apiURL,
  busy,
  run,
  onDirtyChange,
}: {
  account: string;
  onDirtyChange: (dirty: boolean) => void;
  apiURL?: string;
  busy: boolean;
  run: (what: string, doing: () => Promise<string>) => void;
}) {
  const can = useAllowed();
  const mayRead = can("list-service-account-keys") === true;
  const keyQuery = useQuery({
    queryKey: ["service-account-keys", account],
    enabled: mayRead,
    queryFn: () => serviceAccountKeys(account),
  });
  const mayAdd = can("add-service-account-key") === true;
  const mayRevoke = can("delete-service-account-key") === true;
  const [keyId, setKeyId] = useState("");
  const [publicKey, setPublicKey] = useState("");
  const keys = keyQuery.data ?? [];
  return (
    <section className="card iam-detail">
      <h3>Keys</h3>
      <p className="iam-caption">
        Download the credentials once when generating a key. Only its public key
        is stored.
      </p>
      <label>
        JWKS URL
        <input
          aria-label={`JWKS URL for ${account}`}
          value={serviceAccountJWKSURL(account, apiURL)}
          readOnly
          onFocus={(event) => event.target.select()}
        />
      </label>
      {mayAdd && (
        <div className="iam-actions">
          <Button
            variant="quiet"
            disabled={busy}
            onClick={() =>
              void run("generate the key", async () => {
                const generated = await generateServiceKey(account);
                download(
                  `ordos-board-${account}-credentials.json`,
                  JSON.stringify(generated.credentials, null, 2),
                );
                return "Check your downloads and keep the credentials file safe. The private key cannot be retrieved again.";
              })
            }
          >
            Generate key
          </Button>
        </div>
      )}
      {mayAdd && (
        <details>
          <summary>Register an existing public key</summary>
          <label>
            Key ID
            <input
              aria-label="Key ID"
              value={keyId}
              onChange={(event) => {
                setKeyId(event.target.value);
                onDirtyChange(event.target.value !== "" || publicKey !== "");
              }}
              disabled={busy}
            />
          </label>
          <label>
            Ed25519 public key
            <textarea
              aria-label="Ed25519 public key"
              value={publicKey}
              onChange={(event) => {
                setPublicKey(event.target.value);
                onDirtyChange(keyId !== "" || event.target.value !== "");
              }}
              disabled={busy}
            />
          </label>
          <Button
            variant="quiet"
            disabled={busy || !keyId.trim() || !publicKey.trim()}
            onClick={() =>
              void run("register the key", async () => {
                await registerServiceKey(
                  account,
                  keyId.trim(),
                  publicKey.trim(),
                );
                setKeyId("");
                setPublicKey("");
                onDirtyChange(false);
                return `${keyId.trim()} was registered.`;
              })
            }
          >
            Register key
          </Button>
        </details>
      )}
      <ul className="iam-list">
        {keys.map((key) => (
          <li key={key.id}>
            <code>{key.id}</code>
            {mayRevoke && (
              <Button
                variant="quiet"
                disabled={busy}
                aria-label={`Revoke ${key.id}`}
                onClick={() =>
                  void run("revoke the key", async () => {
                    await revokeServiceKey(account, key.id);
                    return "Key and associated access tokens revoked.";
                  })
                }
              >
                Revoke
              </Button>
            )}
          </li>
        ))}
        {keyQuery.isError && (
          <li role="alert">Could not read keys: {keyQuery.error.message}</li>
        )}
        {mayRead &&
          !keyQuery.isPending &&
          !keyQuery.isError &&
          !keys.length && <li className="iam-caption">No keys registered.</li>}
      </ul>
    </section>
  );
}

function download(name: string, content: string): void {
  const url = URL.createObjectURL(
    new Blob([content], { type: "application/json" }),
  );
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}
