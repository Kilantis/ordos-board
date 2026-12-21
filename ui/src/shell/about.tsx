import { Button } from "@kilantis/sienna/components/Button";
import { Dialog } from "@kilantis/sienna/components/Dialog";
import { useState } from "react";

export function AboutDialog({ onClose }: { onClose: () => void }) {
  const version = import.meta.env.VITE_BUILD_VERSION ?? "dev";
  const builtAt = import.meta.env.PROD ? import.meta.env.VITE_BUILD_TIME : undefined;
  const [feedback, setFeedback] = useState("");

  async function copy(): Promise<void> {
    const details = [`ordos-board UI ${version}`];
    if (builtAt) details.push(`Built at ${builtAt}`);
    try {
      await navigator.clipboard.writeText(details.join("\n"));
      setFeedback("Build information copied.");
    } catch {
      setFeedback("Select and copy the build information above manually.");
    }
  }

  return (
    <Dialog
      open
      title="About ordos-board"
      description="ordos-board tracks project roadmaps, intents, discussions and execution proofs from ordos."
      onClose={onClose}
      footer={
        <Button variant="primary" onClick={copy}>
          Copy build information
        </Button>
      }
    >
      <div>
        Interface build <strong style={{ overflowWrap: "anywhere" }}>{version}</strong>
      </div>
      {builtAt && (
        <div>
          Built on{" "}
          <time dateTime={builtAt}>
            {builtAt.replace("T", " ").replace("Z", " UTC")}
          </time>
        </div>
      )}
      <div role="status">{feedback}</div>
    </Dialog>
  );
}
