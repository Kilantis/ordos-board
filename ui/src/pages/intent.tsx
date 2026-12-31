import { MarkdownText } from "../parts/markdown";
import { IntentEditor, type IntentDraft } from "../parts/intent-editor";
import { Button } from "@kilantis/sienna/components/Button";
import { formatTime } from "../format";
import { RecordedData } from "./step";
import { errorMessage } from "../api/errors";
import { StatusSelect } from "../parts/status-select";
import { PageTabs } from "../parts/page-tabs";
import { useEffect, useState } from "react";
import { useMediaQuery } from "../shell/use-media-query";
import type { ReactElement } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useQueryClient } from "@tanstack/react-query";
import {
  comment,
  deleteComment,
  closeIntent,
  dependOn,
  intent,
  move,
  reopenIntent,
  editComment,
  removeDependency,
  writeIntent,
} from "../api/api";
import type {
  ApiResult,
  Intent as IntentData,
  DocumentSection,
} from "../api/api";
import { useApiQuery } from "../shell/queries";
import { useAllowed } from "../shell/permissions";
import { stateName, allStates, useProcessDefinition } from "../process";
import { Conversation } from "../parts/conversation";
import { markThreadRead } from "../api/reading";
import { IntentProofs } from "./intent-proofs";
import { DiscussionPanel } from "../parts/discussion-panel";
import { PageActions } from "../shell/page-actions";
import "./intent.css";
export function OneIntent({
  named,
  tab: requestedTab = "intent",
}: {
  named: string;
  tab?: "intent" | "proof";
}): ReactElement {
  const can = useAllowed();
  const dependencies = can("list-intent-dependencies") === true;
  const comments = can("list-intent-comments") === true;
  const proof = can("get-intent-proof") === true;
  const tab = proof ? requestedTab : "intent";
  const answer = useApiQuery(["intent", named, dependencies, comments], () =>
    intent(named, { dependencies, comments }),
  );
  const processDefinition = useProcessDefinition();
  const cache = useQueryClient();
  const go = useNavigate();
  const compact = useMediaQuery("(max-width: 1100px)");
  const [showComments, setShowComments] = useState(!compact);
  useEffect(() => {
    if (compact) setShowComments(false);
  }, [compact]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const mayMove = can("transition-intent", "get-process") === true;
  const mayClose = can("close-intent") === true;
  const mayReopen = can("open-intent") === true;
  const mayWrite = can("patch-intent") === true;
  const mayEdit = can("edit-intent-comment") === true;
  const mayErase = can("delete-intent-comment") === true;
  const mayMarkRead = can("mark-intent-notifications-read") === true;
  // Keep the version and draft mounted across background refreshes.
  const [editing, setEditing] = useState<IntentData>();
  const writing = editing !== undefined;
  const intentData = answer.data?.ok ? answer.data.value : editing;
  const closed = intentData?.closed ?? false;
  /** rewrite saves what the intent says. Its state and place do not change. */
  async function rewrite(draft: IntentDraft) {
    if (busy || !editing || closed || !mayWrite) return;
    setBusy(true);
    setError("");
    const written = await writeIntent(named, {
      ...draft,
      etag: editing.etag,
      // Preserve exact JSON numbers when only the summary changed.
      document: JSON.stringify(draft.document) === JSON.stringify(editing.document)
        ? undefined
        : draft.document,
    });
    setBusy(false);
    if (!written.ok) {
      setError(written.error.code === "PRECONDITION_FAILED"
        ? "The intent changed. Copy your edits before reloading the latest version."
        : errorMessage(written.error));
      return;
    }
    setEditing(undefined);
    await cache.invalidateQueries();
  }

  /** Close or reopen without changing the workflow state. */
  async function toggleClosed() {
    if (busy) return;
    setBusy(true);
    setError("");
    const done = closed ? await reopenIntent(named) : await closeIntent(named);
    setBusy(false);
    if (!done.ok) {
      setError(errorMessage(done.error));
      return;
    }
    await cache.invalidateQueries();
  }

  async function changeState(to: string) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const response = await move(named, to, intentData?.state);
      if (!response.ok) throw Error(errorMessage(response.error));
      await cache.invalidateQueries();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not change status.");
    } finally {
      setBusy(false);
    }
  }
  if (!intentData)
    return (
      <div className="page">
        <p>
          {answer.data && !answer.data.ok
            ? errorMessage(answer.data.error)
            : "Reading intent…"}
        </p>
        <Link to="/roadmap">Roadmap</Link>
      </div>
    );
  const all = allStates(processDefinition);
  return (
    <div
      className="page unified-intent"
      data-page="intent"
      data-comments-open={comments && showComments}
    >
      <div className="left">
        {closed && (
          <p className="muted">Closed intent. Reopen it before editing.</p>
        )}
        <div className="intent-heading">
          <div>
            <span className="id">{intentData.intent}</span>
            <span className="intent-title-separator" aria-hidden="true">
              –
            </span>
            <h1>{intentData.title}</h1>
          </div>
          {(closed || !mayMove) && (
            <span className="intent-state">
              {stateName(processDefinition, intentData.state)}
            </span>
          )}
        </div>
        {(!writing || closed) && (
          <PageActions>
            {!closed && mayMove && (
              <StatusSelect
                label="Change status"
                value={intentData.state}
                disabled={busy}
                options={[
                  ...(!all.some((s) => s.key === intentData.state)
                    ? [
                        {
                          value: intentData.state,
                          label: stateName(processDefinition, intentData.state),
                          disabled: true,
                        },
                      ]
                    : []),
                  ...all.map((s) => ({
                    value: s.key,
                    label: s.name,
                  })),
                ]}
                onChange={(value) => void changeState(value)}
              />
            )}
            {mayWrite && !closed && (
              <Button
                variant="quiet"
                type="submit"
                disabled={busy}
                onClick={() => {
                  setEditing(intentData);
                  if (compact) setShowComments(false);
                  setError("");
                }}
              >
                Edit
              </Button>
            )}
            {(closed ? mayReopen : mayClose) && (
              <Button
                variant="quiet"
                type="submit"
                disabled={busy}
                onClick={() => void toggleClosed()}
              >
                {closed ? "Reopen" : "Close"}
              </Button>
            )}
          </PageActions>
        )}
        {editing && (
          <IntentEditor
            initial={editing}
            readOnly={closed || !mayWrite}
            busy={busy}
            save={(draft) => void rewrite(draft)}
            cancel={() => {
              setEditing(undefined);
              setError("");
            }}
          />
        )}
        {error && <p role="alert">{error}</p>}
        {intentData.steps.length > 0 && (
          <details className="intent-run">
            <summary>Execution details</summary>
            {intentData.progress && (
              <p>Current step · {intentData.progress.step}</p>
            )}
            <Link
              className="text-link"
              to="/runs/$intent"
              params={{ intent: named }}
            >
              Open execution →
            </Link>
            {intentData.branch && <p>Branch · {intentData.branch}</p>}
            {intentData.request && <p>Merge request · {intentData.request}</p>}
            <ol>
              {intentData.steps.map((step) => (
                <li key={step.step}>
                  <span>{step.step}</span>
                  <small>{step.status}</small>
                </li>
              ))}
            </ol>
          </details>
        )}

        {!writing && (
          <>
            <PageTabs
              label="Intent documents"
              className="document-tabs"
              value={tab}
              items={(["intent", "proof"] as const)
                .filter((t) => t === "intent" || proof)
                .map((t) => ({
                  value: t,
                  id: "document-tab-" + t,
                  panel: "document-panel",
                  label: t === "intent" ? "Intent" : "Proof",
                }))}
              onChange={(t) =>
                void go({
                  to: "/intents/$intent",
                  params: { intent: named },
                  search: { tab: t },
                  replace: true,
                })
              }
            />

            <div
              id="document-panel"
              role="tabpanel"
              aria-labelledby={`document-tab-${tab}`}
            >
              {tab === "intent" ? (
                <div className="intent-document">
                  <div className="document-body">
                    <Digest intentData={intentData} />
                    {dependencies && (
                      <Dependencies closed={closed} intentData={intentData} />
                    )}
                    <Document intentData={intentData} />
                  </div>
                </div>
              ) : (
                <IntentProofs intent={named} exists={intentData.proof} />
              )}
            </div>
          </>
        )}
      </div>
      {comments && (
        <DiscussionPanel
          id="intent-comments"
          className="right"
          open={showComments}
          onToggle={() => setShowComments(!showComments)}
        >
          <Conversation
            about="intents"
            key={named}
            thread={named}
            title="Comments"
            messages={intentData.conversation}
            resourceID={intentData.intent}
            previousComments={intentData.previousComments}
            unread={intentData.unread}
            acknowledge={mayMarkRead ? () => markThreadRead(named) : undefined}
            edit={
              mayEdit
                ? async (comment, text) => {
                    const done = await editComment(
                      { about: "intents", id: named },
                      comment,
                      text,
                    );
                    if (!done.ok) throw Error(errorMessage(done.error));
                  }
                : undefined
            }
            remove={
              mayErase
                ? async (comment) => {
                    const done = await deleteComment(
                      { about: "intents", id: named },
                      comment,
                    );
                    if (!done.ok) throw Error(errorMessage(done.error));
                  }
                : undefined
            }
            send={async (body, files) => {
              const result = await comment(
                named,
                body,
                files,
                tab === "proof" ? intentData.recording : undefined,
              );
              if (!result.ok) throw Error(errorMessage(result.error));
            }}
            note="Shared by the intent and its recorded proof."
          />
        </DiscussionPanel>
      )}
    </div>
  );
}

function Digest({
  intentData,
}: {
  intentData: IntentData;
}): ReactElement | null {
  const summary = intentData.short || intentData.want;
  if (
    !summary &&
    intentData.points.length === 0 &&
    intentData.facts.length === 0
  )
    return null;
  return (
    <div className="digest" id="intent-summary">
      <h2>Summary</h2>
      {summary && <p>{summary}</p>}
      <ul>
        {intentData.points.map((point) => (
          <li key={point.title}>
            <b>{point.title}</b> — {point.body}
          </li>
        ))}
      </ul>
      {intentData.facts.length > 0 && (
        <dl className="intent-facts">
          {intentData.facts.map((fact, index) => (
            <div key={index}>
              <dt>{fact.label}</dt>
              <dd>{fact.value}</dd>
            </div>
          ))}
        </dl>
      )}
    </div>
  );
}

/** Display dependencies in both directions; edit this intent's dependencies. */
function Dependencies({
  intentData,
  closed,
}: {
  intentData: IntentData;
  closed: boolean;
}) {
  const cache = useQueryClient();
  const can = useAllowed();
  const mayLink = can("patch-intent") === true;
  const mayUnlink = can("patch-intent") === true;
  const [after, setAfter] = useState("");
  const [adding, setAdding] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function change(doing: () => Promise<ApiResult<void>>) {
    if (busy) return;
    setBusy(true);
    setError("");
    const done = await doing();
    setBusy(false);
    if (!done.ok) {
      setError(errorMessage(done.error));
      return;
    }
    setAfter("");
    setAdding(false);
    await cache.invalidateQueries();
  }

  return (
    <div className="dependency-lines" id="intent-dependencies">
      <div>
        <b>Depends on</b>
        <div className="dependency-values">
          {intentData.dependencies.length
            ? intentData.dependencies.map((one) => (
                <span className="dependency" key={one.intent}>
                  <Link
                    to="/intents/$intent"
                    params={{ intent: one.intent }}
                    title={one.title}
                  >
                    {one.intent} · {one.title}
                  </Link>
                  {mayUnlink && !closed && (
                    <button
                      className="text-link"
                      aria-label={`Stop depending on ${one.intent}`}
                      disabled={busy}
                      onClick={() =>
                        void change(() =>
                          removeDependency(intentData.intent, one.intent),
                        )
                      }
                    >
                      ×
                    </button>
                  )}
                </span>
              ))
            : "—"}
          {mayLink && !closed && !adding && (
            <Button variant="quiet" onClick={() => setAdding(true)}>
              Add dependency
            </Button>
          )}
          {mayLink && !closed && adding && (
            <form
              className="dependency-form"
              onSubmit={(event) => {
                event.preventDefault();
                if (after.trim())
                  void change(() => dependOn(intentData.intent, after.trim()));
              }}
            >
              <input
                className="find dependency-add"
                aria-label="Comes after"
                placeholder="Intent ID"
                value={after}
                disabled={busy}
                onChange={(event) => setAfter(event.target.value)}
              />
              <Button
                type="submit"
                variant="outline"
                disabled={busy || !after.trim()}
              >
                Add dependency
              </Button>
              <Button variant="quiet" onClick={() => setAdding(false)}>
                Cancel
              </Button>
            </form>
          )}
        </div>
      </div>
      <div>
        <b>Needed by</b>
        <span>
          {intentData.dependents.length
            ? intentData.dependents.map((one) => (
                <Link
                  key={one.intent}
                  to="/intents/$intent"
                  params={{ intent: one.intent }}
                  title={one.title}
                >
                  {one.intent} · {one.title}
                </Link>
              ))
            : "—"}
        </span>
      </div>
      {error !== "" && <p role="alert">{error}</p>}
    </div>
  );
}

/** Render document sections in their recorded order. */
function Document({
  intentData,
}: {
  intentData: IntentData;
}): ReactElement | null {
  if (
    !intentData.document.length &&
    !intentData.writtenBy &&
    !intentData.published
  )
    return null;
  return (
    <div className="doc">
      <div className="doc__h">
        <span className="doc__hk">The intent</span>
        {(intentData.writtenBy || intentData.published) && (
          <span className="doc__hk" style={{ marginLeft: "auto" }}>
            {[
              intentData.writtenBy && `Written by ${intentData.writtenBy}`,
              intentData.published &&
                `Published ${formatTime(intentData.published)}`,
            ]
              .filter(Boolean)
              .join(" · ")}
          </span>
        )}
      </div>
      {intentData.document.map((section, i) => (
        <Section
          key={section.title}
          written={section}
          id={"intent-section-" + i}
        />
      ))}
    </div>
  );
}

/** Highlight unresolved questions without depending on section titles. */
function Section({
  written,
  id,
}: {
  written: DocumentSection;
  id: string;
}): ReactElement {
  const content = (
    <>
      <span className={written.open ? "open__k" : "doc__k"}>{written.title}</span>
      {written.body !== undefined && <MarkdownText>{written.body}</MarkdownText>}
      {written.data !== undefined && <RecordedData value={written.data} />}
      {written.items !== undefined && (
        <ul className="crit">
          {written.items.map((item, index) => (
            <li key={index}><MarkdownText>{item}</MarkdownText></li>
          ))}
        </ul>
      )}
    </>
  );
  return (
    <div className="doc__s" id={id}>
      {written.open ? <div className="open">{content}</div> : content}
    </div>
  );
}
