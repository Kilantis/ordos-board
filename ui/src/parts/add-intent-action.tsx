import { Plus } from "@kilantis/sienna/components/icons";
import { useRef, useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@kilantis/sienna/components/Button";
import { Drawer } from "./drawer";
import { PageActions } from "../shell/page-actions";
import { useAllowed } from "../shell/permissions";
import { createIntent } from "../api/api";
import { errorMessage } from "../api/errors";
export function AddIntentAction({ children, onOpen }: { children?: ReactNode; onOpen?: () => void }) {
  const can = useAllowed();
  const mayCreate = can("create-intent") === true;
  const cache = useQueryClient();
  const [open, setOpen] = useState(false);
  const [title, setTitle] = useState("");
  const [want, setWant] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <>
      <PageActions>
        {mayCreate && (
          <Button variant="quiet" aria-expanded={open} onClick={() => { onOpen?.(); setOpen(true); }}>
            <Plus /> Add intent
          </Button>
        )}
        {children}
      </PageActions>
      {mayCreate && open && (
        <AddIntent
          {...{
            busy,
            title,
            want,
            error,
            setTitle,
            setWant,
          }}
          onClose={() => {
            setOpen(false);
            setTitle("");
            setWant("");
            setError("");
          }}
          add={() =>
            void (async () => {
              if (busy) return;
              setBusy(true);
              setError("");
              const result = await createIntent(title, want);
              setBusy(false);
              if (!result.ok) {
                setError(errorMessage(result.error));
                return;
              }
              setOpen(false);
              setTitle("");
              setWant("");
              await cache.invalidateQueries();
            })()
          }
        />
      )}
    </>
  );
}

function AddIntent({
  busy,
  title,
  want,
  error,
  setTitle,
  setWant,
  onClose,
  add,
}: {
  busy: boolean;
  title: string;
  want: string;
  error: string;
  setTitle: (value: string) => void;
  setWant: (value: string) => void;
  onClose: () => void;
  add: () => void;
}) {
  const frame = useRef<HTMLDialogElement>(null);
  const dirty = title !== "" || want !== "";
  return (
    <Drawer
      frame={frame}
      title="Add an intent"
      busy={busy}
      dirty={dirty}
      onClose={onClose}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (!busy && title.trim()) add();
        }}
      >
        <fieldset disabled={busy}>
          <label>
            Title
            <input
              aria-label="New intent title"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
            />
          </label>
          <label>
            What somebody wants
            <input
              aria-label="What somebody wants"
              value={want}
              onChange={(e) => setWant(e.target.value)}
            />
          </label>
          {error !== "" && <p role="alert">{error}</p>}
          <div className="drawer-actions">
            <Button
              variant="primary"
              type="submit"
              disabled={busy || !title.trim()}
            >
              {busy ? "Writing…" : "Add to the roadmap"}
            </Button>
            <Button
              variant="quiet"
              type="button"
              onClick={() =>
                frame.current?.dispatchEvent(
                  new Event("cancel", { cancelable: true }),
                )
              }
            >
              Cancel
            </Button>
          </div>
        </fieldset>
      </form>
    </Drawer>
  );
}
