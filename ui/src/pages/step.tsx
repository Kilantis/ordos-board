import type { ReactElement } from "react";
import { Arrow } from "../parts/arrow";
import type { ProofStep } from "../api/api";

export function RecordedData({ value }: { value: unknown }): ReactElement {
  return (
    <pre className="pan">
      {typeof value === "string" ? value : JSON.stringify(value, null, 2)}
    </pre>
  );
}

function object(value: unknown): Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};
}

function Data({
  label,
  value,
  text = false,
}: {
  label: string;
  value: unknown;
  text?: boolean;
}): ReactElement | null {
  return value === undefined ? null : (
    <div>
      <h4>{label}</h4>
      {text && typeof value === "string" ? (
        <p className="stp__text">{value}</p>
      ) : (
        <RecordedData value={value} />
      )}
    </div>
  );
}

// Media stays on the application's origin; a proof cannot trigger requests to a third party.
function mediaURL(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  try {
    const url = new URL(value, window.location.origin);
    if (
      url.origin === window.location.origin &&
      ["http:", "https:"].includes(url.protocol) &&
      !url.username &&
      !url.password
    ) {
      url.searchParams.set("preview", "true");
      return url.href;
    }
  } catch {
    /* An invalid attachment reference is still displayed as text. */
  }
  return undefined;
}

export function Step({ step }: { step: ProofStep }): ReactElement {
  const data = step.data;
  let content: ReactElement;
  switch (step.type) {
    case "api": {
      const request = object(data.request);
      const response = object(data.response);
      content = (
        <>
          <Exchange title="Request" message={request} />
          <Exchange title="Response" message={response} />
        </>
      );
      break;
    }
    case "cli":
      content = (
        <>
          {["command", "stdin", "stdout", "stderr", "exit"].map((key) => (
            <Data key={key} label={key} value={data[key]} />
          ))}
        </>
      );
      break;
    case "sql": {
      const columns = Array.isArray(data.columns) ? data.columns : [];
      const rows = Array.isArray(data.rows) ? data.rows : [];
      content = (
        <>
          <Data label="Query" value={data.query} />
          <Data label="Parameters" value={data.parameters} />
          <div className="gwrap">
            <table>
              <thead>
                <tr>
                  {columns.map((column, i) => (
                    <th key={i}>{String(column)}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.map((row, i) => (
                  <tr key={i}>
                    {(Array.isArray(row) ? row : [row]).map((cell, j) => (
                      <td key={j}>
                        <RecordedData value={cell} />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      );
      break;
    }
    case "ui": {
      const image = mediaURL(data.screenshot);
      const video = mediaURL(data.video);
      content = (
        <>
          <Data label="URL" value={data.url} />
          <Data label="Action" value={data.action} text />
          <Data label="Observed result" value={data.observed} text />
          {image && (
            <img
              src={image}
              alt={step.title}
              loading="lazy"
              style={{ maxWidth: "100%" }}
            />
          )}
          {video && (
            <video
              src={video}
              controls
              preload="none"
              aria-label={step.title}
              style={{ maxWidth: "100%" }}
            />
          )}
          {!image && (
            <Data label="Screenshot reference" value={data.screenshot} />
          )}
          {!video && <Data label="Video reference" value={data.video} />}
        </>
      );
      break;
    }
    default:
      content = <RecordedData value={data} />;
  }
  return (
    <details className="stp">
      <summary>
        <span className="kind">{step.type}</span>
        <span className="stp__x">{step.title}</span>
        {step.status && <ResultBadge status={step.status} />}
        <Arrow />
      </summary>
      <div className="stp__b">
        {content}
        {data.assertions !== undefined && (
          <Data label="Checks" value={data.assertions} />
        )}
        {["api", "cli", "sql", "ui"].includes(step.type) && (
          <details>
            <summary>Complete recorded data</summary>
            <RecordedData value={data} />
          </details>
        )}
      </div>
    </details>
  );
}

function Exchange({
  title,
  message,
}: {
  title: string;
  message: Record<string, unknown>;
}): ReactElement {
  return (
    <section>
      <h4>{title}</h4>
      {message.method !== undefined && (
        <p>
          <code>
            {String(message.method)} {String(message.url ?? "")}
          </code>
        </p>
      )}
      {message.status !== undefined && <p>HTTP {String(message.status)}</p>}
      <Data label="Query parameters" value={message.query} />
      <Data label="Path parameters" value={message.pathParameters} />
      <Data label="Headers" value={message.headers} />
      <div className="cmp">
        <Data label="Body" value={message.body} />
        <Data label="Model" value={message.model} />
      </div>
    </section>
  );
}

export function ResultBadge({ status }: { status: string }): ReactElement {
  const style =
    status === "passed"
      ? ""
      : status === "failed"
        ? " verd--bad"
        : status === "interrupted"
          ? " verd--stop"
          : " verd--m";
  return <span className={`verd${style}`}>{status}</span>;
}

// Old stored reports may contain values that predate server validation.
export function RecordedText({
  value,
}: {
  value: unknown;
}): ReactElement | null {
  if (value === undefined || value === null) return null;
  return typeof value === "string" ? (
    <p>{value}</p>
  ) : (
    <RecordedData value={value} />
  );
}
