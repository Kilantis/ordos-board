import { Button } from "@kilantis/sienna/components/Button";
import { useState } from "react";
import { useAllowed } from "../shell/permissions";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { signingKey, rotateSigningKey } from "../api/configuration";
import { PageFrame } from "../parts/page-frame";
import { PageActions } from "../shell/page-actions";
import "./settings.css";
import "./settings-editor.css";

export function SigningKey() {
  const cache = useQueryClient();
  const can = useAllowed();
  const mayRead = can("get-signing-key") === true;
  const mayRotate = can("rotate-signing-key") === true;
  const q = useQuery({
    queryKey: ["signing-key"],
    queryFn: signingKey,
    enabled: mayRead,
  });
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");

  async function rotate() {
    if (
      busy ||
      !q.data ||
      !window.confirm("Rotate the signing key used for outgoing calls?")
    )
      return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await rotateSigningKey(q.data.account);
      await cache.invalidateQueries({ queryKey: ["signing-key"] });
      setNotice("Signing key rotated.");
    } catch (thrown) {
      setError(
        thrown instanceof Error ? thrown.message : "Could not rotate the key.",
      );
    } finally {
      setBusy(false);
    }
  }

  return (
    <PageFrame page="settings">
      {mayRotate && (
        <PageActions>
          <Button
            variant="primary"
            type="submit"
            disabled={busy || !q.data}
            onClick={() => void rotate()}
          >
            {busy ? "Rotating…" : "Rotate key"}
          </Button>
        </PageActions>
      )}
      <section className="settings-detail machine-section">
        {q.data ? (
          <>
            <label>
              Public key
              <textarea
                rows={4}
                readOnly
                value={q.data.publicKey}
                onFocus={(event) => event.target.select()}
              />
            </label>
            <p className="settings-caption">
              Account: {q.data.account} · Key ID: {q.data.keyId}
            </p>
          </>
        ) : (
          <p className="settings-caption">
            {q.isError
              ? "Could not read the signing key."
              : "Reading the signing key…"}
          </p>
        )}
        {error !== "" && <p role="alert">{error}</p>}
        <p role="status">{notice}</p>
      </section>
    </PageFrame>
  );
}
