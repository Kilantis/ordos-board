import { Button } from "@kilantis/sienna/components/Button";
import { useState } from "react";
import { useBlocker } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { PageFrame } from "../parts/page-frame";
import { PageActions } from "../shell/page-actions";
import { useAllowed } from "../shell/permissions";
import {
  readSettings,
  saveSettings,
  type Settings as SettingsData,
} from "../api/configuration";
import "./settings.css";
import "./settings-editor.css";

export function Settings() {
  const q = useQuery({ queryKey: ["settings"], queryFn: readSettings });
  return (
    <PageFrame page="settings">
      {q.data ? (
        <Editor initial={q.data} />
      ) : (
        <p>{q.isError ? "Could not read settings." : "Reading settings…"}</p>
      )}
    </PageFrame>
  );
}

function Editor({ initial }: { initial: SettingsData }) {
  const cache = useQueryClient();
  const can = useAllowed();
  const maySave = can("save-settings") === true;
  const [version, setVersion] = useState(initial.version);
  const [baseline, setBaseline] = useState({
    uploadLimit: initial.uploadLimit,
    ordosAddress: initial.ordosAddress,
    idPrefix: initial.idPrefix,
  });
  const [draft, setDraft] = useState(baseline);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const dirty = JSON.stringify(draft) !== JSON.stringify(baseline);
  const errors: string[] = [];
  if (!Number.isSafeInteger(draft.uploadLimit) || draft.uploadLimit < 1)
    errors.push("Upload limit must be a positive whole number of bytes.");

  useBlocker({
    shouldBlockFn: () =>
      dirty && !window.confirm("Leave this page and discard unsaved settings?"),
    enableBeforeUnload: dirty,
  });

  async function save() {
    if (busy || errors.length) return;
    setBusy(true);
    setError("");
    try {
      const saved = await saveSettings(draft, version);
      const next = {
        uploadLimit: saved.uploadLimit,
        ordosAddress: saved.ordosAddress,
        idPrefix: saved.idPrefix,
      };
      setBaseline(next);
      setDraft(next);
      setVersion(saved.version);
      await cache.invalidateQueries({ queryKey: ["settings"] });
      setNotice("Settings saved.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <fieldset className="settings-fields" disabled={busy || !maySave}>
        <label>
          Maximum attachment size (MiB)
          <input
            type="number"
            min="1"
            value={draft.uploadLimit / 1048576}
            onChange={(e) =>
              setDraft({
                ...draft,
                uploadLimit: Number(e.target.value) * 1048576,
              })
            }
          />
        </label>
        <label>
          ordos address
          <input
            value={draft.ordosAddress}
            onChange={(e) => setDraft({ ...draft, ordosAddress: e.target.value })}
          />
        </label>
        <label>
          Intent identifier prefix
          <input
            value={draft.idPrefix}
            onChange={(e) => setDraft({ ...draft, idPrefix: e.target.value })}
          />
        </label>
      </fieldset>
      {!!errors.length && (
        <ul className="settings-errors" role="alert">
          {errors.map((e, i) => (
            <li key={i}>{e}</li>
          ))}
        </ul>
      )}
      {error && <p role="alert">{error}</p>}
      {maySave && (
        <PageActions>
          <div className="settings-save">
            <span role="status">
              {dirty ? "Unsaved changes" : notice || "All changes saved"}
            </span>
            <Button
              variant="quiet"
              type="submit"
              disabled={!dirty || busy}
              onClick={() => {
                setDraft(baseline);
                setError("");
                setNotice("Changes discarded.");
              }}
            >
              Discard
            </Button>
            <Button
              variant="primary"
              type="submit"
              disabled={!dirty || busy || !!errors.length}
              onClick={() => void save()}
            >
              {busy ? "Saving…" : "Save settings"}
            </Button>
          </div>
        </PageActions>
      )}
    </>
  );
}
