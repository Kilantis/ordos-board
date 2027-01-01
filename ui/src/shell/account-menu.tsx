import { Button } from "@kilantis/sienna/components/Button";
import { AccountMenu as SharedAccountMenu } from "@kilantis/sienna/components/AccountMenu";
import { useRef, useState } from "react";
import { signOut } from "../api/api";
import { changePassword } from "../api/configuration";
import { ApiFailure } from "../api/http";
import { errorMessage } from "../api/errors";
import { queryClient } from "./queries";
import { useNavigate } from "@tanstack/react-router";
import { Drawer } from "../parts/drawer";

export function AccountMenu({ account }: { account?: string }) {
  const go = useNavigate();
  const [signOutError, setSignOutError] = useState(false);
  const [changing, setChanging] = useState(false);
  return (
    <>
      <SharedAccountMenu
        name={account ?? "…"}
        label="Account menu"
        items={[
          {
            key: "password",
            label: "Change password",
            onSelect: () => setChanging(true),
          },
          {
            key: "sign-out",
            label: "Sign out",
            onSelect: () => {
              void (async () => {
                try {
                  await signOut();
                } catch (thrown) {
                  // Without a session there is nothing left to end.
                  if (
                    !(thrown instanceof ApiFailure) ||
                    thrown.error.code !== "FORBIDDEN"
                  ) {
                    setSignOutError(true);
                    return;
                  }
                }
                queryClient.clear();
                await go({ to: "/sign-in", ignoreBlocker: true });
              })();
            },
          },
        ]}
      />
      {signOutError && <p role="alert">Sign-out failed. Your session may still be active.</p>}
      {changing && <ChangePassword onClose={() => setChanging(false)} />}
    </>
  );
}

function ChangePassword({ onClose }: { onClose: () => void }) {
  const go = useNavigate();
  const frame = useRef<HTMLDialogElement>(null);
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const matching = next !== "" && next === confirm;
  const dirty = current !== "" || next !== "" || confirm !== "";

  async function submit(): Promise<void> {
    if (busy || !matching || current === "") return;
    setBusy(true);
    setError("");
    try {
      await changePassword(current, next);
      frame.current?.close();
      queryClient.clear();
      await go({ to: "/sign-in", ignoreBlocker: true });
    } catch (thrown) {
      setError(
        thrown instanceof ApiFailure
          ? errorMessage(thrown.error)
          : "Could not change the password.",
      );
    } finally {
      setBusy(false);
    }
  }

  return (
    <Drawer
      frame={frame}
      title="Change password"
      busy={busy}
      dirty={dirty}
      onClose={onClose}
    >
      <p className="drawer-caption">
        Changing your password ends every session you hold, including this one.
      </p>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <fieldset disabled={busy}>
          <label>
            Current password
            <input
              type="password"
              aria-label="Current password"
              autoComplete="current-password"
              value={current}
              onChange={(event) => setCurrent(event.target.value)}
            />
          </label>
          <div className="drawer-pair">
            <label>
              New password
              <input
                type="password"
                aria-label="New password"
                autoComplete="new-password"
                value={next}
                onChange={(event) => setNext(event.target.value)}
              />
            </label>
            <label>
              Confirm password
              <input
                type="password"
                aria-label="Confirm password"
                autoComplete="new-password"
                value={confirm}
                onChange={(event) => setConfirm(event.target.value)}
              />
            </label>
          </div>
          {confirm !== "" && !matching && (
            <p role="alert">Passwords do not match</p>
          )}
          {error !== "" && <p role="alert">{error}</p>}
          <div className="drawer-actions">
            <Button
              variant="primary"
              type="submit"
              disabled={busy || !matching || current === ""}
            >
              {busy ? "Changing…" : "Change password"}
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
