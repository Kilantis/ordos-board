import { IntentLink } from "./roadmap";
import { AddIntentAction } from "../parts/add-intent-action";
import { StatusSelect } from "../parts/status-select";
import { Checkbox } from "@kilantis/sienna/components/Checkbox";
import { DisplayMenu } from "@kilantis/sienna/components/DisplayMenu";
import { usePageCursor } from "../parts/pagination";
import { Pager } from "../parts/pager";
import type { ProcessState, ProcessDefinition } from "../api/api";
import { errorMessage } from "../api/errors";
import { FilterTags } from "../parts/filter-tags";
import type { FilterFieldOption, FilterTag } from "../parts/filter-tags";
import { useState } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useQueryClient } from "@tanstack/react-query";
import { roadmap, move, processDefinition as readProcessDefinition } from "../api/api";
import { useApiQuery } from "../shell/queries";
import { useAllowed } from "../shell/permissions";
import { allStates, stateName } from "../process";
import "./kanban.css";

const kanbanFilterFields: FilterFieldOption[] = [
  {
    key: "search",
    label: "Search",
    default: true,
    placeholder: "Search all fields…",
  },
];

export interface BoardSearch {
  query: string;
  pending: boolean;
}

export function Intents({ search }: { search: BoardSearch }) {
  const processAnswer = useApiQuery(["process"], readProcessDefinition);
  const processDefinition = processAnswer.data?.ok
    ? processAnswer.data.value
    : undefined;
  const cache = useQueryClient();
  const can = useAllowed();
  const mayMove = can("transition-intent") === true;
  const stages = allStates(processDefinition);
  const { query, pending } = search;
  const go = useNavigate({ from: "/intents" });
  function setSearch(patch: Partial<BoardSearch>) {
    void go({ search: (current) => ({ ...current, ...patch }), replace: true });
  }
  const [hiddenColumns, setHiddenColumns] = useState<string[]>(() => {
    try {
      const saved: unknown = JSON.parse(
        localStorage.getItem("ordos-board-kanban-hidden-columns") ?? "[]",
      );
      return Array.isArray(saved)
        ? saved.filter((value): value is string => typeof value === "string")
        : [];
    } catch {
      return [];
    }
  });
  function selectColumns(hidden: string[]) {
    setHiddenColumns(hidden);
    try {
      localStorage.setItem(
        "ordos-board-kanban-hidden-columns",
        JSON.stringify(hidden),
      );
    } catch {
      /* The current selection still works without storage. */
    }
  }
  const [drag, setDrag] = useState<{ id: string; state: string }>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const columns = stages.filter((s) => !hiddenColumns.includes(s.key));
  async function change(id: string, to: string, from?: string) {
    if (busy || !mayMove || !stages.some((s) => s.key === to)) return;
    setBusy(true);
    setError("");
    try {
      const result = await move(id, to, from);
      if (!result.ok) throw Error(errorMessage(result.error));
      await cache.invalidateQueries();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not change status.");
    } finally {
      setBusy(false);
      setDrag(undefined);
    }
  }
  const filterTags: FilterTag[] = query
    ? [{ field: "search", value: query }]
    : [];
  return (
    <div className="page kanban-page">
      <AddIntentAction>
        <Link
          className="ds-button ds-button--quiet"
          to="/roadmap"
          search={{ query, pending }}
        >
          List view
        </Link>
      </AddIntentAction>
      <div className="kanban-tools">
        <FilterTags
          label="Intent filters"
          fields={kanbanFilterFields}
          tags={filterTags}
          onChange={(next) =>
            setSearch({
              query: next.find((t) => t.field === "search")?.value ?? "",
            })
          }
        />
        <DisplayMenu
          labels={{ title: "Columns", columns: "Visible columns" }}
          columns={stages.map((state) => ({
            key: state.key,
            label: state.name,
          }))}
          visibleColumns={stages
            .filter((state) => !hiddenColumns.includes(state.key))
            .map((state) => state.key)}
          onVisibleColumnsChange={(visible) =>
            selectColumns(
              stages
                .filter((state) => !visible.includes(state.key))
                .map((state) => state.key),
            )
          }
        />
        <Checkbox
          label="Needs attention"
          checked={pending}
          onChange={(e) => setSearch({ pending: e.target.checked })}
        />
      </div>

      {error && <p role="alert">{error}</p>}
      {!processAnswer.data && <p>Loading process…</p>}
      {processAnswer.data && !processAnswer.data.ok && (
        <p role="alert">{errorMessage(processAnswer.data.error)}</p>
      )}
      <div className="kanban-columns">
        {!columns.length && processDefinition && (
          <p>No columns selected. Choose columns to display.</p>
        )}
        {columns.map((s) => (
          <KanbanColumn
            key={`${s.key}:${query}:${pending}`}
            s={s}
            query={query}
            pending={pending}
            processDefinition={processDefinition}
            busy={busy}
            mayMove={mayMove}
            drag={drag}
            setDrag={setDrag}
            change={change}
          />
        ))}
      </div>
    </div>
  );
}

function KanbanColumn({
  s,
  query,
  pending,
  processDefinition,
  busy,
  mayMove,
  drag,
  setDrag,
  change,
}: {
  s: ProcessState;
  query: string;
  pending: boolean;
  processDefinition: ProcessDefinition | undefined;
  busy: boolean;
  mayMove: boolean;
  drag?: { id: string; state: string };
  setDrag: (value: { id: string; state: string } | undefined) => void;
  change: (id: string, to: string, from?: string) => Promise<void>;
}) {
  const [size, setSize] = useState(20);
  const pagination = usePageCursor({ size, query, pending, state: s.key });
  const filters = {
    cursor: pagination.cursor,
    size,
    query,
    pending: pending || undefined,
    state: s.key,
  };
  const answer = useApiQuery(["roadmap", "column", filters], () =>
    roadmap(filters),
  );
  const rows = answer.data?.ok ? answer.data.value.items : [];
  const next = answer.data?.ok ? answer.data.value.next : undefined;
  const can = useAllowed();
  const destinations = allStates(processDefinition);
  return (
    <section
      className="kanban-column"
      key={s.key}
      aria-label={s.name}
      onDragOver={(e) => e.preventDefault()}
      onDrop={() => {
        if (drag) void change(drag.id, s.key, drag.state);
      }}
    >
      <header>
        <h2>{s.name}</h2>
      </header>
      {rows.map((i) => {
        const movable = !busy && mayMove && !i.closed;
        return (
          <article
            className="kanban-card"
            key={i.intent}
            draggable={movable}
            onDragStart={(e) => {
              setDrag({ id: i.intent, state: i.state });
              e.dataTransfer.setData("text/plain", i.intent);
            }}
            onDragEnd={() => setDrag(undefined)}
          >
            <IntentLink allowed={!!can("get-intent")} intent={i.intent}>
              <span className="id">{i.intent}</span>
              <h3>{i.title}</h3>
              <p>{i.want}</p>
            </IntentLink>
            <div className="kanban-card-foot">
              <span>
                {i.pending && (
                  <span
                    className="unread-flag"
                    title="Pending"
                    aria-label="Pending"
                  >
                    ●
                  </span>
                )}
                {i.proof && can("get-intent", "get-intent-proof") && (
                  <Link
                    to="/intents/$intent"
                    params={{ intent: i.intent }}
                    search={{ tab: "proof" }}
                    aria-label={`Proof ${i.intent}`}
                    title="Proof available"
                  >
                    ✓
                  </Link>
                )}
              </span>
              <StatusSelect
                label={`Move ${i.intent}`}
                disabled={!movable}
                value={i.state}
                onChange={(value) => void change(i.intent, value, i.state)}
                options={[
                  ...(!destinations.some((s) => s.key === i.state)
                    ? [
                        {
                          value: i.state,
                          label: stateName(processDefinition, i.state),
                          disabled: true,
                        },
                      ]
                    : []),
                  ...destinations.map((stage) => ({
                    value: stage.key,
                    label: stage.name,
                  })),
                ]}
              />
            </div>
          </article>
        );
      })}
      {answer.data && !answer.data.ok && (
        <p role="alert">{errorMessage(answer.data.error)}</p>
      )}
      {!answer.data && <p>Loading intents…</p>}
      {(next || pagination.page > 1) && (
        <Pager
          compact
          page={pagination.page}
          next={next}
          size={size}
          onPage={(page) => pagination.go(page, next)}
          onSize={(size) => {
            setSize(size);
            pagination.go(1);
          }}
        />
      )}
    </section>
  );
}
