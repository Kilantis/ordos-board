import { PageHeader } from "@kilantis/sienna/components/PageHeader";
import { usePageCursor } from "../parts/pagination";
import { Pager } from "../parts/pager";
import { FilterTags } from "../parts/filter-tags";
import type { FilterFieldOption, FilterTag } from "../parts/filter-tags";
import { PageFrame } from "../parts/page-frame";
import { useState } from "react";
import type { ReactElement, ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { Status } from "@kilantis/sienna/components/Status";
import type { StatusTone } from "@kilantis/sienna/components/Status";
import {
  activity,
  runs,
  ordosRuns,
  intent,
  processDefinition as readProcessDefinition,
} from "../api/api";
import type { Intent, OrdosRun, RunSummary } from "../api/api";
import { errorMessage } from "../api/errors";
import { useProcessDefinition } from "../process";
import { formatDuration, formatElapsed, formatTime } from "../format";
import { Note } from "../parts/note";
import { State } from "../parts/pill";
import { useApiQuery } from "../shell/queries";
import "./explore.css";

export type ExplorePage = "activity" | "runs";
export function Explore({
  page,
  named,
}: {
  page: ExplorePage;
  named?: string;
}): ReactElement {
  if (named) return <ExecutionPage named={named} />;
  return <Browse key={page} view={page} />;
}

function Browse({ view }: { view: ExplorePage }): ReactElement {
  return view === "activity" ? <ActivityBrowse /> : <RunsBrowse />;
}

function ExecutionPage({ named }: { named: string }) {
  const answer = useApiQuery(["intent", named], () => intent(named));
  return (
    <PageFrame page="explore" view="runs">
      {!answer.data && <Note>Reading execution.</Note>}
      {answer.data && !answer.data.ok && (
        <Note error>{errorMessage(answer.data.error)}</Note>
      )}
      {answer.data?.ok && <Execution one={answer.data.value} />}
    </PageFrame>
  );
}

function Empty({ children }: { children: ReactNode }): ReactElement {
  return <div className="explore-empty">{children}</div>;
}

function ActivityBrowse(): ReactElement {
  const [size, setSize] = useState(20);
  const pagination = usePageCursor({ size });
  const query = { cursor: pagination.cursor, size };
  const answer = useApiQuery(["activity", query], () => activity(query));
  const page = answer.data?.ok ? answer.data.value : undefined;
  const items = page?.items ?? [];
  const setPage = (requested: number) => pagination.go(requested, page?.next);
  return (
    <PageFrame page="explore" view="activity">
      {answer.data && !answer.data.ok && (
        <Note error>{errorMessage(answer.data.error)}</Note>
      )}
      <p className="muted">
        Notification feed · {items.length} entries on this page
      </p>
      <div className="timeline">
        {items.map((item) => (
          <article key={item.id} className="timeline-entry">
            <span className="timeline-dot" aria-hidden="true" />
            <div className="entry-meta">
              <b>{item.kind}</b>
              <time dateTime={item.at}>{formatTime(item.at)}</time>
            </div>
            <p>{item.summary}</p>
            {item.intent && (
              <Link
                className="intent-link"
                to="/intents/$intent"
                params={{ intent: item.intent }}
              >
                <span className="id">{item.intent}</span>
              </Link>
            )}
          </article>
        ))}
        {page && !items.length && <Empty>No activity recorded yet.</Empty>}
      </div>
      {!answer.data && <Note>Reading the project.</Note>}
      <Pager
        page={pagination.page}
        next={page?.next}
        rowCount={page ? items.length : undefined}
        size={size}
        onPage={setPage}
        onSize={(value) => {
          setSize(value);
          setPage(1);
        }}
      />
    </PageFrame>
  );
}

const runsFilterFields: FilterFieldOption[] = [
  {
    key: "search",
    label: "Search",
    default: true,
    placeholder: "Search runs…",
  },
];

function RunsBrowse(): ReactElement {
  const [size, setSize] = useState(20);
  const [search, setSearch] = useState("");
  const pagination = usePageCursor({ size, search });
  const query = { cursor: pagination.cursor, size, search };
  const answer = useApiQuery(["runs", query], () => runs(query));
  const processDefinitionAnswer = useApiQuery(
    ["process"],
    readProcessDefinition,
  );
  const processDefinition = useProcessDefinition();
  const page = answer.data?.ok ? answer.data.value : undefined;
  const rows = page?.items ?? [];
  const setPage = (requested: number) => pagination.go(requested, page?.next);
  const tags: FilterTag[] = search ? [{ field: "search", value: search }] : [];
  return (
    <PageFrame page="explore" view="runs">
      {answer.data && !answer.data.ok && (
        <Note error>{errorMessage(answer.data.error)}</Note>
      )}
      {processDefinitionAnswer.data && !processDefinitionAnswer.data.ok && (
        <Note error>{errorMessage(processDefinitionAnswer.data.error)}</Note>
      )}
      <OrdosRunsSection />
      <div className="section-heading">
        <h2>Reported runs</h2>
      </div>
      <div className="explore-toolbar">
        <FilterTags
          label="Run filters"
          fields={runsFilterFields}
          tags={tags}
          onChange={(next) => {
            setSearch(next.find((t) => t.field === "search")?.value ?? "");
            setPage(1);
          }}
        />
      </div>
      <div className="card">
        {rows.map((one) => (
          <RunRow
            key={one.intent}
            one={one}
            processDefinition={processDefinition}
          />
        ))}
        {page && !rows.length && (
          <Empty>
            {search ? "No runs match this search." : "No runs recorded yet."}
          </Empty>
        )}
      </div>
      {!answer.data && <Note>Reading the project.</Note>}
      <Pager
        page={pagination.page}
        next={page?.next}
        rowCount={page ? rows.length : undefined}
        size={size}
        onPage={setPage}
        onSize={(value) => {
          setSize(value);
          setPage(1);
        }}
      />
    </PageFrame>
  );
}

/** The runs ordos is executing now, read from ordos on every refresh. */
function OrdosRunsSection(): ReactElement {
  const answer = useApiQuery(["ordos-runs"], ordosRuns);
  const live = answer.data?.ok ? answer.data.value : undefined;
  const items = live?.items ?? [];
  return (
    <section className="ordos-runs" aria-labelledby="ordos-runs-heading">
      <div className="section-heading">
        <h2 id="ordos-runs-heading">Running in ordos</h2>
        {live && !live.problem && (
          <span className="muted">
            {items.length} active · read {formatTime(live.updatedAt)}
          </span>
        )}
      </div>
      {!answer.data && <Note>Reading ordos.</Note>}
      {answer.data && !answer.data.ok && (
        <Note error>{errorMessage(answer.data.error)}</Note>
      )}
      {live?.problem && <Note>{`ordos cannot be read: ${live.problem}`}</Note>}
      {live && !live.problem && (
        <div className="card">
          {items.map((run) => (
            <OrdosRunRow key={run.id} run={run} />
          ))}
          {!items.length && <Empty>Nothing is running in ordos.</Empty>}
        </div>
      )}
      {live?.truncated && (
        <Note>More intents have active runs than one reading shows.</Note>
      )}
    </section>
  );
}

const ordosTones: Record<OrdosRun["state"], StatusTone> = {
  running: "running",
  queued: "waiting",
  paused: "neutral",
};

function OrdosRunRow({ run }: { run: OrdosRun }): ReactElement {
  const done = run.steps.filter((step) => step.state === "done").length;
  return (
    <article className="ordos-run" aria-label={`Run ${run.id}`}>
      <div>
        <div className="execution-title">
          {run.intent ? (
            <Link
              className="intent-link"
              to="/intents/$intent"
              params={{ intent: run.intent }}
            >
              <span className="id">{run.intent}</span>
              <span aria-hidden="true">–</span>
              <h3>{run.title}</h3>
            </Link>
          ) : (
            <span className="id">intent/{run.element}</span>
          )}
        </div>
        <p>
          {run.workflow}
          {run.step && ` · ${run.step}`}
        </p>
      </div>
      <Status tone={ordosTones[run.state]}>{run.state}</Status>
      <div className="execution-progress">
        {run.steps.length > 0 ? (
          <>
            <span>
              {done} / {run.steps.length} steps done
            </span>
            <progress value={done} max={run.steps.length} />
          </>
        ) : (
          <span>Not started</span>
        )}
      </div>
      <span className="muted">
        {run.state === "queued" ? "waiting" : "for"} {formatElapsed(run.since)}
      </span>
      <a
        className="text-link"
        href={run.url}
        target="_blank"
        rel="noreferrer"
        aria-label={`Open ${run.id} in ordos`}
      >
        ordos ↗
      </a>
    </article>
  );
}

function RunRow({
  one,
  processDefinition,
}: {
  one: RunSummary;
  processDefinition: ReturnType<typeof useProcessDefinition>;
}): ReactElement {
  const complete = one.steps.filter((step) => step.status === "done").length;
  return (
    <Link
      className="execution-row"
      to="/runs/$intent"
      params={{ intent: one.intent }}
      aria-label={`Inspect ${one.intent} ${one.title}`}
    >
      <div>
        <div className="execution-title">
          <span className="id">{one.intent}</span>
          <span aria-hidden="true">–</span>
          <h3>{one.title}</h3>
        </div>
        <p>
          {one.progress?.summary ?? one.progress?.step ?? "No current step"}
        </p>
      </div>
      <State processDefinition={processDefinition} state={one.state} />
      <div className="execution-progress">
        <span>
          {complete} / {one.steps.length} steps complete
        </span>
        <progress value={complete} max={one.steps.length} />
      </div>
      <span aria-hidden="true">→</span>
    </Link>
  );
}

function Execution({ one }: { one: Intent }): ReactElement {
  const processDefinition = useProcessDefinition();
  return (
    <>
      <PageHeader
        back={
          <Link className="ds-button ds-button--quiet" to="/runs">
            ← Back to executions
          </Link>
        }
        title={one.title}
        meta={
          <Link to="/intents/$intent" params={{ intent: one.intent }}>
            {one.intent}
          </Link>
        }
        status={
          <State processDefinition={processDefinition} state={one.state} />
        }
      />
      <div className="explore-columns">
        <section>
          <div className="section-heading">
            <h2>Execution steps</h2>
          </div>
          <div className="card">
            {one.steps.map((step, index) => (
              <details
                className="execution-step"
                key={step.step}
                open={step.status === "now"}
              >
                <summary>
                  <span className="step-index">{index + 1}</span>
                  <b>{step.step}</b>
                  <span className="muted">{step.status}</span>
                  <span>
                    {step.elapsed ? formatDuration(step.elapsed) : "—"}
                  </span>
                </summary>
                <div>
                  <p>
                    {step.status === "not reached"
                      ? "This step has not been reached."
                      : step.status === "done"
                        ? "This step completed in the recorded execution."
                        : "This is the latest step reported by the board."}
                  </p>
                  {step.jobs !== undefined && <p>{step.jobs} jobs</p>}
                </div>
              </details>
            ))}
            {!one.steps.length && (
              <Empty>No execution has been recorded for this intent.</Empty>
            )}
          </div>
        </section>
        <aside>
          <div className="section-heading">
            <h2>Context</h2>
          </div>
          <div className="card list-entry">
            <p>{one.short}</p>
            {one.branch && (
              <p>
                <span className="muted">Branch</span>
                <br />
                <code>{one.branch}</code>
              </p>
            )}
            {one.request && (
              <p>
                <span className="muted">Merge request</span>
                <br />
                {one.request}
              </p>
            )}
            <Link
              className="text-link"
              to="/intents/$intent"
              params={{ intent: one.intent }}
            >
              Open intent and conversation →
            </Link>
            {one.proof && (
              <p>
                <Link
                  className="text-link"
                  to="/intents/$intent"
                  params={{ intent: one.intent }}
                  search={{ tab: "proof" }}
                >
                  Read the proof →
                </Link>
              </p>
            )}
          </div>
        </aside>
      </div>
    </>
  );
}
