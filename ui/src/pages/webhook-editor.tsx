import { Plus } from "@kilantis/sienna/components/icons";
import { Checkbox } from "@kilantis/sienna/components/Checkbox";
import { Button } from "@kilantis/sienna/components/Button";
import { useState } from "react";
import { useBlocker } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useAllowed } from "../shell/permissions";
import {
  webhooks,
  createWebhook,
  updateWebhook,
  deleteWebhook,
  testWebhook,
  webhookErrors,
  callMethods,
  readSettings,
  processStates,
  type Webhook,
} from "../api/configuration";
import { callYaml, parseCallYaml } from "../api/calls";
import { PageFrame } from "../parts/page-frame";
import { PageActions } from "../shell/page-actions";
import { PresentationSwitch } from "../parts/presentation-switch";
import "./settings.css";
import "./settings-editor.css";
import "./webhook-editor.css";

function newWebhook(address: string): Webhook {
  return {
    id: crypto.randomUUID(),
    name: "New webhook",
    trigger: "topic.message",
    method: "POST",
    endpoint: "",
    authentication: "service",
    audience: address,
    body: "{}",
    enabled: false,
  };
}

function eventLabel(event: string): string {
  const [source, ...action] = event.split(".");
  const names: Record<string, string> = {
    intent: "Intent",
    topic: "Brainstorm",
    roadmap: "Roadmap",
    proof: "Proof",
  };
  return names[source] ? `${names[source]} ${action.join(" ")}` : event;
}

export function Webhooks() {
  const list = useQuery({ queryKey: ["webhooks"], queryFn: webhooks });
  const can = useAllowed();
  const mayReadSettings = can("get-settings") === true;
  const mayReadProcess = can("get-process") === true;
  const settings = useQuery({
    queryKey: ["settings"],
    queryFn: readSettings,
    enabled: mayReadSettings,
  });
  const process = useQuery({
    queryKey: ["process-states"],
    queryFn: processStates,
    enabled: mayReadProcess,
  });
  return (
    <PageFrame page="settings">
      {list.data &&
      (!mayReadSettings || !settings.isPending) &&
      (!mayReadProcess || !process.isPending) ? (
        <Editor
          saved={list.data}
          triggers={settings.data?.triggers ?? []}
          ordosAddress={settings.data?.ordosAddress ?? ""}
          states={process.data?.states ?? []}
        />
      ) : (
        <p>
          {list.isError ? "Could not read the webhooks." : "Reading webhooks…"}
        </p>
      )}
    </PageFrame>
  );
}

function Editor({
  saved,
  triggers,
  ordosAddress,
  states,
}: {
  saved: Webhook[];
  triggers: string[];
  ordosAddress: string;
  states: { key: string; name: string }[];
}) {
  const cache = useQueryClient();
  const can = useAllowed();
  const mayCreate = can("create-webhook") === true;
  const mayUpdate = can("update-webhook") === true;
  const mayDelete = can("delete-webhook") === true;
  const mayTest = can("test-webhook") === true;
  const [selected, setSelected] = useState("");
  const [draft, setDraft] = useState<Webhook>();
  const [isNew, setIsNew] = useState(false);
  // A new webhook is compared with the values it started from.
  const [fresh, setFresh] = useState<Webhook>();
  const mayEdit = isNew ? mayCreate : mayUpdate;
  const [search, setSearch] = useState("");
  const [yaml, setYaml] = useState(false);
  const [source, setSource] = useState("");
  const [invalid, setInvalid] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState("");
  const [testing, setTesting] = useState(false);
  const [values, setValues] = useState({
    "intent.id": "ORD-42",
    "topic.id": "project-direction",
    "comment.id": "comment-example",
    "proof.id": "proof-example",
    message: "Test from ordos-board",
  });

  const allTriggers =
    triggers.length || states.length
      ? [...triggers, ...states.map((s) => s.key)]
      : draft
        ? [draft.trigger]
        : [];
  const original = saved.find((one) => one.id === selected);
  const dirty = draft
    ? JSON.stringify(draft) !== JSON.stringify(original ?? fresh)
    : false;
  const locked = !!invalid || testing || busy;
  useBlocker({
    shouldBlockFn: () =>
      Boolean(
        (dirty || invalid) &&
          !window.confirm("Discard unsaved webhook changes?"),
      ),
    enableBeforeUnload: dirty || Boolean(invalid),
  });

  function triggerLabel(key: string): string {
    const state = states.find((s) => s.key === key);
    return state ? `Enter: ${state.name}` : eventLabel(key);
  }
  function select(id: string, base?: Webhook, created = false) {
    setSelected(id);
    setDraft(base);
    setIsNew(created);
    setFresh(created ? base : undefined);
    setYaml(false);
    setResult("");
    setInvalid("");
  }
  function change(patch: Partial<Webhook>) {
    if (draft) setDraft({ ...draft, ...patch });
    setResult("");
  }
  function exportYaml() {
    if (!draft) return;
    try {
      setSource(callYaml(draft));
      setYaml(true);
    } catch {
      setResult("Fix the JSON body before opening YAML.");
    }
  }
  async function save() {
    if (!draft || !mayEdit || busy || testing || invalid || webhookErrors(draft, allTriggers).length) return;
    setBusy(true);
    setResult("");
    try {
      const savedWebhook = isNew
        ? await createWebhook(draft)
        : await updateWebhook(selected, draft);
      await cache.invalidateQueries({ queryKey: ["webhooks"] });
      select(savedWebhook.id, savedWebhook);
      setResult(isNew ? "Webhook created." : "Webhook saved.");
    } catch (e) {
      setResult(e instanceof Error ? e.message : "Could not save the webhook.");
    } finally {
      setBusy(false);
    }
  }
  async function remove() {
    if (!original || busy) return;
    if (!window.confirm(`Remove “${original.name}”? This cannot be undone.`))
      return;
    setBusy(true);
    try {
      await deleteWebhook(original.id, draft?.etag);
      await cache.invalidateQueries({ queryKey: ["webhooks"] });
      select("");
    } catch (e) {
      setResult(
        e instanceof Error ? e.message : "Could not remove the webhook.",
      );
    } finally {
      setBusy(false);
    }
  }
  async function test() {
    if (!draft || busy || testing || dirty || invalid || isNew || !mayTest) return;
    setTesting(true);
    setResult("");
    try {
      const delivery = await testWebhook(draft.id, {
        intent: values["intent.id"],
        topic: values["topic.id"],
        comment: values["comment.id"],
        proof: values["proof.id"],
        message: values.message,
      });
      const accepted = delivery.status >= 200 && delivery.status < 300;
      setResult(
        delivery.problem
          ? `No answer · ${delivery.elapsedMs} ms · ${delivery.problem}`
          : `HTTP ${delivery.status} · ${delivery.elapsedMs} ms · ${
              accepted ? "Request accepted" : "Request rejected"
            }`,
      );
    } catch (e) {
      setResult(
        e instanceof TypeError
          ? "Request failed. Check the endpoint and server connection."
          : e instanceof Error
            ? e.message
            : "Request failed.",
      );
    } finally {
      setTesting(false);
    }
  }

  const term = search.trim().toLowerCase();
  const listed = term
    ? saved.filter((c) =>
        `${c.name} ${c.trigger} ${triggerLabel(c.trigger)} ${c.endpoint} ${c.method}`
          .toLowerCase()
          .includes(term),
      )
    : saved;

  if (!draft)
    return (
      <>
        {mayCreate && (
          <PageActions>
            <Button
              variant="quiet"
              type="submit"
              onClick={() => {
                setSearch("");
                select(crypto.randomUUID(), newWebhook(ordosAddress), true);
              }}
            >
              <Plus /> Add webhook
            </Button>
          </PageActions>
        )}
        <div className="webhooks">
          {result && (
            <p className="webhook-status" role="status">
              {result}
            </p>
          )}
          {(saved.length > 6 || search) && (
            <div className="webhooks-search">
              <input
                type="search"
                aria-label="Search webhooks"
                placeholder="Search webhooks"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
              <span className="webhooks-count">
                {listed.length} of {saved.length}
              </span>
            </div>
          )}
          <nav className="webhook-list" aria-label="Configured webhooks">
            {listed.map((c) => (
              <button
                key={c.id}
                className="webhook-row"
                onClick={() => select(c.id, c)}
              >
                <span className="webhook-row-main">
                  <span className="webhook-row-name">{c.name}</span>
                  <span className="webhook-row-sub">
                    {triggerLabel(c.trigger)} · {c.endpoint}
                  </span>
                </span>
                <span className="webhook-row-meta">
                  <span className="webhook-method">{c.method}</span>
                  <span
                    className={
                      c.enabled ? "webhook-state--on" : "webhook-state"
                    }
                  >
                    {c.enabled ? "Enabled" : "Disabled"}
                  </span>
                </span>
              </button>
            ))}
            {listed.length === 0 && (
              <p className="webhook-empty">
                {saved.length === 0
                  ? "No webhooks configured yet."
                  : "No webhook matches this search."}
              </p>
            )}
          </nav>
        </div>
      </>
    );
  return (
    <div className="settings-detail webhooks">
      <div className="webhook-detail-bar">
        <Button
          variant="quiet"
          type="submit"
          disabled={locked}
          onClick={() => {
            if (!dirty || window.confirm("Discard unsaved webhook changes?")) select("");
          }}
        >
          Back to webhooks
        </Button>
        <h2 title={draft.name}>{draft.name || "Untitled webhook"}</h2>
        <div className="webhook-detail-actions">
          <PageActions>
            <PresentationSwitch
              label="Webhook view"
              yaml={yaml}
              standardDisabled={locked}
              yamlDisabled={testing}
              onStandard={() => setYaml(false)}
              onYaml={() => {
                if (!yaml) exportYaml();
              }}
            />
          </PageActions>
          <Button
            variant="quiet"
            type="submit"
            disabled={testing}
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(
                  yaml ? source : callYaml(draft),
                );
                setResult("YAML copied.");
              } catch {
                if (!yaml) exportYaml();
                setResult("Select the YAML and copy it manually.");
              }
            }}
          >
            Copy YAML
          </Button>
          {mayDelete && !isNew && (
            <Button
              variant="quiet"
              type="submit"
              disabled={locked}
              onClick={() => void remove()}
            >
              Remove webhook
            </Button>
          )}
        </div>
      </div>
      {invalid && (
        <div className="webhook-invalid" role="alert">
          <span>{invalid}</span>
          <Button
            variant="quiet"
            type="submit"
            onClick={() => {
              try {
                setSource(callYaml(draft));
                setInvalid("");
              } catch {
                setResult("Fix the JSON body before resetting YAML.");
              }
            }}
          >
            Reset YAML
          </Button>
        </div>
      )}
      {yaml ? (
        <label>
          Webhook YAML
          <textarea
            className="yaml-editor"
            aria-label="Webhook YAML"
            rows={18}
            value={source}
            spellCheck={false}
            disabled={testing || busy}
            readOnly={!mayEdit}
            onChange={(e) => {
              setSource(e.target.value);
              try {
                const next = parseCallYaml(e.target.value, draft);
                change(next);
                setInvalid("");
              } catch (error) {
                setInvalid(
                  error instanceof Error ? error.message : "Invalid YAML",
                );
              }
            }}
          />
        </label>
      ) : (
        <fieldset
          className="settings-fields"
          disabled={testing || busy || !mayEdit}
        >
          <div className="settings-pair">
            <label>
              Webhook name
              <input
                value={draft.name}
                onChange={(e) => change({ name: e.target.value })}
              />
            </label>
            <label>
              Trigger
              <input
                value={draft.trigger}
                list="webhook-triggers"
                onChange={(e) => change({ trigger: e.target.value })}
              />
              <datalist id="webhook-triggers">
                {triggers.map((event) => (
                  <option key={event} value={event}>
                    {eventLabel(event)}
                  </option>
                ))}
                {states.map((s) => (
                  <option key={s.key} value={s.key}>
                    Enter: {s.name}
                  </option>
                ))}
              </datalist>
            </label>
          </div>
          <div className="endpoint-row">
            <label>
              Method
              <select
                aria-label="Method"
                value={draft.method}
                onChange={(e) => change({ method: e.target.value })}
              >
                {callMethods.map((m) => (
                  <option key={m}>{m}</option>
                ))}
              </select>
            </label>
            <label>
              Endpoint
              <input
                type="url"
                value={draft.endpoint}
                onChange={(e) => change({ endpoint: e.target.value })}
              />
            </label>
          </div>
          <label>
            Authentication
            <select
              value={draft.authentication}
              onChange={(e) =>
                change({
                  authentication: e.target.value as Webhook["authentication"],
                  audience: e.target.value === "none" ? undefined : (draft.audience || ordosAddress),
                })
              }
            >
              <option value="service">
                Signed token · Ed25519 service account
              </option>
              <option value="federation">
                Federated token · signed here, verified at the audience
              </option>
              <option value="none">None</option>
            </select>
          </label>
          {draft.authentication !== "none" && (
            <label>
              API audience
              <input
                value={draft.audience ?? ordosAddress}
                onChange={(e) => change({ audience: e.target.value })}
              />
            </label>
          )}
          <label>
            JSON body
            <textarea
              rows={5}
              spellCheck={false}
              value={draft.body}
              onChange={(e) => change({ body: e.target.value })}
            />
          </label>
          <Checkbox
            className="settings-check"
            checked={draft.enabled}
            onChange={(e) => change({ enabled: e.target.checked })}
            label={<>Enabled for this trigger</>}
          />
        </fieldset>
      )}
      <details className="webhook-test">
        <summary>Test request</summary>
        <p className="settings-caption">
          Sends this webhook to its endpoint now, a real request, even if the
          trigger is disabled.
        </p>
        <div className="settings-pair">
          {Object.entries(values).map(([k, v]) => (
            <label key={k}>
              {`{{${k}}}`}
              <input
                disabled={testing}
                value={v}
                onChange={(e) => setValues({ ...values, [k]: e.target.value })}
              />
            </label>
          ))}
        </div>
        {(dirty || isNew) && (
          <p className="settings-caption">
            Save this webhook before testing it.
          </p>
        )}
        <div className="webhook-test-actions">
          <Button
            variant="primary"
            type="submit"
            disabled={
              testing || busy ||
              dirty ||
              isNew ||
              !mayTest ||
              !!invalid ||
              webhookErrors(draft, allTriggers).length > 0
            }
            onClick={() => void test()}
          >
            {testing ? "Testing…" : "Test webhook"}
          </Button>
        </div>
      </details>
      {mayEdit && (
        <PageActions>
          <div className="settings-save">
            <span role="status">
              {result ||
                (dirty || isNew ? "Unsaved changes" : "All changes saved")}
            </span>
            {!isNew && (
              <Button
                variant="quiet"
                type="submit"
                disabled={(!dirty && !invalid) || busy || testing}
                onClick={() => select(selected, original)}
              >
                Discard
              </Button>
            )}
            <Button
              variant="primary"
              type="submit"
              disabled={
                (!dirty && !isNew) ||
                busy || testing ||
                !!invalid ||
                webhookErrors(draft, allTriggers).length > 0
              }
              onClick={() => void save()}
            >
              {busy ? "Saving…" : isNew ? "Create webhook" : "Save webhook"}
            </Button>
          </div>
        </PageActions>
      )}
      <p role="status" className="webhook-status">
        {!mayEdit ? result : ""}
      </p>
    </div>
  );
}
