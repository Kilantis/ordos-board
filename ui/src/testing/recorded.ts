import type { Proof } from "../api/api";
import example from "../../../docs/formats/proof.example.json";
export type Recorded = Omit<
  Proof,
  "archived" | "updatedAt" | "intent" | "unread"
>;
export const recorded: Recorded = {
  ...example,
  id: "ORD-42",
  title: "A job runs in a container of its own",
  verdict: "passed",
  recorded: "21 Aug 18:12",
  sections: example.sections as Proof["sections"],
};
