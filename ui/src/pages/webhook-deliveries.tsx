import { Button } from "@kilantis/sienna/components/Button";
import { Table } from "@kilantis/sienna/components/Table";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { deliveries, retryDelivery, type Delivery } from "../api/configuration";
import { usePageCursor } from "../parts/pagination";
import { Pager } from "../parts/pager";
import { useAllowed } from "../shell/permissions";
import { PageFrame } from "../parts/page-frame";
import "./settings.css";
import "./settings-editor.css";

export function WebhookDeliveries() {
  const [size, setSize] = useState(20);
  const pagination = usePageCursor({ size });
  const cache = useQueryClient();
  const can = useAllowed();
  const mayRetry = can("retry-webhook-delivery") === true;
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const q = useQuery({
    queryKey: ["webhook-deliveries", pagination.cursor, size],
    queryFn: () => deliveries(pagination.cursor, size),
  });
  async function retry(id: string) {
    setBusy(id);
    setError("");
    try {
      await retryDelivery(id);
      await cache.invalidateQueries({ queryKey: ["webhook-deliveries"] });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not retry delivery.");
    } finally {
      setBusy("");
    }
  }
  return (
    <PageFrame page="settings">
      {(q.isError || error) && (
        <p role="alert">{error || "Could not read deliveries."}</p>
      )}
      <Table<Delivery>
        caption="Webhook deliveries"
        rows={q.data?.items ?? []}
        rowKey={(d) => d.id}
        empty={
          <p>
            {q.isPending
              ? "Loading deliveries…"
              : q.isError
                ? "Deliveries unavailable."
                : "No webhook deliveries."}
          </p>
        }
        columns={[
          {
            key: "webhook",
            header: "Webhook",
            cell: (d) => <span title={d.call.endpoint}>{d.call.name}</span>,
          },
          {
            key: "created",
            header: "Created",
            cell: (d) => new Date(d.created).toLocaleString(),
          },
          {
            key: "state",
            header: "Delivery",
            cell: (d) => (
              <span
                title={
                  d.state === "pending"
                    ? `Next attempt: ${new Date(d.nextAttempt).toLocaleString()}`
                    : undefined
                }
              >
                {d.state}
              </span>
            ),
          },
          { key: "attempts", header: "Attempts", cell: (d) => d.attempts },
          {
            key: "response",
            header: "Response",
            cell: (d) => (d.status ? `HTTP ${d.status}` : d.problem || "—"),
          },
        ]}
        rowActions={(d) =>
          d.state === "failed" &&
          mayRetry && (
            <Button
              variant="quiet"
              type="submit"
              disabled={!!busy}
              onClick={() => void retry(d.id)}
            >
              Retry
            </Button>
          )
        }
      />
      <Pager
        page={pagination.page}
        next={q.data?.next}
        size={size}
        onSize={setSize}
        onPage={(p) => pagination.go(p, q.data?.next)}
      />
    </PageFrame>
  );
}
