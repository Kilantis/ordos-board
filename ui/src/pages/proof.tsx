import { useRef, useState } from "react";
import type { ReactElement } from "react";
import { proof } from "../api/api";
import type { Proof, ProofSection } from "../api/api";
import { errorMessage } from "../api/errors";
import { Note } from "../parts/note";
import { DocumentNavigation } from "../parts/document-navigation";
import { useApiQuery } from "../shell/queries";
import { Arrow } from "../parts/arrow";
import { RecordedData, RecordedText, ResultBadge, Step } from "./step";
import "./proof.css";

export function OneProof({ intent }: { intent: string }): ReactElement {
  const answer = useApiQuery(["proof", intent], () => proof(intent));
  if (answer.data === undefined) return <Note>Loading proof…</Note>;
  if (!answer.data.ok)
    return <Note error>{errorMessage(answer.data.error)}</Note>;
  return <ProofDocument proofData={answer.data.value} />;
}

function ProofDocument({ proofData }: { proofData: Proof }): ReactElement {
  const doc = useRef<HTMLDivElement>(null);
  const [expanded, setExpanded] = useState(false);
  return (
    <div className="embedded-proof" data-page="proof">
      <div className="document-layout">
        <DocumentNavigation
          label="Proof sections"
          sections={proofData.sections.map((section, i) => ({
            id: `proof-section-${i}`,
            title: section.title,
          }))}
        />
        <div className="doc" ref={doc}>
          <div className="proof-reading-header">
            <h2 className="proof-title">{proofData.title}</h2>
            <button
              className="proof-fold-toggle"
              onClick={() => {
                doc.current?.querySelectorAll("details").forEach((el) => {
                  el.open = !expanded;
                });
                setExpanded(!expanded);
              }}
            >
              {expanded ? "Fold" : "Unfold"} all
            </button>
          </div>
          <ResultBadge status={proofData.verdict} />
          {proofData.summary && <p>{proofData.summary}</p>}
          {proofData.sections.map((section, i) => (
            <Section key={i} section={section} index={i} />
          ))}
        </div>
      </div>
    </div>
  );
}

function Section({
  section,
  index,
}: {
  section: ProofSection;
  index: number;
}): ReactElement {
  const known = ["scenarios", "text", "changes"].includes(section.type);
  return (
    <details className="sec" id={`proof-section-${index}`}>
      <summary>
        <h2>{section.title}</h2>
        {section.surface && <span className="surf">{section.surface}</span>}
        <Arrow />
      </summary>
      <RecordedText value={section.body} />
      {section.type === "scenarios" ? (
        (section.scenarios ?? []).map((scenario) => (
          <details className="proof-scenario" key={scenario.id}>
            <summary>
              <span className="r__t">{scenario.title}</span>
              <span className="r__r">
                <ResultBadge status={scenario.status} />
                <Arrow />
              </span>
            </summary>
            <div className="r__b">
              <RecordedText value={scenario.test} />
              {Array.isArray(scenario.criteria) ? (
                <ul>
                  {scenario.criteria.map((criterion, index) => (
                    <li key={index}>
                      <RecordedText value={criterion} />
                    </li>
                  ))}
                </ul>
              ) : (
                <RecordedText value={scenario.criteria} />
              )}
              {scenario.steps.map((step, i) => (
                <Step key={i} step={step} />
              ))}
            </div>
          </details>
        ))
      ) : section.type === "changes" ? (
        <Changes data={section.data} />
      ) : (
        <RecordedData value={known ? section.data : section} />
      )}
    </details>
  );
}

function Changes({ data }: { data: unknown }): ReactElement {
  if (!Array.isArray(data)) return <RecordedData value={data} />;
  return (
    <div className="gwrap">
      <table className="grid">
        <thead>
          <tr>
            <th>Change</th>
            <th>Element</th>
            <th>Before</th>
            <th>After</th>
          </tr>
        </thead>
        <tbody>
          {data.map((change, i) => (
            <tr key={i}>
              <td>{change.change}</td>
              <td>
                {change.kind} <code>{change.name}</code>
                <RecordedText value={change.reason} />
              </td>
              <td>
                <RecordedData value={change.before} />
              </td>
              <td>
                <RecordedData value={change.after} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
