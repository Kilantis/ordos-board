import { useAllowed } from "./shell/permissions";
import { processDefinition } from "./api/api";
import type { ProcessDefinition, IntentState, ProcessState } from "./api/api";
import { useApiQuery } from "./shell/queries";

export function useProcessDefinition(): ProcessDefinition | undefined {
  const allowed = useAllowed()("get-process") === true;
  const query = useApiQuery(["process"], processDefinition, allowed);
  return allowed && query.data?.ok ? query.data.value : undefined;
}

/** Every configured state, in the order the process declares them. */
export function allStates(
  process: ProcessDefinition | undefined,
): ProcessState[] {
  return [...(process?.stages ?? []), ...(process?.exceptionStates ?? [])];
}

/** The state an intent is in, or nothing when the process no longer has it. */
export function stage(
  process: ProcessDefinition | undefined,
  state: IntentState,
): ProcessState | undefined {
  return allStates(process).find((entry) => entry.key === state);
}

/** What a state is called. A state the process has dropped keeps its key. */
export function stateName(
  process: ProcessDefinition | undefined,
  state: IntentState,
): string {
  return stage(process, state)?.name ?? state;
}
