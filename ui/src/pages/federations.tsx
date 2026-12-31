import { Properties } from "@kilantis/sienna/components/Properties";
import { Checkbox } from "@kilantis/sienna/components/Checkbox";
import { Table } from "@kilantis/sienna/components/Table";
import { Menu } from "@kilantis/sienna/components/Menu";
import { Button } from "@kilantis/sienna/components/Button";
import { useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Drawer } from "../parts/drawer";
import { ActionReport, IamPage, useAccountAction } from "./iam";
import { useAllowed } from "../shell/permissions";
import { FilterTags } from "../parts/filter-tags";
import type { FilterFieldOption, FilterTag } from "../parts/filter-tags";
import { Pager } from "../parts/pager";
import { usePageCursor } from "../parts/pagination";
import { ApiFailure } from "../api/http";
import {
  createFederation,
  deleteFederation,
  federationPage,
  readFederation,
  updateFederation,
  type Federation,
  type FederationAttribute,
  type FederationDraft,
} from "../api/configuration";

const federationFilterFields: FilterFieldOption[] = [
  {
    key: "name",
    label: "Name",
    default: true,
    placeholder: "name:value",
  },
];

export function Federations() {
  const [name, setName] = useState("");
  const [size, setSize] = useState(20);
  const page = usePageCursor({ name, size });
  const can = useAllowed();
  const mayList = can("list-federations") === true;
  const mayCreate = can("create-federation") === true;
  const mayUpdate = can("get-federation", "update-federation") === true;
  const mayDelete = can("delete-federation") === true;
  const list = useQuery({
    queryKey: ["federations", name, page.cursor, size],
    queryFn: () => federationPage(name, page.cursor, size),
    enabled: mayList,
  });
  const cache = useQueryClient();
  const { busy, notice, error, run } = useAccountAction([
    ["federations"],
    ["federation-version"],
    ["iam-bindings"],
  ]);
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<string>();
  // Saving replaces the version an edit started from, so the editor reads it
  // with its ETag rather than from the list.
  const version = useQuery({
    queryKey: ["federation-version", editing],
    queryFn: () => readFederation(editing ?? ""),
    enabled: editing !== undefined && mayUpdate,
  });
  const items = list.data?.items ?? [];
  const filterTags: FilterTag[] = name ? [{ field: "name", value: name }] : [];
  const open = items.find((one) => one.id === editing);

  return (
    <IamPage
      view="federations"
      title="Identity federations"
      action={
        mayCreate && (
          <div className="iam-actions">
            <Button
              variant="quiet"
              aria-expanded={adding}
              onClick={() => setAdding(true)}
            >
              Add a federation
            </Button>
          </div>
        )
      }
    >
      {list.isError && <p role="alert">Could not read the federations.</p>}
      <FilterTags
        label="Federation filters"
        fields={federationFilterFields}
        tags={filterTags}
        onChange={(next) =>
          setName(next.find((t) => t.field === "name")?.value ?? "")
        }
      />
      <Table
        caption="Federations"
        rows={items}
        rowKey={(one) => one.id}
        columns={[
          {
            key: "name",
            header: "Federation",
            cell: (one) => (
              <button className="user-name" onClick={() => setEditing(one.id)}>
                {one.name || one.id}
              </button>
            ),
          },
          {
            key: "issuer",
            header: "Issuer",
            secondary: true,
            cell: (one) => one.issuer,
          },
          {
            key: "status",
            header: "Status",
            cell: (one) => (one.enabled ? "Enabled" : "Disabled"),
          },
        ]}
        onRowActivate={(one) => setEditing(one.id)}
        rowActions={
          mayUpdate
            ? (one) => (
                <Menu
                  label={`Actions for ${one.name || one.id}`}
                  items={[
                    {
                      key: "view",
                      label: "View",
                      onSelect: () => setEditing(one.id),
                    },
                  ]}
                />
              )
            : undefined
        }
        empty={
          !list.isError
            ? !mayList
              ? "You cannot read federations on this board."
              : list.isPending
                ? "Reading the federations…"
                : name
                  ? "No federation matches this filter."
                  : "This board trusts no external identity provider yet."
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
        <FederationEditor
          error={error}
          busy={busy}
          onClose={() => setAdding(false)}
          save={(draft) =>
            void run("trust the federation", async () => {
              await createFederation(draft);
              setAdding(false);
              return `${draft.name || draft.id} is now trusted.`;
            })
          }
        />
      )}
      {open && (
        <FederationEditor
          key={open.id}
          existing={version.data?.federation ?? open}
          version={version.isError ? undefined : version.data}
          versionError={version.isError}
          mayUpdate={mayUpdate}
          error={error}
          busy={busy}
          mayDelete={mayDelete}
          onClose={() => setEditing(undefined)}
          save={(draft, etag) =>
            void run("save the federation", async () => {
              try {
                await updateFederation(draft, etag);
              } catch (thrown) {
                if (
                  thrown instanceof ApiFailure &&
                  thrown.code === "PRECONDITION_FAILED"
                ) {
                  await cache.invalidateQueries({
                    queryKey: ["federation-version", draft.id],
                  });
                  throw Error(
                    "Someone else changed this federation since you started editing it. Close it and open it again to see their changes.",
                  );
                }
                throw thrown;
              }
              setEditing(undefined);
              return `${draft.name || draft.id} was saved.`;
            })
          }
          remove={() => {
            if (
              !window.confirm(
                `Delete ${open.name || open.id}? Every grant under it is deleted with it.`,
              )
            )
              return;
            void run("delete the federation", async () => {
              await deleteFederation(open.id);
              setEditing(undefined);
              return `${open.name || open.id} was deleted, with every grant under it.`;
            });
          }}
        />
      )}

      <ActionReport error={adding || open ? "" : error} notice={notice} />
    </IamPage>
  );
}

interface Draft {
  id: string;
  name: string;
  issuer: string;
  discoveryURL: string;
  audiences: string[];
  caBundle: string;
  attributes: FederationAttribute[];
  subject: string;
  enabled: boolean;
}

function draftOf(existing?: Federation): Draft {
  return {
    id: existing?.id ?? "",
    name: existing?.name ?? "",
    issuer: existing?.issuer ?? "",
    discoveryURL: existing?.discoveryURL ?? "",
    audiences: existing?.audiences ?? [],
    caBundle: existing?.caBundle ?? "",
    attributes: existing?.attributes ?? [],
    subject: existing?.subject.value ?? "{{sub}}",
    enabled: existing?.enabled ?? true,
  };
}

function FederationEditor({
  existing,
  version,
  versionError = false,
  busy,
  error,
  mayDelete,
  mayUpdate = true,
  onClose,
  save,
  remove,
}: {
  existing?: Federation;
  /** The stored version an edit starts from, with the ETag its save names. */
  version?: { federation: Federation; etag: string };
  versionError?: boolean;
  busy: boolean;
  error: string;
  mayDelete?: boolean;
  mayUpdate?: boolean;
  onClose: () => void;
  save: (draft: FederationDraft, etag: string) => void;
  remove?: () => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  // What the edit started from; a new federation is edited at once.
  const [start, setStart] = useState<{ draft: Draft; etag: string }>();
  const [draft, setDraft] = useState<Draft>(draftOf(existing));
  const [audienceInput, setAudienceInput] = useState("");
  const startedFrom = existing ? start : { draft: draftOf(), etag: "" };
  // Losing the update permission returns an open edit to the read-only view.
  const editing = startedFrom !== undefined && (!existing || mayUpdate);
  const incomplete = draft.attributes.some((one) => !one.name.trim() || !one.value);
  const dirty =
    editing &&
    (audienceInput !== "" ||
      JSON.stringify(draft) !== JSON.stringify(startedFrom.draft));
  function startEditing() {
    if (!version) return;
    const initial = draftOf(version.federation);
    setStart({ draft: initial, etag: version.etag });
    setDraft(initial);
    setAudienceInput("");
  }
  function update(patch: Partial<Draft>) {
    setDraft((current) => ({ ...current, ...patch }));
  }
  function requestClose(): void {
    frame.current?.dispatchEvent(new Event("cancel", { cancelable: true }));
  }
  function addAudience() {
    const value = audienceInput.trim();
    if (!value || draft.audiences.includes(value)) return;
    update({ audiences: [...draft.audiences, value] });
    setAudienceInput("");
  }
  return (
    <Drawer
      frame={frame}
      title={existing ? existing.name || existing.id : "Add a federation"}
      error={error}
      busy={busy}
      dirty={dirty}
      onClose={onClose}
    >
      {!editing && existing ? (
        <div className="ds-detail">
          <Properties
            columns={1}
            items={[
              { label: "Identifier", value: existing.id },
              {
                label: "Status",
                value: existing.enabled ? "Enabled" : "Disabled",
              },
              { label: "Issuer", value: existing.issuer },
              {
                label: "Discovery URL",
                value: existing.discoveryURL || "Issuer discovery",
              },
              {
                label: "Audiences",
                value: existing.audiences.join(", ") || "None",
              },
              {
                label: "Identity template",
                value: <code>{existing.subject.value}</code>,
              },
            ]}
          />
          <h3>Attributes</h3>
          {existing.attributes.length ? (
            <Properties
              columns={1}
              items={existing.attributes.map((one) => ({
                label: one.name,
                value: <code>{one.value}</code>,
              }))}
            />
          ) : (
            <p>No attributes.</p>
          )}
          {existing.caBundle && (
            <details>
              <summary>Trusted CA bundle</summary>
              <pre className="ds-code">{existing.caBundle}</pre>
            </details>
          )}
          {mayUpdate && versionError && (
            <p role="alert">Could not read this federation to edit it.</p>
          )}
          <div className="drawer-actions">
            {mayUpdate && (
              <Button
                variant="primary"
                disabled={!version}
                onClick={startEditing}
              >
                Edit federation
              </Button>
            )}
            {mayDelete && (
              <Button variant="danger" disabled={busy} onClick={remove}>
                Delete federation
              </Button>
            )}
          </div>
        </div>
      ) : (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (incomplete) return;
            const typed = audienceInput.trim();
            const audiences =
              typed && !draft.audiences.includes(typed)
                ? [...draft.audiences, typed]
                : draft.audiences;
            save(
              {
                id: draft.id.trim(),
                name: draft.name.trim() || undefined,
                issuer: draft.issuer.trim(),
                discoveryURL: draft.discoveryURL.trim() || undefined,
                audiences,
                caBundle: draft.caBundle.trim() || undefined,
                // Names are slugs and may be trimmed; a template renders a
                // value matched literally, so it is sent exactly as typed.
                attributes: draft.attributes.map((one) => ({ name: one.name.trim(), value: one.value })),
                subject: { value: draft.subject },
                enabled: draft.enabled,
              },
              startedFrom?.etag ?? "",
            );
          }}
        >
          <fieldset disabled={busy}>
            <div className="iam-pair">
              <label>
                Identifier
                {existing ? (
                  <p className="drawer-caption">{existing.id}</p>
                ) : (
                  <input
                    aria-label="Federation identifier"
                    value={draft.id}
                    onChange={(event) => update({ id: event.target.value })}
                  />
                )}
              </label>
              <label>
                Display name
                <input
                  aria-label="Federation name"
                  placeholder={draft.id || "Optional"}
                  value={draft.name}
                  onChange={(event) => update({ name: event.target.value })}
                />
              </label>
            </div>
            <label>
              Issuer (https://)
              <input
                aria-label="Issuer"
                type="url"
                value={draft.issuer}
                onChange={(event) => update({ issuer: event.target.value })}
              />
            </label>
            <label>
              Discovery URL
              <input
                aria-label="Discovery URL"
                type="url"
                placeholder="Derived from the issuer when left blank"
                value={draft.discoveryURL}
                onChange={(event) =>
                  update({ discoveryURL: event.target.value })
                }
              />
            </label>

            <label>
              Audiences
              <div className="iam-pair">
                <input
                  aria-label="Add an audience"
                  value={audienceInput}
                  onChange={(event) => setAudienceInput(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === "Enter") {
                      event.preventDefault();
                      addAudience();
                    }
                  }}
                />
                <Button variant="quiet" type="button" onClick={addAudience}>
                  Add audience
                </Button>
              </div>
            </label>
            <ul className="iam-list">
              {draft.audiences.map((one) => (
                <li key={one}>
                  <code>{one}</code>
                  <Button
                    variant="quiet"
                    type="button"
                    aria-label={`Remove audience ${one}`}
                    onClick={() =>
                      update({
                        audiences: draft.audiences.filter((a) => a !== one),
                      })
                    }
                  >
                    Remove
                  </Button>
                </li>
              ))}
            </ul>

            <label>
              Identity template
              <input
                aria-label="Identity template"
                placeholder="{{sub}}"
                value={draft.subject}
                onChange={(event) => update({ subject: event.target.value })}
              />
            </label>
            <p className="drawer-caption">
              What tells two callers of this federation apart, rendered from the
              verified claims: {"{{sub}}"}, or {"{{repository}}:{{ref}}"}. A
              claim that is missing or is not a string, number or boolean
              rejects the token. Bindings can require it under the name
              &quot;subject&quot;.
            </p>
            <p className="drawer-caption">
              Attributes render other values a binding can require. Text outside
              the braces is literal; a nested claim is a path,{" "}
              {"{{actor/login}}"}.
            </p>
            {draft.attributes.map((one, index) => (
              <div className="iam-pair" key={index}>
                <label>
                  Attribute name
                  <input
                    aria-label={`Attribute ${index + 1} name`}
                    value={one.name}
                    onChange={(event) =>
                      update({
                        attributes: draft.attributes.map((a, i) =>
                          i === index ? { ...a, name: event.target.value } : a,
                        ),
                      })
                    }
                  />
                </label>
                <label>
                  Value template
                  <input
                    aria-label={`Attribute ${index + 1} value`}
                    placeholder="{{repository}}:{{ref}}"
                    value={one.value}
                    onChange={(event) =>
                      update({
                        attributes: draft.attributes.map((a, i) =>
                          i === index ? { ...a, value: event.target.value } : a,
                        ),
                      })
                    }
                  />
                </label>
                <Button
                  variant="quiet"
                  type="button"
                  aria-label={`Remove attribute ${index + 1}`}
                  onClick={() =>
                    update({
                      attributes: draft.attributes.filter(
                        (_, i) => i !== index,
                      ),
                    })
                  }
                >
                  Remove
                </Button>
              </div>
            ))}
            <Button
              variant="quiet"
              type="button"
              onClick={() =>
                update({
                  attributes: [...draft.attributes, { name: "", value: "" }],
                })
              }
            >
              Add an attribute
            </Button>

            {incomplete && <p role="alert">Complete or remove each attribute before saving.</p>}
            <details>
              <summary>CA bundle (advanced)</summary>
              <label>
                PEM-encoded certificates
                <textarea
                  aria-label="CA bundle"
                  rows={4}
                  value={draft.caBundle}
                  onChange={(event) => update({ caBundle: event.target.value })}
                />
              </label>
            </details>

            <Checkbox
              className="iam-check"
              checked={draft.enabled}
              onChange={(event) => update({ enabled: event.target.checked })}
              label={<>Enabled</>}
            />

            <div className="drawer-actions">
              <Button
                variant="primary"
                type="submit"
                disabled={busy || incomplete || !draft.id.trim() || !draft.issuer.trim()}
              >
                {busy
                  ? "Saving…"
                  : existing
                    ? "Save federation"
                    : "Add federation"}
              </Button>
              <Button variant="quiet" type="button" onClick={requestClose}>
                Cancel
              </Button>
              {existing && mayDelete && (
                <Button
                  variant="quiet"
                  type="button"
                  disabled={busy}
                  onClick={remove}
                >
                  Delete
                </Button>
              )}
            </div>
          </fieldset>
        </form>
      )}
    </Drawer>
  );
}
