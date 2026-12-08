import { stateName } from "../process";
import type { ProcessDefinition } from "../api/api";
export function Pipeline({
  processDefinition,
  state,
}: {
  processDefinition?: ProcessDefinition;
  state: string;
}) {
  const here =
    processDefinition?.stages.findIndex((s) => s.key === state) ?? -1;
  return (
    <span className="pipeline" aria-label={`State: ${state}`}>
      <span className="pipeline-name">
        {stateName(processDefinition, state)}
      </span>
      <span className="pipeline-dots">
        {processDefinition?.stages.map((s, i) => (
          <i
            key={s.key}
            title={`${s.name}: ${i === here ? "current" : here >= 0 && i < here ? "earlier state" : "later state"}`}
            data-reached={
              i === here ? "now" : here >= 0 && i < here ? "done" : "later"
            }
          />
        ))}
      </span>
    </span>
  );
}
