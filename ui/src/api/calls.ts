import { parseDocument, stringify } from "yaml";
import { callMethods, type Webhook } from "./configuration";

/** The fields a call's YAML may name. */
const fields = [
  "name",
  "trigger",
  "method",
  "endpoint",
  "authentication",
  "audience",
  "enabled",
  "body",
];

/** Write a call as the YAML the editor shows. */
export function callYaml(call: Webhook): string {
  return stringify({
    name: call.name,
    trigger: call.trigger,
    method: call.method,
    endpoint: call.endpoint,
    authentication: call.authentication,
    audience: call.audience ?? "",
    enabled: call.enabled,
    body: call.body.trim() ? JSON.parse(call.body) : undefined,
  });
}

/** Read a call back from the YAML, keeping what the editor does not show. */
export function parseCallYaml(source: string, original: Webhook): Webhook {
  const document = parseDocument(source, { uniqueKeys: true });
  if (document.errors.length) throw Error(document.errors[0].message);
  const value: unknown = document.toJS({ maxAliasCount: 20 });
  if (!value || typeof value !== "object" || Array.isArray(value))
    throw Error("A call must be a YAML mapping.");
  const read = value as Record<string, unknown>;
  if (Object.keys(read).some((name) => !fields.includes(name)))
    throw Error("Unknown call field.");
  for (const name of ["name", "trigger", "method", "endpoint"])
    if (typeof read[name] !== "string" || !String(read[name]).trim())
      throw Error(`${name} must be a non-empty string.`);
  if (typeof read.enabled !== "boolean")
    throw Error("enabled must be true or false.");
  if (
    read.authentication !== "none" &&
    read.authentication !== "service" &&
    read.authentication !== "federation"
  )
    throw Error("authentication must be service, federation or none.");
  if (read.audience !== undefined && typeof read.audience !== "string")
    throw Error("audience must be a string.");
  if (!callMethods.includes(read.method as string))
    throw Error("Invalid HTTP method.");
  const endpoint = new URL(read.endpoint as string);
  if (
    !["http:", "https:"].includes(endpoint.protocol) ||
    endpoint.username ||
    endpoint.password
  )
    throw Error("Invalid endpoint.");
  return {
    ...original,
    name: read.name as string,
    trigger: read.trigger as string,
    method: read.method as string,
    endpoint: read.endpoint as string,
    authentication: read.authentication,
    enabled: read.enabled,
    audience: (read.audience as string) || undefined,
    body: read.body === undefined ? "" : JSON.stringify(read.body, null, 2),
  };
}
