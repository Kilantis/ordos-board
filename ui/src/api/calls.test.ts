import { expect, test } from "vitest";
import { callYaml, parseCallYaml } from "./calls";
import type { Webhook } from "./configuration";

const sample: Webhook = {
  id: "one",
  name: "Discuss",
  method: "POST",
  trigger: "topic.message",
  endpoint: "https://ordos.example/api/v1/runs",
  body: JSON.stringify({ message: "{{message}}", count: 2 }),
  enabled: true,
  authentication: "none",
};

test("webhook YAML preserves the identifier", () => {
  const yaml = callYaml(sample);
  const read = parseCallYaml(yaml, sample);
  expect(read.id, "the identifier is not something the YAML can change").toBe(
    "one",
  );
  expect(JSON.parse(read.body)).toEqual({ message: "{{message}}", count: 2 });
  expect(read.endpoint).toBe("https://ordos.example/api/v1/runs");
});

test("invalid webhook YAML is rejected", () => {
  const valid = callYaml(sample);
  for (const [source, error] of [
    ["- a list", "A call must be a YAML mapping."],
    [valid + "surprise: yes\n", "Unknown call field."],
    [callYaml({ ...sample, name: "" }), "name must be a non-empty string."],
    [callYaml({ ...sample, method: "FETCH" }), "Invalid HTTP method."],
    [callYaml({ ...sample, endpoint: "ftp://a.example" }), "Invalid endpoint."],
    [callYaml({ ...sample, endpoint: "https://user:x@a.example" }), "Invalid endpoint."],
  ]) {
    expect(() => parseCallYaml(source, sample)).toThrow(error);
  }
});

test("webhook YAML preserves authentication", () => {
  const federated: Webhook = {
    ...sample,
    authentication: "federation",
    audience: "https://a.example",
  };
  const read = parseCallYaml(callYaml(federated), federated);
  expect(read.authentication).toBe("federation");
  expect(read.audience).toBe("https://a.example");
  expect(() =>
    parseCallYaml(
      "name: n\ntrigger: t\nmethod: POST\nendpoint: https://a.example\nenabled: true\nauthentication: bearer\n",
      sample,
    ),
  ).toThrow();
});

test("webhook YAML preserves empty bodies and explicit JSON null", () => {
  for (const body of ["", "null"]) {
    const call = {...sample, body};
    expect(parseCallYaml(callYaml(call), call).body).toBe(body);
  }
});
