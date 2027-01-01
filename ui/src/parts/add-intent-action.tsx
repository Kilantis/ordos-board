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
  const [open, setOpen] = useState(false);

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
      {mayCreate && open && <AddIntent onClose={() => setOpen(false)} />}
    </>
  );
}

function AddIntent({ onClose }: { onClose: () => void }) {
  const cache = useQueryClient();
  const [title, setTitle] = useState("");
  const [want, setWant] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const frame = useRef<HTMLDialogElement>(null);
  const dirty = title !== "" || want !== "";

  async function add() {
    if (busy || !title.trim()) return;
    setBusy(true);
    setError("");
    const result = await createIntent(title, want);
    if (!result.ok) {
      setBusy(false);
      setError(errorMessage(result.error));
      return;
    }
    onClose();
    await cache.invalidateQueries();
  }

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
          void add();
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
            Desired outcome
            <input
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
