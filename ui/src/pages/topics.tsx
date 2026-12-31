import { useStorageKey } from "../shell/queries";
import {
  Preview,
  usePreviewFits,
} from "@kilantis/sienna/components/Preview";
import { FilterTags } from "../parts/filter-tags";
import { Plus } from "@kilantis/sienna/components/icons";
import { Button } from "@kilantis/sienna/components/Button";
import { ApiFailure } from "../api/http";
import { errorMessage } from "../api/errors";
import { PageActions } from "../shell/page-actions";
import { useRef, useState } from "react";
import { useAllowed } from "../shell/permissions";
import { Link, useNavigate } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  deleteComment,
  editComment,
  topics,
  updateTopic,
  replyToTopic,
} from "../api/api";
import {
  roadmapTopic,
  startBrainstorm,
  deleteBrainstorm,
  topic,
} from "../api/topics";
import type { Topic } from "../api/api";
import { Conversation } from "../parts/conversation";
import { markTopicRead } from "../api/reading";
import { usePageCursor } from "../parts/pagination";
import { Pager } from "../parts/pager";
import "./topics.css";
export function Topics({ named }: { named?: string }) {
  const cache = useQueryClient();
  const [previewID, setPreviewID] = useState<string>();
  const [creating, setCreating] = useState(false);
  const preview = usePreviewFits({ minListWidth: 380, minPanelWidth: 400 });
  const selectedID = named ?? previewID;
  const inPreview = !!previewID && !named && preview.fits;
  function close() {
    setPreviewID(undefined);
    setCreating(false);
    if (named) void go({ to: "/brainstorming" });
  }
  function open(id: string) {
    setCreating(false);
    if (preview.fits && !named) setPreviewID(id);
    else void go({ to: "/brainstorming/$topic", params: { topic: id } });
  }

  const go = useNavigate();
  const [search, setSearch] = useState("");
  const [archived, setArchived] = useState(false);
  const [size, setSize] = useState(20);
  const [busy, setBusy] = useState(false);
  const can = useAllowed();
  const mayList = can("list-topics") === true;
  const mayOpen = can("get-topic") === true;
  const mayReadComments = can("list-topic-comments") === true;
  const mayCreate = can("start-topic") === true;
  const mayUpdate = can("update-topic") === true;
  const mayDelete = can("delete-topic") === true;
  const [deleting, setDeleting] = useState<string>();
  const deleteButton = useRef<HTMLButtonElement>(null);
  const [error, setError] = useState("");
  const storageKey = useStorageKey();
  const firstKey = storageKey("ordos-board-brainstorm-first");
  const [first, setFirst] = useState(() => {
    try {
      return sessionStorage.getItem(firstKey) ?? "";
    } catch {
      return "";
    }
  });
  const pagination = usePageCursor({ size, search, archived });
  const setPage = (page: number) => pagination.go(page, query.data?.next);
  const query = useQuery({
    queryKey: [
      "topics",
      "list",
      { cursor: pagination.cursor, size, search, archived },
    ],
    enabled: mayList && !named,
    queryFn: () =>
      topics({ cursor: pagination.cursor, size, search, archived }),
  });
  const detail = useQuery({
    queryKey: ["topics", "detail", selectedID, mayReadComments],
    queryFn: () => topic(selectedID!, mayReadComments),
    enabled: !!selectedID && mayOpen,
  });
  const selected = detail.data;
  const missing =
    detail.error instanceof ApiFailure && detail.error.code === "NOT_FOUND";
  const rows = query.data?.items ?? [];
  async function create() {
    if (busy || !first.trim() || !mayCreate) return;
    setBusy(true);
    setError("");
    try {
      const topic = await startBrainstorm(first);
      setFirst("");
      try {
        sessionStorage.removeItem(firstKey);
      } catch {
        /* saved conversation remains usable */
      }
      setPage(1);
      setSearch("");
      setArchived(false);
      await cache.invalidateQueries({ queryKey: ["topics"] });
      setCreating(false);
      if (mayOpen) open(topic.id);
    } catch {
      setError("Could not save this brainstorm. Your message is still here.");
    } finally {
      setBusy(false);
    }
  }
  async function change(remove = false) {
    if (!selected || busy || (remove ? !mayDelete : !mayUpdate)) return;
    setBusy(true);
    setError("");
    try {
      if (remove) {
        await deleteBrainstorm(selected.id);
        try {
          sessionStorage.removeItem(storageKey(`draft:topic:${selected.id}`));
        } catch {
          /* continue deleting */
        }
        close();
      } else await updateTopic(selected.id, { archived: !selected.archived });
      await cache.invalidateQueries({ queryKey: ["topics"] });
    } catch {
      setError("Could not save the change.");
    } finally {
      setBusy(false);
    }
  }
  const discussion = (
    <section className="topic-discussion">
      {detail.isError && (
        <p role="alert">
          {detail.error instanceof ApiFailure
            ? errorMessage(detail.error.error)
            : "Could not read this brainstorm."}
        </p>
      )}
      <header>
        {error && selected && <p role="alert">{error}</p>}
        {selected && (
          <div className="topic-heading">
            {!inPreview && <h2>{selected.title}</h2>}
            {(mayUpdate || mayDelete) && (
              <div className="topic-actions">
                <div>
                  {mayUpdate && (
                    <Button
                      variant="quiet"
                      disabled={busy}
                      onClick={() => void change()}
                    >
                      {selected.archived ? "Reopen" : "Archive"}
                    </Button>
                  )}
                  {mayDelete && (
                    <Button
                      variant="quiet"
                      type="button"
                      ref={deleteButton}
                      disabled={busy}
                      aria-expanded={deleting === selected.id}
                      onClick={() => setDeleting(selected.id)}
                    >
                      Delete
                    </Button>
                  )}
                </div>
              </div>
            )}
          </div>
        )}
      </header>
      {selected && mayDelete && deleting === selected.id && (
        <section className="topic-delete" role="alert">
          <p>
            Delete “{selected.title}” and all its messages? This cannot be
            undone.
          </p>
          <div>
            <Button
              variant="quiet"
              autoFocus
              disabled={busy}
              onClick={() => {
                setDeleting(undefined);
                deleteButton.current?.focus();
              }}
            >
              Cancel
            </Button>
            <Button
              variant="quiet"
              disabled={busy}
              onClick={() => void change(true)}
            >
              Delete permanently
            </Button>
          </div>
        </section>
      )}
      {selected ? (
        mayReadComments && (
          <TopicConversation key={selected.id} topic={selected} />
        )
      ) : (
        <div className="topic-welcome">
          <h2>
            {(selectedID ? detail.isPending : query.isPending)
              ? "Reading brainstorming…"
              : selectedID
                ? missing
                  ? "Brainstorm not found"
                  : "Brainstorm unavailable"
                : "New brainstorm"}
          </h2>
          {creating && mayCreate && !query.isPending && !query.isError && (
            <p>Write your first message to start a conversation.</p>
          )}
          {creating && (
            <div className="brainstorm-composer">
              {error && !selected && <p role="alert">{error}</p>}
              {mayCreate && (
                <form
                  className="brainstorm-first"
                  onSubmit={(e) => {
                    e.preventDefault();
                    void create();
                  }}
                >
                  <label htmlFor="brainstorm-first">Start a brainstorm</label>
                  <div>
                    <textarea
                      id="brainstorm-first"
                      rows={6}
                      placeholder="Write your first message…"
                      value={first}
                      disabled={busy}
                      onChange={(e) => {
                        setFirst(e.target.value);
                        try {
                          sessionStorage.setItem(
                            firstKey,
                            e.target.value,
                          );
                        } catch {
                          /* keep in memory */
                        }
                      }}
                      onKeyDown={(e) => {
                        if (
                          e.key === "Enter" &&
                          !e.shiftKey &&
                          !e.nativeEvent.isComposing
                        ) {
                          e.preventDefault();
                          void create();
                        }
                      }}
                    />
                    <Button
                      variant="quiet"
                      type="submit"
                      aria-label="Send first message"
                      disabled={busy || !first.trim()}
                    >
                      Start brainstorm
                    </Button>
                  </div>
                </form>
              )}
            </div>
          )}
        </div>
      )}
    </section>
  );
  return (
    <div
      className="page"
      data-page="topics"
      ref={preview.ref}
      data-selected={!!selectedID}
    >
      <PageActions>
        {mayList && (named || creating || (previewID && !preview.fits)) && (
          <Button variant="quiet" onClick={close}>
            Back to brainstorms
          </Button>
        )}
        {mayCreate && !creating && !named && (
          <Button
            variant="quiet"
            onClick={() => {
              setPreviewID(undefined);
              setCreating(true);
            }}
          >
            <Plus size={16} />
            Start a brainstorm
          </Button>
        )}
      </PageActions>
      {!named && !creating && (!previewID || preview.fits) && (
        <>
          <aside className="topics-list" aria-label="Brainstorms">
            <FilterTags
              label="Brainstorm filters"
              fields={[
                {
                  key: "search",
                  label: "Text",
                  default: true,
                  placeholder: "Search conversations",
                },
                {
                  key: "state",
                  label: "State",
                  options: [
                    { value: "open", label: "Open" },
                    { value: "archived", label: "Archived" },
                  ],
                },
              ]}
              tags={[
                ...(search ? [{ field: "search", value: search }] : []),
                ...(archived ? [{ field: "state", value: "archived" }] : []),
              ]}
              onChange={(tags) => {
                setSearch(tags.find((t) => t.field === "search")?.value ?? "");
                setArchived(
                  tags.find((t) => t.field === "state")?.value === "archived",
                );
                setPage(1);
              }}
            />
            <div className="topic-rows">
              {query.isError && <p role="alert">Could not read brainstorms.</p>}
              {rows.map((t) =>
                mayOpen ? (
                  <Link
                    className="topic-row"
                    key={t.id}
                    to="/brainstorming/$topic"
                    params={{ topic: t.id }}
                    onClick={(event) => {
                      if (
                        !event.ctrlKey &&
                        !event.metaKey &&
                        !event.shiftKey &&
                        event.button === 0
                      ) {
                        event.preventDefault();
                        open(t.id);
                      }
                    }}
                    aria-current={t.id === selectedID ? "page" : undefined}
                  >
                    <b>{t.title}</b>
                    <p>{t.preview}</p>
                    <small>
                      {new Date(t.updated).toLocaleString()}
                      {t.unread > 0 ? ` · ${t.unread} unread` : ""}
                    </small>
                  </Link>
                ) : (
                  <div className="topic-row" key={t.id}>
                    <b>{t.title}</b>
                    <p>{t.preview}</p>
                  </div>
                ),
              )}
              {!query.isPending && !query.isError && !rows.length && (
                <p>No matching brainstorms.</p>
              )}
            </div>
            <Pager
              compact
              page={pagination.page}
              next={query.data?.next}
              size={size}
              onPage={setPage}
              onSize={(n) => {
                setSize(n);
                setPage(1);
              }}
            />
          </aside>
        </>
      )}
      {inPreview ? (
        <Preview
          title={selected?.title ?? "Brainstorm"}
          onClose={close}
          onOpenFullPage={() =>
            void go({
              to: "/brainstorming/$topic",
              params: { topic: selectedID! },
            })
          }
          defaultWidth={Math.round(preview.width / 2)}
          minWidth={400}
          maxWidth={Math.max(400, preview.width - 380)}
        >
          <div data-page="topics" className="topic-preview">
            {discussion}
          </div>
        </Preview>
      ) : selectedID || creating ? (
        discussion
      ) : null}
    </div>
  );
}
function TopicConversation({ topic }: { topic: Topic }) {
  const can = useAllowed();
  const mayRead = can("list-topic-comments") === true;
  return (
    <Conversation
      key={topic.id}
      about="topics"
      thread={`topic:${topic.id}`}
      resourceID={topic.id}
      unread={topic.unread}
      acknowledge={mayRead ? () => markTopicRead(topic.id) : undefined}
      previousComments={topic.previousComments}
      title={topic.id === "roadmap" ? "Roadmap discussion" : "Discussion"}
      messages={topic.messages.map((m) => ({
        id: m.id,
        who: m.who,
        mine: m.mine,
        automated: m.automated,
        text: m.body,
        at: m.at,
        files: m.files,
      }))}
      disabled={topic.archived}
      send={async (body, files) => {
        await replyToTopic(topic.id, body, files);
      }}
      edit={async (comment, text) => {
        const done = await editComment(
          { about: "topics", id: topic.id },
          comment,
          text,
        );
        if (!done.ok) throw Error(done.error.message);
      }}
      remove={async (comment) => {
        const done = await deleteComment(
          { about: "topics", id: topic.id },
          comment,
        );
        if (!done.ok) throw Error(done.error.message);
      }}
    />
  );
}
export function RoadmapConversation() {
  const mayCreate = useAllowed()("start-topic") === true;
  const q = useQuery({
    queryKey: ["topics", "roadmap", mayCreate],
    queryFn: () => roadmapTopic(mayCreate),
  });
  return q.data ? (
    <TopicConversation topic={q.data} />
  ) : (
    <p>{q.isError ? "Could not read discussion." : "Reading discussion…"}</p>
  );
}
