import { useStorageKey } from "../shell/queries";
import { Button } from "@kilantis/sienna/components/Button";
import { useEffect, useRef, useState } from "react";
import type { Attachment, Message } from "../api/api";
import { comments, uploadFile } from "../api/api";
import { errorMessage } from "../api/errors";
import { ApiFailure } from "../api/http";
import { useAllowed } from "../shell/permissions";
import { useQueryClient } from "@tanstack/react-query";
import { formatTime, formatBytes } from "../format";
import { MarkdownText } from "./markdown";

/** Shared discussion surface for intents, proofs, roadmap and topics. */
export function Conversation({
  thread,
  about,
  messages,
  previousComments,
  resourceID,
  send,
  unread = 0,
  acknowledge,
  edit,
  remove,
  title = "Comments",
  disabled = false,
  note,
}: {
  thread: string;
  about: "intents" | "topics";
  messages: Message[];
  previousComments?: string;
  resourceID: string;
  send: (body: string, files: Attachment[]) => Promise<void>;
  unread?: number;
  acknowledge?: () => Promise<void>;
  edit?: (comment: string, text: string) => Promise<void>;
  remove?: (comment: string) => Promise<void>;
  title?: string;
  disabled?: boolean;
  note?: string;
}) {
  const cache = useQueryClient();
  const can = useAllowed();
  const intents = about === "intents";
  const mayEdit =
    can(intents ? "edit-intent-comment" : "edit-topic-comment") === true;
  const mayDelete =
    can(intents ? "delete-intent-comment" : "delete-topic-comment") === true;
  const mayComment =
    can(intents ? "write-intent-comment" : "write-topic-comment") === true;
  const mayAttach = can("create-object") === true;
  const [history, setHistory] = useState<{ items: Message[]; next?: string }>();
  const [loadingHistory, setLoadingHistory] = useState(false);
  useEffect(() => setHistory(undefined), [thread]);
  const next = history ? history.next : previousComments;
  const currentIDs = new Set(messages.map((message) => message.id));
  const visibleMessages = [
    ...(history?.items ?? []).filter((message) => !currentIDs.has(message.id)),
    ...messages,
  ];
  async function loadOlder() {
    if (!next || loadingHistory) return;
    setLoadingHistory(true);
    try {
      const page = await comments({ about, id: resourceID }, next);
      setHistory((old) => ({
        items: [...page.items, ...(old?.items ?? [])],
        next: page.next,
      }));
    } catch (error) {
      setError(
        error instanceof Error
          ? error.message
          : "Could not load earlier messages.",
      );
    } finally {
      setLoadingHistory(false);
    }
  }
  const [uploading, setUploading] = useState(0);
  const storageKey = useStorageKey();
  const draftKey = storageKey(`draft:${thread}`);
  const [draft, setDraft] = useState(() => {
    try {
      return sessionStorage.getItem(draftKey) ?? "";
    } catch {
      return "";
    }
  });
  const [files, setFiles] = useState<Attachment[]>([]);
  const [busy, setBusy] = useState(false);
  const [over, setOver] = useState(false);
  const [error, setError] = useState("");
  const end = useRef<HTMLDivElement>(null);
  const [editing, setEditing] = useState("");
  const [editedText, setEditedText] = useState("");
  useEffect(() => {
    const messages = end.current?.parentElement;
    if (messages) messages.scrollTop = messages.scrollHeight;
  }, [messages.length]);
  function write(value: string) {
    setDraft(value);
    try {
      sessionStorage.setItem(draftKey, value);
    } catch {
      /* Keep in memory. */
    }
  }
  function markRead() {
    if (!acknowledge) return;
    void (async () => {
      try {
        await acknowledge();
        await cache.invalidateQueries();
      } catch {
        setError("Could not save the read marker. Please try again.");
      }
    })();
  }
  async function post() {
    if (busy || uploading || disabled || !mayComment || !draft.trim()) return;
    setBusy(true);
    setError("");
    try {
      await send(draft.trim(), files);
      write("");
      setFiles([]);
      await cache.invalidateQueries();
    } catch (e) {
      setError(
        e instanceof ApiFailure
          ? errorMessage(e.error)
          : e instanceof Error
            ? e.message
            : "Could not send. Your draft is still here.",
      );
    } finally {
      setBusy(false);
    }
  }
  /** Upload attachments before submitting the comment that references them. */
  function attach(selectedFiles: FileList | null) {
    if (!selectedFiles || !mayAttach) return;
    for (const file of Array.from(selectedFiles)) {
      setUploading((count) => count + 1);
      void (async () => {
        try {
          const stored = await uploadFile(file);
          setFiles((old) => [...old, stored]);
        } catch (thrown) {
          setError(
            thrown instanceof ApiFailure
              ? errorMessage(thrown.error)
              : `Could not attach ${file.name}.`,
          );
        } finally {
          setUploading((count) => count - 1);
        }
      })();
    }
  }
  return (
    <section className="conversation" aria-label={title}>
      <header className="rhead">
        <b>{title}</b>
        {!!unread && <span className="unread-flag">● {unread} unread</span>}
        <Button
          variant="quiet"
          type="submit"
          onClick={markRead}
          disabled={!unread || !acknowledge}
        >
          Mark all read
        </Button>
      </header>
      {error && <p role="alert">{error}</p>}
      {next && (
        <Button
          variant="quiet"
          disabled={loadingHistory}
          onClick={() => void loadOlder()}
        >
          {loadingHistory ? "Loading…" : "Load earlier messages"}
        </Button>
      )}
      <div className="talk" role="log" aria-label={`${title} messages`}>
        {!visibleMessages.length && (
          <p className="conversation-empty">Start the conversation.</p>
        )}
        {visibleMessages.map((m) => (
          <article className={`msg${m.mine ? "" : " msg--reply"}`} key={m.id}>
            <div className="msg__w">
              <b className="msg__n">
                {m.mine ? "You" : m.automated ? (m.step ?? m.who) : m.who}
              </b>
              <time className="msg__t">{formatTime(m.at)}</time>
            </div>
            {m.proof !== undefined && (
              <small className="comment-context">On the proof</small>
            )}
            {editing === m.id ? (
              <div className="msg__edit">
                <textarea
                  aria-label="Edit this message"
                  disabled={busy}
                  value={editedText}
                  onChange={(e) => setEditedText(e.target.value)}
                />
                <Button
                  variant="quiet"
                  type="submit"
                  disabled={busy || !editedText.trim()}
                  onClick={() => {
                    void (async () => {
                      setBusy(true);
                      setError("");
                      try {
                        await edit?.(m.id, editedText.trim());
                        setHistory(
                          (old) =>
                            old && {
                              ...old,
                              items: old.items.map((message) =>
                                message.id === m.id
                                  ? { ...message, text: editedText.trim() }
                                  : message,
                              ),
                            },
                        );
                        setEditing("");
                        await cache.invalidateQueries();
                      } catch (thrown) {
                        setError(
                          thrown instanceof Error
                            ? thrown.message
                            : "Could not save the change.",
                        );
                      } finally {
                        setBusy(false);
                      }
                    })();
                  }}
                >
                  Save
                </Button>
                <Button
                  variant="quiet"
                  type="submit"
                  disabled={busy}
                  onClick={() => {
                    if (editedText === m.text || window.confirm("Discard your changes?")) setEditing("");
                  }}
                >
                  Cancel
                </Button>
              </div>
            ) : (
              <MarkdownText>{m.text}</MarkdownText>
            )}
            {(mayEdit || mayDelete) &&
              !visibleMessages.some((one) => one.id === editing) &&
              (edit ?? remove) !== undefined && (
                <div className="msg__own">
                  {edit && mayEdit && (
                    <button
                      className="text-link"
                      aria-label={`Edit message of ${formatTime(m.at)}`}
                      disabled={busy}
                      onClick={() => {
                        setEditing(m.id);
                        setEditedText(m.text);
                        setError("");
                      }}
                    >
                      Edit
                    </button>
                  )}
                  {remove && mayDelete && (
                    <button
                      className="text-link"
                      aria-label={`Delete message of ${formatTime(m.at)}`}
                      disabled={busy}
                      onClick={() => {
                        void (async () => {
                          setBusy(true);
                          setError("");
                          try {
                            await remove(m.id);
                            setHistory(
                              (old) =>
                                old && {
                                  ...old,
                                  items: old.items.filter(
                                    (message) => message.id !== m.id,
                                  ),
                                },
                            );
                            await cache.invalidateQueries();
                          } catch (thrown) {
                            setError(
                              thrown instanceof Error
                                ? thrown.message
                                : "Could not delete the message.",
                            );
                          } finally {
                            setBusy(false);
                          }
                        })();
                      }}
                    >
                      Delete
                    </button>
                  )}
                </div>
              )}
            {m.files?.map((f, j) =>
              f.id === undefined ? (
                <span className="asset" key={j}>
                  {f.name} <em>{formatBytes(f.bytes)}</em>
                </span>
              ) : (
                <a
                  className="asset"
                  key={f.id}
                  href={`/api/v1/objects/${encodeURIComponent(f.id)}`}
                  download={f.name}
                >
                  {f.name} <em>{formatBytes(f.bytes)}</em>
                </a>
              ),
            )}
          </article>
        ))}
        <div ref={end} />
      </div>
      {mayComment && (
        <form
          className={`say unified-compose${over ? " is-over" : ""}`}
          onSubmit={(e) => {
            e.preventDefault();
            void post();
          }}
          onDragOver={(e) => {
            e.preventDefault();
            setOver(true);
          }}
          onDragLeave={(e) => {
            if (!e.currentTarget.contains(e.relatedTarget as Node))
              setOver(false);
          }}
          onDrop={(e) => {
            e.preventDefault();
            setOver(false);
            if (!disabled && !busy) attach(e.dataTransfer.files);
          }}
        >
          <textarea
            aria-label="Your message"
            placeholder={
              disabled
                ? "Reopen to continue"
                : "Write a comment… or drop files anywhere here"
            }
            value={draft}
            disabled={disabled || busy}
            onChange={(e) => write(e.target.value)}
            onKeyDown={(e) => {
              if (
                e.key === "Enter" &&
                (e.metaKey || e.ctrlKey) &&
                !e.nativeEvent.isComposing
              ) {
                e.preventDefault();
                void post();
              }
            }}
          />
          {!!files.length && (
            <div className="attachments">
              {files.map((f, i) => (
                <button
                  type="button"
                  className="asset"
                  key={i}
                  onClick={() => setFiles(files.filter((_, j) => i !== j))}
                  aria-label={`Remove ${f.name}`}
                >
                  {f.name} ×
                </button>
              ))}
            </div>
          )}
          <div className="compose-actions">
            {mayAttach && (
              <label className="attach-file">
                Attach
                <input
                  type="file"
                  multiple
                  disabled={disabled || busy}
                  onChange={(e) => {
                    attach(e.target.files);
                    e.target.value = "";
                  }}
                />
              </label>
            )}
            {uploading ? (
              <small role="status">Uploading files…</small>
            ) : (
              <small className="compose-shortcut">Ctrl/⌘ Enter</small>
            )}
            <Button
              variant="primary"
              type="submit"
              disabled={busy || uploading > 0 || disabled || !draft.trim()}
            >
              {busy ? "Sending…" : "Comment"}
            </Button>
          </div>
          {note && <small className="compose-note">{note}</small>}
        </form>
      )}
    </section>
  );
}
