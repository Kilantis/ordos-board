import { AddIntentAction } from "../parts/add-intent-action";
import { Checkbox } from "@kilantis/sienna/components/Checkbox";
import { Menu } from "@kilantis/sienna/components/Menu";
import { More } from "@kilantis/sienna/components/icons";
import { Popover } from "@kilantis/sienna/components/Popover";
import { errorMessage } from "../api/errors";
import { FilterTags } from "../parts/filter-tags";
import type { FilterFieldOption, FilterTag } from "../parts/filter-tags";
import { useEffect, useState, type ReactNode } from "react";
import { useMediaQuery } from "../shell/use-media-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { roadmap, reorder } from "../api/api";
import { useQueryClient } from "@tanstack/react-query";
import { useApiQuery } from "../shell/queries";
import { useAllowed } from "../shell/permissions";
import { allStates, useProcessDefinition } from "../process";
import { usePageCursor } from "../parts/pagination";
import { Pager } from "../parts/pager";
import { Pipeline } from "../parts/pipeline";
import { RoadmapConversation } from "./topics";
import { formatRelativeDate } from "../format";
import { DiscussionPanel } from "../parts/discussion-panel";
import "./roadmap.css";
export interface RoadmapSearch {
  closed: boolean;
  size: number;
  query: string;
  order: "priority" | "updated";
  state: string;
  pending: boolean;
}
export function parseRoadmapSearch(s: Record<string, unknown>): RoadmapSearch {
  return {
    closed: s.closed === true || s.closed === "true",
    size: [20, 50, 100, 200].includes(Number(s.size)) ? Number(s.size) : 20,
    query: typeof s.query === "string" ? s.query : "",
    order: s.order === "updated" ? "updated" : "priority",
    state: typeof s.state === "string" ? s.state : "",
    pending: s.pending === true || s.pending === "true",
  };
}
export function Roadmap({ search }: { search: RoadmapSearch }) {
  const pagination = usePageCursor(search);
  const answer = useApiQuery(["roadmap", search, pagination.cursor], () =>
    roadmap({
      ...search,
      cursor: pagination.cursor,
      pending: search.pending || undefined,
    }),
  );
  const processDefinition = useProcessDefinition();
  const go = useNavigate({ from: "/roadmap" });
  const mobile = useMediaQuery("(max-width: 900px)");
  const compact = useMediaQuery("(max-width: 1100px)");
  const [chat, setChat] = useState(!compact);
  useEffect(() => {
    if (compact) setChat(false);
  }, [compact]);
  const [drag, setDrag] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const cache = useQueryClient();
  const can = useAllowed();
  const mayOpen = can("get-intent") === true;
  const discussion = can("get-topic", "list-topic-comments") === true;
  const mayReorder = can("reorder-intent") === true;
  const set = (patch: Partial<RoadmapSearch>) =>
    void go({ search: { ...search, ...patch }, replace: true });
  const stateOptions = allStates(processDefinition).map((s) => ({
    value: s.key,
    label: s.name,
  }));
  const filterFields: FilterFieldOption[] = [
    {
      key: "search",
      label: "Search",
      default: true,
      placeholder: "Search or filter…",
    },
    { key: "state", label: "State", options: stateOptions },
    {
      key: "pending",
      label: "Activity",
      options: [{ value: "true", label: "Needs attention" }],
    },
  ];
  const filterTags: FilterTag[] = [
    ...(search.pending ? [{ field: "pending", value: "true" }] : []),
    ...(search.query ? [{ field: "search", value: search.query }] : []),
    ...(search.state ? [{ field: "state", value: search.state }] : []),
  ];
  const items = answer.data?.ok ? answer.data.value.items : [];
  const next = answer.data?.ok ? answer.data.value.next : undefined;
  const page = pagination.page;
  const movable =
    search.order === "priority" &&
    !search.query &&
    !search.state &&
    !search.pending &&
    !search.closed &&
    !busy &&
    mayReorder;
  // A position is the rank in the whole priority order, closed intents
  // included. Moving to the visible neighbour's position passes the hidden
  // intents between them; at a page edge the neighbour is on another page.
  function neighbourPosition(index: number, step: -1 | 1): number {
    if ((step < 0 && index === 0 && page === 1) || (step > 0 && index === items.length - 1 && !next)) return -1;
    const neighbour = items[index + step];
    return neighbour ? neighbour.position : items[index].position + step;
  }
  async function moveInOrder(id: string, position: number) {
    if (!movable || position < 0) return;
    setBusy(true);
    setError("");
    try {
      const response = await reorder(id, position);
      if (!response.ok) throw Error(errorMessage(response.error));
      await cache.invalidateQueries({ queryKey: ["roadmap"] });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not reorder.");
    } finally {
      setBusy(false);
      setDrag(undefined);
    }
  }
  const orderToggle = (
    <div className="roadmap-order" role="group" aria-label="Sort order">
      <button
        className="text-link"
        aria-pressed={search.order === "priority"}
        onClick={() => set({ order: "priority" })}
      >
        Priority order
      </button>
      <button
        className="text-link"
        aria-pressed={search.order === "updated"}
        onClick={() => set({ order: "updated" })}
      >
        Recently updated
      </button>
    </div>
  );
  return (
    <div
      className={`page roadmap-layout${discussion && chat ? " with-chat" : ""}`}
      data-page="roadmap"
    >
      <div className="roadmap-main">
        <AddIntentAction onOpen={() => { if (compact) setChat(false); }}>
          {can("get-process") && (
            <Link className="ds-button ds-button--quiet" to="/intents"
              search={{ query: search.query, pending: search.pending }}>
              Board view
            </Link>
          )}
        </AddIntentAction>
        <FilterTags
          label="Roadmap filters"
          fields={filterFields}
          tags={filterTags}
          onChange={(tags) =>
            set({
              pending: tags.some(
                (t) => t.field === "pending" && t.value === "true",
              ),
              query: tags.find((t) => t.field === "search")?.value ?? "",
              state: tags.find((t) => t.field === "state")?.value ?? "",
            })
          }
        />
        <div className="roadmap-controls">
          {mobile ? (
            <Popover
              label="Options"
              renderTrigger={(props) => (
                <button
                  className="ds-icon-button"
                  aria-label="Options"
                  title="Options"
                  {...props}
                >
                  <More />
                </button>
              )}
            >
              <div className="roadmap-options">
                <Checkbox
                  checked={search.closed}
                  onChange={(e) => set({ closed: e.target.checked })}
                  label={<>Closed</>}
                />
                <Checkbox
                  checked={search.pending}
                  onChange={(e) => set({ pending: e.target.checked })}
                  label={<>Needs attention</>}
                />
                {orderToggle}
              </div>
            </Popover>
          ) : (
            <div className="roadmap-meta">
              <Checkbox
                checked={search.closed}
                onChange={(e) => set({ closed: e.target.checked })}
                label={<>Closed</>}
              />
              {orderToggle}
            </div>
          )}
        </div>
        {error && <p role="alert">{error}</p>}
        {!answer.data && <p>Reading roadmap…</p>}
        {answer.data && !answer.data.ok && (
          <p role="alert">{errorMessage(answer.data.error)}</p>
        )}
        <div className="roadmap-table-scroll">
          <table className="roadmap-table">
            <thead>
              <tr>
                <th aria-label="Reorder" />
                <th>ID</th>
                <th>Intent</th>
                <th>State</th>
                <th>Comments</th>
                <th>Proof</th>
                <th>State changed</th>
              </tr>
            </thead>
            <tbody>
              {items.map((i, index) => (
                <tr
                  key={i.intent}
                  onDragOver={(e) => e.preventDefault()}
                  onDrop={() => {
                    if (drag && drag !== i.intent)
                      void moveInOrder(drag, i.position);
                  }}
                  onClick={(e) => {
                    if (!mayOpen || !e.currentTarget.contains(e.target as Node)) return;
                    if (!(e.target as HTMLElement).closest("a,button"))
                      void go({
                        to: "/intents/$intent",
                        params: { intent: i.intent },
                      });
                  }}
                  data-dragging={drag === i.intent}
                >
                  <td>
                    {mobile ? (
                      <Menu
                        label={`Reorder ${i.intent}`}
                        items={[
                          {
                            key: "up",
                            label: "Move up",
                            disabled: !movable || (index === 0 && page === 1),
                            onSelect: () =>
                              void moveInOrder(
                                i.intent,
                                neighbourPosition(index, -1),
                              ),
                          },
                          {
                            key: "down",
                            label: "Move down",
                            disabled:
                              !movable ||
                              (index === items.length - 1 && !next),
                            onSelect: () =>
                              void moveInOrder(
                                i.intent,
                                neighbourPosition(index, 1),
                              ),
                          },
                        ]}
                      />
                    ) : (
                      <button
                        className="drag-handle"
                        draggable={movable}
                        disabled={!movable}
                        aria-label={`Reorder ${i.intent}`}
                        title="Drag to reorder. Alt + arrow keys also move the item."
                        onDragStart={(e) => {
                          setDrag(i.intent);
                          e.dataTransfer.setData("text/plain", i.intent);
                        }}
                        onDragEnd={() => setDrag(undefined)}
                        onKeyDown={(e) => {
                          if (
                            e.altKey &&
                            ["ArrowUp", "ArrowDown"].includes(e.key)
                          ) {
                            e.preventDefault();
                            void moveInOrder(
                              i.intent,
                              neighbourPosition(
                                index,
                                e.key === "ArrowUp" ? -1 : 1,
                              ),
                            );
                          }
                        }}
                      >
                        ⠿
                      </button>
                    )}
                  </td>
                  <td>
                    <IntentLink allowed={mayOpen} intent={i.intent} className="id">
                      {i.intent}
                    </IntentLink>
                  </td>
                  <td className="roadmap-title">
                    <IntentLink allowed={mayOpen} intent={i.intent}>
                      <strong>{i.title}</strong>
                      <span>{i.want}</span>
                    </IntentLink>
                  </td>
                  <td>
                    <IntentLink allowed={mayOpen} intent={i.intent}>
                      <Pipeline
                        processDefinition={processDefinition}
                        state={i.state}
                      />
                    </IntentLink>
                  </td>
                  <td className="roadmap-comments" data-present={i.pending}>
                    <IntentLink allowed={mayOpen} intent={i.intent}>
                      {i.pending ? (
                        <span
                          className="unread-flag"
                          aria-label="Pending"
                          title="Pending"
                        >
                          ●<span className="roadmap-mobile-text"> Pending</span>
                        </span>
                      ) : (
                        <span className="muted">—</span>
                      )}
                    </IntentLink>
                  </td>
                  <td className="roadmap-proof" data-present={i.proof}>
                    {i.proof && can("get-intent", "get-intent-proof") ? (
                      <Link
                        to="/intents/$intent"
                        params={{ intent: i.intent }}
                        search={{ tab: "proof" }}
                        aria-label={`Open proof ${i.intent}`}
                      >
                        <span
                          aria-label="Proof available"
                          title="Proof available"
                        >
                          ✓<span className="roadmap-mobile-text"> Proof</span>
                        </span>
                      </Link>
                    ) : (
                      "—"
                    )}
                  </td>
                  <td className="muted">{formatRelativeDate(i.moved)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <Pager
          page={page}
          next={next}
          size={search.size}
          onPage={(page) => pagination.go(page, next)}
          onSize={(size) => set({ size })}
        />
        {!items.length && answer.data?.ok && (
          <p>
            {search.query
              ? "No intents match this search."
              : search.state || search.closed
                ? "No intents match these filters."
                : search.pending
                  ? "No intents need attention."
                  : "No intents yet."}
          </p>
        )}
      </div>
      {discussion && (
        <DiscussionPanel
          id="roadmap-discussion"
          className="roadmap-chat"
          open={chat}
          onToggle={() => setChat(!chat)}
        >
          <RoadmapConversation />
        </DiscussionPanel>
      )}
    </div>
  );
}

export function IntentLink({ allowed, intent, className, children }: {
  allowed: boolean;
  intent: string;
  className?: string;
  children: ReactNode;
}) {
  if (!allowed) return <div className={className}>{children}</div>;
  return <Link className={className} to="/intents/$intent" params={{ intent }}>{children}</Link>;
}
