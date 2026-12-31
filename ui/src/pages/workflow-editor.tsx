import { Plus } from "@kilantis/sienna/components/icons";
import { Button } from "@kilantis/sienna/components/Button";
import { Menu } from "@kilantis/sienna/components/Menu";
import { useState } from "react";
import { useBlocker } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { parseDocument, stringify } from "yaml";
import {
  processStates,
  saveProcessStates,
  processErrors,
  type EditableState,
  type ProcessStates,
} from "../api/configuration";
import { PageFrame } from "../parts/page-frame";
import { PageActions } from "../shell/page-actions";
import { PresentationSwitch } from "../parts/presentation-switch";
import { useAllowed } from "../shell/permissions";
import "./settings.css";
import "./settings-editor.css";

interface Split {
  stages: EditableState[];
  outside: EditableState[];
}

function splitOf(states: EditableState[]): Split {
  return {
    stages: states.filter((one) => !one.outside),
    outside: states.filter((one) => one.outside),
  };
}

/** A state removed from the draft, waiting for a save to say where its
 * intents move. */
interface RemovedState {
  state: EditableState;
  index: number;
  to: string;
}

export function ProcessEditor() {
  const q = useQuery({ queryKey: ["process-states"], queryFn: processStates });
  return (
    <PageFrame page="settings">
      {q.data ? (
        <Editor initial={q.data} />
      ) : (
        <p>
          {q.isError ? "Could not read the process." : "Reading the process…"}
        </p>
      )}
    </PageFrame>
  );
}

function Editor({ initial }: { initial: ProcessStates }) {
  const cache = useQueryClient();
  const can = useAllowed();
  const maySave = can("save-process") === true;
  const [version, setVersion] = useState(initial.version);
  const [baseline, setBaseline] = useState(() => splitOf(initial.states));
  const [stages, setStages] = useState(baseline.stages);
  const [outside, setOutside] = useState(baseline.outside);
  const [pending, setPending] = useState<RemovedState[]>([]);
  const [yaml, setYaml] = useState(false);
  const [source, setSource] = useState("");
  const [invalid, setInvalid] = useState("");
  const [drag, setDrag] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);

  const states = [...stages, ...outside];
  const dirty =
    JSON.stringify(states) !==
      JSON.stringify([...baseline.stages, ...baseline.outside]) ||
    pending.length > 0;
  const errors = processErrors(states);
  const blocked = Boolean(invalid);

  useBlocker({
    shouldBlockFn: () =>
      (dirty || blocked) &&
      !window.confirm("Leave this page and discard unsaved process changes?"),
    enableBeforeUnload: dirty || blocked,
  });

  function removeState(state: EditableState) {
    if (!maySave || busy) return;
    const remaining = states.filter((one) => one.key !== state.key);
    if (!remaining.length) return;
    setStages(stages.filter((one) => one.key !== state.key));
    setOutside(outside.filter((one) => one.key !== state.key));
    const updates = pending.map((removed) =>
      removed.to === state.key ? { ...removed, to: remaining[0].key } : removed,
    );
    if (
      [...baseline.stages, ...baseline.outside].some(
        (saved) => saved.key === state.key,
      )
    ) {
      updates.push({
        state,
        index: (state.outside ? outside : stages).findIndex(
          (s) => s.key === state.key,
        ),
        to: remaining[0].key,
      });
    }
    setPending(updates);
    setNotice("");
  }
  function undoRemove(key: string) {
    if (!maySave || busy) return;
    const found = pending.find((one) => one.state.key === key);
    if (!found) return;
    setPending(pending.filter((one) => one.state.key !== key));
    const restored = [...(found.state.outside ? outside : stages)];
    restored.splice(found.index, 0, found.state);
    if (found.state.outside) setOutside(restored);
    else setStages(restored);
  }
  function reorder(key: string, to: number) {
    if (!maySave || busy) return;
    const rows = [...stages];
    const from = rows.findIndex((one) => one.key === key);
    if (from < 0 || to < 0 || to >= rows.length) return;
    rows.splice(to, 0, ...rows.splice(from, 1));
    setStages(rows);
  }
  function add(isOutside = false) {
    const s: EditableState = {
      key: crypto.randomUUID(),
      name: `New state ${stages.length + outside.length + 1}`,
      outside: isOutside,
    };
    if (isOutside) setOutside([...outside, s]);
    else setStages([...stages, s]);
  }
  function editName(key: string, name: string) {
    setStages(stages.map((s) => (s.key === key ? { ...s, name } : s)));
    setOutside(outside.map((s) => (s.key === key ? { ...s, name } : s)));
  }
  async function save() {
    if (!maySave || busy || errors.length || blocked) return;
    setBusy(true);
    setError("");
    try {
      const reassign = Object.fromEntries(
        pending.map((p) => [p.state.key, p.to]),
      );
      const saved = await saveProcessStates(states, version, reassign);
      const next = splitOf(saved.states);
      setBaseline(next);
      setStages(next.stages);
      setOutside(next.outside);
      setPending([]);
      setVersion(saved.version);
      await Promise.all([
        cache.invalidateQueries({ queryKey: ["process"] }),
        cache.invalidateQueries({ queryKey: ["process-states"] }),
      ]);
      setNotice("Process saved.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save.");
    } finally {
      setBusy(false);
    }
  }
  function discard() {
    setStages(baseline.stages);
    setOutside(baseline.outside);
    setPending([]);
    setError("");
    setInvalid("");
    setYaml(false);
    setRevision((r) => r + 1);
    setNotice("Changes discarded.");
  }

  function row(s: EditableState, i: number, isOutside = false) {
    return (
      <div
        className="inline-step"
        key={s.key}
        data-step-index={isOutside ? undefined : i}
        data-dragging={drag === s.key}
        onDragOver={(e) => e.preventDefault()}
        onDrop={() => {
          if (!isOutside && drag) reorder(drag, i);
          setDrag(undefined);
        }}
      >
        {!isOutside ? (
          <button
            className="drag-handle"
            draggable={maySave && !busy}
            disabled={!maySave || busy}
            title="Drag to reorder · Alt + arrow keys"
            aria-label={`Reorder ${s.name}`}
            onPointerDown={(e) => {
              if (e.pointerType === "touch") {
                e.currentTarget.setPointerCapture(e.pointerId);
                setDrag(s.key);
              }
            }}
            onPointerUp={(e) => {
              if (e.pointerType === "touch") {
                const target = document
                  .elementFromPoint(e.clientX, e.clientY)
                  ?.closest<HTMLElement>("[data-step-index]");
                if (target) reorder(s.key, Number(target.dataset.stepIndex));
                setDrag(undefined);
              }
            }}
            onPointerCancel={() => setDrag(undefined)}
            onDragStart={(e) => {
              setDrag(s.key);
              e.dataTransfer.setData("text/plain", s.key);
            }}
            onDragEnd={() => setDrag(undefined)}
            onKeyDown={(e) => {
              if (e.altKey && ["ArrowUp", "ArrowDown"].includes(e.key)) {
                e.preventDefault();
                reorder(s.key, i + (e.key === "ArrowUp" ? -1 : 1));
              }
            }}
          >
            ⠿
          </button>
        ) : (
          <span className="outside-mark">⊘</span>
        )}
        <input
          aria-label={`State name ${s.key}`}
          value={s.name}
          readOnly={!maySave || busy}
          onChange={(e) => editName(s.key, e.target.value)}
        />
        {maySave && (
          <Menu
            label={`Actions for ${s.name}`}
            items={[
              ...(!isOutside
                ? [
                    {
                      key: "up",
                      label: "Move up",
                      disabled: busy || i === 0,
                      onSelect: () => reorder(s.key, i - 1),
                    },
                    {
                      key: "down",
                      label: "Move down",
                      disabled: busy || i === stages.length - 1,
                      onSelect: () => reorder(s.key, i + 1),
                    },
                  ]
                : []),
              {
                key: "remove",
                label: `Remove ${s.name}`,
                danger: true,
                disabled: busy || states.length <= 1,
                onSelect: () => removeState(s),
              },
            ]}
          />
        )}
      </div>
    );
  }

  return (
    <>
      <PageActions>
        <PresentationSwitch
          label="Process view"
          yaml={yaml}
          standardDisabled={!!invalid}
          onStandard={() => setYaml(false)}
          onYaml={() => {
            if (!yaml) {
              setSource(processYaml(states));
              setYaml(true);
            }
          }}
        />
      </PageActions>
      {yaml ? (
        <label className="workflow-yaml">
          Process YAML
          <textarea
            aria-label="Process YAML"
            className="yaml-editor"
            rows={20}
            spellCheck={false}
            value={source}
            readOnly={!maySave || busy}
            onChange={(e) => {
              setSource(e.target.value);
              try {
                const parsed = parseProcess(e.target.value);
                if (parsed.some((state) => pending.some((removed) => removed.state.key === state.key)))
                  throw Error("Use Undo to restore a state marked for removal.");
                const parsedKeys = new Set(parsed.map((s) => s.key));
                const dropped = states.filter((s) => !parsedKeys.has(s.key));
                if (dropped.length)
                  throw Error(
                    `Remove a state from its row menu, not from the YAML: ${dropped
                      .map((s) => s.name)
                      .join(", ")}.`,
                  );
                const split = splitOf(parsed);
                setStages(split.stages);
                setOutside(split.outside);
                setInvalid("");
              } catch (e) {
                setInvalid(
                  e instanceof Error ? e.message : "Invalid process YAML",
                );
              }
            }}
          />
        </label>
      ) : (
        <>
          <div className="settings-section-heading">
            <h3>Sequence</h3>
            <Button
              variant="quiet"
              type="button"
              disabled={!maySave || busy}
              onClick={() => add()}
            >
              <Plus /> Add state
            </Button>
          </div>
          <div className="inline-steps">{stages.map((s, i) => row(s, i))}</div>
          <div className="settings-section-heading">
            <h3>Outside the sequence</h3>
            <Button
              variant="quiet"
              type="button"
              disabled={!maySave || busy}
              onClick={() => add(true)}
            >
              <Plus /> Add outside state
            </Button>
          </div>
          <div className="inline-steps">
            {outside.map((s, i) => row(s, i, true))}
          </div>
          {pending.length > 0 && (
            <>
              <div className="settings-section-heading">
                <h3>To be removed</h3>
              </div>
              <p className="settings-caption">
                Removed once you save. Existing intents in a removed state move
                to the state you pick here.
              </p>
              <div className="inline-steps">
                {pending.map((p) => (
                  <div className="inline-step pending-state" key={p.state.key}>
                    <span className="pending-state-was">{p.state.name}</span>
                    <span className="pending-state-arrow" aria-hidden="true">
                      →
                    </span>
                    <select
                      aria-label={`Move ${p.state.name}'s intents to`}
                      disabled={!maySave || busy}
                      value={p.to}
                      onChange={(e) =>
                        setPending(
                          pending.map((one) =>
                            one.state.key === p.state.key
                              ? { ...one, to: e.target.value }
                              : one,
                          ),
                        )
                      }
                    >
                      {states.map((s) => (
                        <option key={s.key} value={s.key}>
                          {s.name}
                        </option>
                      ))}
                    </select>
                    <Button
                      variant="quiet"
                      type="button"
                      disabled={!maySave || busy}
                      onClick={() => undoRemove(p.state.key)}
                    >
                      Undo
                    </Button>
                  </div>
                ))}
              </div>
            </>
          )}
        </>
      )}
      {!!errors.length && (
        <ul className="settings-errors" role="alert">
          {errors.map((e, i) => (
            <li key={i}>{e}</li>
          ))}
        </ul>
      )}
      {(error || invalid) && <p role="alert">{error || invalid}</p>}
      {maySave && (
        <PageActions>
          <div className="settings-save" key={revision}>
            <span role="status">
              {dirty || blocked ? "Unsaved changes" : notice || "All changes saved"}
            </span>
            <Button
              variant="quiet"
              type="submit"
              disabled={(!dirty && !blocked) || busy}
              onClick={discard}
            >
              Discard
            </Button>
            <Button
              variant="primary"
              type="submit"
              disabled={!dirty || busy || !!errors.length || !!blocked}
              onClick={() => void save()}
            >
              {busy ? "Saving…" : "Save changes"}
            </Button>
          </div>
        </PageActions>
      )}
    </>
  );
}

function processYaml(states: EditableState[]): string {
  const rows = (list: EditableState[]) =>
    list.map((s) => ({
      id: s.key,
      name: s.name,
      ...(s.note ? { note: s.note } : {}),
    }));
  const { stages, outside } = splitOf(states);
  return stringify({ steps: rows(stages), outside: rows(outside) });
}

function parseProcess(source: string): EditableState[] {
  const doc = parseDocument(source, { uniqueKeys: true });
  if (doc.errors.length) throw Error(doc.errors[0].message);
  const value = doc.toJS({ maxAliasCount: 20 });
  if (
    !value ||
    Array.isArray(value) ||
    typeof value !== "object" ||
    Object.keys(value).some((k) => !["steps", "outside"].includes(k)) ||
    !Array.isArray(value.steps) ||
    !Array.isArray(value.outside)
  )
    throw Error("Process YAML needs steps and outside lists.");
  const rows = (
    list: Record<string, unknown>[],
    isOutside: boolean,
  ): EditableState[] =>
    list.map((s) => {
      if (
        !s ||
        typeof s !== "object" ||
        Object.keys(s).some((k) => !["id", "name", "note"].includes(k)) ||
        typeof s.id !== "string" ||
        typeof s.name !== "string" ||
        (s.note !== undefined && typeof s.note !== "string")
      )
        throw Error("Each step needs id and name.");
      return {
        key: s.id,
        name: s.name,
        outside: isOutside,
        note: typeof s.note === "string" ? s.note : undefined,
      };
    });
  return [...rows(value.steps, false), ...rows(value.outside, true)];
}
