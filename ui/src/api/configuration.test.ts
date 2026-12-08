import { expect, test } from "vitest";
import { processErrors, webhookErrors } from "./configuration";
import type { EditableState, Webhook } from "./configuration";

function states(): EditableState[] {
  return [
    { key: "written", name: "written", outside: false },
    { key: "coding", name: "being coded", outside: false },
    { key: "parked", name: "parked", outside: true },
  ];
}

function call(): Webhook {
  return {
    id: "start",
    name: "Ask ordos to code",
    trigger: "coding",
    method: "POST",
    endpoint: "https://ordos.example.net/api/v1/runs",
    authentication: "service",
    audience: "https://ordos.example.net",
    body: '{"element":"intent/{{intent.id}}"}',
    enabled: true,
  };
}

const knownTriggers = [
  "intent.comment",
  "proof.comment",
  "topic.message",
  "coding",
];

test("a process the board would accept has nothing to report", () => {
  expect(processErrors(states())).toEqual([]);
});

test("states need unique, non-empty names, and at least one in the sequence", () => {
  const repeated = states();
  repeated[1].name = repeated[0].name;
  expect(processErrors(repeated).join(" ")).toContain("unique");

  const nameless = states();
  nameless[0].name = "  ";
  expect(processErrors(nameless).join(" ")).toContain("name");

  const empty = states().map((s) => ({ ...s, outside: true }));
  expect(processErrors(empty).join(" ")).toContain("at least one");
});

test("a call needs a trigger the process has and an endpoint it can reach", () => {
  const nowhere = call();
  nowhere.trigger = "nowhere";
  expect(webhookErrors(nowhere, knownTriggers).join(" ")).toContain(
    "existing trigger",
  );

  const declared = call();
  declared.trigger = "topic.message";
  expect(
    webhookErrors(declared, knownTriggers),
    "a declared event is a trigger",
  ).toEqual([]);

  const address = call();
  address.endpoint = "ordos.example.net/runs";
  expect(webhookErrors(address, knownTriggers).join(" ")).toContain(
    "HTTP or HTTPS endpoint",
  );

  const credentials = call();
  credentials.endpoint = "https://user:secret@ordos.example.net/runs";
  expect(webhookErrors(credentials, knownTriggers).join(" ")).toContain(
    "credentials",
  );
});

// A credential is issued for one audience; sending it elsewhere would hand the
// board's identity to a server the configuration never named.
test("a signed call only addresses its audience", () => {
  const elsewhere = call();
  elsewhere.endpoint = "https://somewhere-else.example.net/runs";
  expect(webhookErrors(elsewhere, knownTriggers).join(" ")).toContain(
    "audience",
  );

  const unauthenticated = call();
  unauthenticated.authentication = "none";
  expect(
    webhookErrors(unauthenticated, knownTriggers).join(" "),
    "an unauthenticated call has no audience to keep",
  ).toContain("no audience");
});

// A federation call signs its own token here for the audience, so the same rule
// applies: the audience is required and the endpoint must be on it.
test("a federated call only addresses its audience", () => {
  const federated = call();
  federated.authentication = "federation";
  expect(webhookErrors(federated, knownTriggers)).toEqual([]);

  const elsewhere = call();
  elsewhere.authentication = "federation";
  elsewhere.endpoint = "https://somewhere-else.example.net/runs";
  expect(webhookErrors(elsewhere, knownTriggers).join(" ")).toContain(
    "audience",
  );

  const missing = call();
  missing.authentication = "federation";
  missing.audience = undefined;
  expect(webhookErrors(missing, knownTriggers).join(" ")).toContain("audience");
});

// A body is JSON with variables in it; the variables are what the board fills.
test("a body must stay JSON once its variables are read", () => {
  const broken = call();
  broken.body = '{"element":}';
  expect(webhookErrors(broken, knownTriggers).join(" ")).toContain(
    "valid JSON",
  );

  const templated = call();
  templated.body = '{"count": {{intent.id}}}';
  expect(webhookErrors(templated, knownTriggers).join(" ")).toContain(
    "valid JSON",
  );
  templated.body = '{"id": "{{intent.id}}", "message": "{{message}}"}';
  expect(webhookErrors(templated, knownTriggers)).toEqual([]);
});
