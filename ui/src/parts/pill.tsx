import { Status } from "@kilantis/sienna/components/Status";
import type { ReactElement } from "react";
import type { ProcessDefinition, IntentState } from "../api/api";
import { stateName } from "../process";

export function State({
  processDefinition,
  state,
  wide = false,
}: {
  processDefinition: ProcessDefinition | undefined;
  state: IntentState;
  wide?: boolean;
}): ReactElement {
  return (
    <span className={wide ? "board-state board-state--wide" : "board-state"}>
      <Status tone="neutral">{stateName(processDefinition, state)}</Status>
    </span>
  );
}
