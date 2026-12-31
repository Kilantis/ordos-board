import { useBlocker } from "@tanstack/react-router";
import { useState } from "react";
import { Button } from "@kilantis/sienna/components/Button";
import { Checkbox } from "@kilantis/sienna/components/Checkbox";
import { PageActions } from "../shell/page-actions";
import type { Intent } from "../api/api";
export type IntentDraft = Pick<
  Intent,
  "title" | "want" | "short" | "writtenBy" | "points" | "facts" | "document"
>;
export function IntentEditor({
  initial,
  busy,
  readOnly,
  save,
  cancel,
}: {
  initial: Intent;
  busy: boolean;
  readOnly: boolean;
  save: (value: IntentDraft) => void;
  cancel: () => void;
}) {
  const [draft, setDraft] = useState<IntentDraft>(() => ({
    title: initial.title,
    want: initial.want,
    short: initial.short,
    writtenBy: initial.writtenBy,
    points: initial.points,
    facts: initial.facts,
    document: initial.document,
  }));
  const [dataText, setDataText] = useState<Record<number, string>>({});
  const [error, setError] = useState("");
  const dirty =
    JSON.stringify(draft) !==
      JSON.stringify({
        title: initial.title,
        want: initial.want,
        short: initial.short,
        writtenBy: initial.writtenBy,
        points: initial.points,
        facts: initial.facts,
        document: initial.document,
      }) || Object.keys(dataText).length > 0;
  useBlocker({
    shouldBlockFn: () =>
      busy || (dirty && !window.confirm("Discard changes to this intent?")),
    enableBeforeUnload: dirty || busy,
  });
  function close() {
    if (!dirty || window.confirm("Discard changes to this intent?")) cancel();
  }
  function submit() {
    if (readOnly || busy) return;
    try {
      const document = draft.document.map((section, index) => {
        if (!(index in dataText)) return section;
        const raw = dataText[index].trim();
        if (!raw) {
          const { data: _data, ...rest } = section;
          return rest;
        }
        const data: unknown = JSON.parse(raw);
        if (!data || Array.isArray(data) || typeof data !== "object")
          throw Error("Section data must be a JSON object.");
        return { ...section, data: data as Record<string, unknown> };
      });
      setError("");
      save({ ...draft, document });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Invalid section data.");
    }
  }
  return (
    <form
      id="intent-document-editor"
      className="intent-editor"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <PageActions>
        <Button variant="quiet" type="button" disabled={busy} onClick={close}>
          Cancel
        </Button>
        <Button
          variant="primary"
          type="submit"
          form="intent-document-editor"
          disabled={busy || readOnly || !draft.title.trim()}
        >
          {busy ? "Saving…" : "Save"}
        </Button>
      </PageActions>
      {error && <p role="alert">{error}</p>}
      <fieldset disabled={busy || readOnly}>
        <h2>Edit intent</h2>
        {(
          [
            ["title", "Title"],
            ["want", "What somebody wants"],
            ["short", "Summary"],
            ["writtenBy", "Written by"],
          ] as const
        ).map(([key, label]) => (
          <label key={key}>
            {label}
            {key === "want" || key === "short" ? (
              <textarea
                rows={3}
                value={draft[key]}
                onChange={(e) => setDraft({ ...draft, [key]: e.target.value })}
              />
            ) : (
              <input
                value={draft[key]}
                onChange={(e) => setDraft({ ...draft, [key]: e.target.value })}
              />
            )}
          </label>
        ))}
        <h3>Summary points</h3>
        {draft.points.map((point, i) => (
          <fieldset key={i}>
            <legend>Point {i + 1}</legend>
            {(["title", "body"] as const).map((key) => (
              <label key={key}>
                {key === "title" ? "Point title" : "Body"}
                <textarea
                  rows={2}
                  value={point[key]}
                  onChange={(e) =>
                    setDraft({
                      ...draft,
                      points: draft.points.map((v, n) =>
                        n === i ? { ...v, [key]: e.target.value } : v,
                      ),
                    })
                  }
                />
              </label>
            ))}
            <Button
              variant="quiet"
              onClick={() =>
                setDraft({
                  ...draft,
                  points: draft.points.filter((_, n) => n !== i),
                })
              }
            >
              Remove point
            </Button>
          </fieldset>
        ))}
        <Button
          variant="quiet"
          onClick={() =>
            setDraft({
              ...draft,
              points: [...draft.points, { title: "", body: "" }],
            })
          }
        >
          Add point
        </Button>
        <h3>Document sections</h3>
        {draft.document.map((section, i) => (
          <fieldset key={i}>
            <legend>Section {i + 1}</legend>
            {(["title", "body", "type"] as const).map((key) => (
              <label key={key}>
                {key === "title"
                  ? "Section title"
                  : key === "body"
                    ? "Body"
                    : "Section type"}
                <textarea
                  rows={key === "body" ? 4 : 1}
                  value={section[key] ?? ""}
                  onChange={(e) =>
                    setDraft({
                      ...draft,
                      document: draft.document.map((v, n) =>
                        n === i ? { ...v, [key]: e.target.value } : v,
                      ),
                    })
                  }
                />
              </label>
            ))}
            <label>
              Items (one per line)
              <textarea
                rows={3}
                value={(section.items ?? []).join("\n")}
                onChange={(e) =>
                  setDraft({
                    ...draft,
                    document: draft.document.map((v, n) =>
                      n === i ? { ...v, items: e.target.value.split("\n") } : v,
                    ),
                  })
                }
              />
            </label>
            <Checkbox
              label="Unresolved question"
              checked={section.open ?? false}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  document: draft.document.map((v, n) =>
                    n === i ? { ...v, open: e.target.checked } : v,
                  ),
                })
              }
            />
            <details>
              <summary>Structured data</summary>
              <label>
                Section data (JSON object)
                <textarea
                  rows={5}
                  value={
                    dataText[i] ??
                    (section.data ? JSON.stringify(section.data, null, 2) : "")
                  }
                  onChange={(e) =>
                    setDataText({ ...dataText, [i]: e.target.value })
                  }
                />
              </label>
            </details>
            <Button
              variant="quiet"
              onClick={() => {
                setDraft({
                  ...draft,
                  document: draft.document.filter((_, n) => n !== i),
                });
                setDataText(
                  Object.fromEntries(
                    Object.entries(dataText)
                      .filter(([key]) => Number(key) !== i)
                      .map(([key, value]) => [
                        Number(key) > i ? Number(key) - 1 : Number(key),
                        value,
                      ]),
                  ),
                );
              }}
            >
              Remove section
            </Button>
          </fieldset>
        ))}
        <Button
          variant="quiet"
          onClick={() =>
            setDraft({
              ...draft,
              document: [...draft.document, { title: "", body: "" }],
            })
          }
        >
          Add section
        </Button>
        <h3>Facts</h3>
        {draft.facts.map((fact, i) => (
          <fieldset key={i}>
            <legend>Fact {i + 1}</legend>
            {(["label", "value"] as const).map((key) => (
              <label key={key}>
                {key === "label" ? "Label" : "Value"}
                <input
                  value={fact[key]}
                  onChange={(e) =>
                    setDraft({
                      ...draft,
                      facts: draft.facts.map((v, n) =>
                        n === i ? { ...v, [key]: e.target.value } : v,
                      ),
                    })
                  }
                />
              </label>
            ))}
            <Button
              variant="quiet"
              onClick={() =>
                setDraft({
                  ...draft,
                  facts: draft.facts.filter((_, n) => n !== i),
                })
              }
            >
              Remove fact
            </Button>
          </fieldset>
        ))}
        <Button
          variant="quiet"
          onClick={() =>
            setDraft({
              ...draft,
              facts: [...draft.facts, { label: "", value: "" }],
            })
          }
        >
          Add fact
        </Button>
      </fieldset>
    </form>
  );
}
