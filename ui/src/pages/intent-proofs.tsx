import type { ReactElement } from "react";
import { Note } from "../parts/note";
import { OneProof } from "./proof";

/** The current proof for an intent. */
export function IntentProofs({
  intent,
  exists,
}: {
  intent: string;
  exists: boolean;
}): ReactElement {
  if (!exists) return <Note>No proof recorded yet.</Note>;
  return <OneProof intent={intent} />;
}
