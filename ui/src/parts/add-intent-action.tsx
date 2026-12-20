import { Plus } from "@kilantis/sienna/components/icons";
import { useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@kilantis/sienna/components/Button";
import { AddIntent } from "../pages/roadmap";
import { PageActions } from "../shell/page-actions";
import { useAllowed } from "../shell/permissions";
import { createIntent } from "../api/api";
import { errorMessage } from "../api/errors";
export function AddIntentAction({ children }: { children?: ReactNode }) {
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
          <Button variant="quiet" onClick={() => setOpen(true)}>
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
          onClose={() => setOpen(false)}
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
