/** Runtime settings and account administration API adapters. */
import {
  ApiFailure,
  readAll,
  read,
  readVersioned,
  write,
  type Page,
} from "./http";

/** One configured outgoing call. */
export interface Webhook {
  etag?: string;
  id: string;
  name: string;
  /** A process state's key, or one of the declared events. */
  trigger: string;
  method: string;
  /** The full address, including its scheme and path. */
  endpoint: string;
  authentication: "none" | "service" | "federation";
  /** The server a token is addressed to, and for a service call also the one
   * it is obtained from. */
  audience?: string;
  body: string;
  enabled: boolean;
}

/** One account, as the accounts screen lists it. */
export interface BoardUser {
  /** The login somebody signs in with, which is also the account's name. */
  login: string;
  name: string;
  /** The roles this account holds. May be empty until Assignments grants one. */
  roles: BoardRole[];
  enabled: boolean;
}

/** What an account may do: a builtin name or a custom role's. */
export type BoardRole = string;

interface AccountBody {
  id: string;
  name: string;
  kind: "user" | "service";
  roles: BoardRole[];
  enabled: boolean;
}

export const callMethods = ["GET", "POST", "PUT", "PATCH", "DELETE"];

/** An editable process state. */
export interface EditableState {
  key: string;
  name: string;
  outside: boolean;
  note?: string;
}

/** Process states and their concurrency version. */
export interface ProcessStates {
  states: EditableState[];
  version: number;
  updatedAt: string;
}

/** Read the configured process. */
export async function processStates(): Promise<ProcessStates> {
  return read<ProcessStates>("/process");
}

/** Replace the process. Reassign intents from removed states atomically. */
export async function saveProcessStates(
  states: EditableState[],
  version: number,
  reassign: Record<string, string> = {},
): Promise<ProcessStates> {
  return write<ProcessStates>("PUT", "/process", {
    body: { states, reassign, version },
  });
}

/** Validate process edits before sending them to the server. */
export function processErrors(states: EditableState[]): string[] {
  const errors: string[] = [];
  if (!states.some((one) => !one.outside))
    errors.push("Keep at least one state in the sequence.");
  if (states.some((one) => !one.name.trim()))
    errors.push("Every state needs a name.");
  if (new Set(states.map((one) => one.name.trim())).size !== states.length)
    errors.push(
      "State names must be unique, including states outside the sequence.",
    );
  return errors;
}

/** Read the configured webhooks. */
export async function webhooks(): Promise<Webhook[]> {
  const body = await read<{ items: Webhook[] }>("/webhooks");
  return body.items.map(normalizeWebhook);
}

function normalizeWebhook(call: Webhook) {
  return { ...call, body: call.body ?? "" };
}

/** Read one configured webhook. */
export async function webhook(id: string): Promise<Webhook> {
  return normalizeWebhook(await read<Webhook>(`/webhooks/${encodeURIComponent(id)}`));
}

/** Configure a new outgoing webhook. Saving never sends it. */
export async function createWebhook(draft: Webhook): Promise<Webhook> {
  return normalizeWebhook(await write<Webhook>("POST", "/webhooks", { body: draft }));
}

/** Change a configured webhook. */
export async function updateWebhook(
  id: string,
  draft: Webhook,
): Promise<Webhook> {
  const { etag, ...body } = draft;
  return normalizeWebhook(await write<Webhook>("PUT", `/webhooks/${encodeURIComponent(id)}`, {
    body,
    headers: etag ? { "If-Match": etag } : {},
  }));
}

/** Remove a configured webhook. */
export async function deleteWebhook(id: string, etag?: string): Promise<void> {
  await write("DELETE", `/webhooks/${encodeURIComponent(id)}`, {headers: etag ? {"If-Match": etag} : {}});
}

/** What a test delivery reports back. */
export interface WebhookTestResult {
  status: number;
  elapsedMs: number;
  problem?: string;
}

/** Send a configured webhook now, against its configured audience — a real
 * request, including for a webhook whose trigger is switched off. */
export async function testWebhook(
  id: string,
  fill: {
    intent?: string;
    topic?: string;
    comment?: string;
    proof?: string;
    message?: string;
  },
): Promise<WebhookTestResult> {
  return write<WebhookTestResult>(
    "POST",
    `/webhooks/${encodeURIComponent(id)}:test`,
    { body: fill },
  );
}

/** Validate a webhook before it is saved or tested. `knownTriggers` is the
 * declared events plus the current process states' keys. */
export function webhookErrors(
  call: Webhook,
  knownTriggers: string[],
): string[] {
  const errors: string[] = [];
  if (!call.name.trim()) errors.push("Every webhook needs a name.");
  if (!callMethods.includes(call.method))
    errors.push(`${call.name}: choose an HTTP method.`);
  if (!knownTriggers.includes(call.trigger))
    errors.push(`${call.name}: choose an existing trigger.`);
  try {
    const url = new URL(call.endpoint);
    if (
      !["http:", "https:"].includes(url.protocol) ||
      url.username ||
      url.password
    )
      throw Error();
  } catch {
    errors.push(
      `${call.name}: use a full HTTP or HTTPS endpoint without embedded credentials.`,
    );
  }
  if (!["none", "service", "federation"].includes(call.authentication))
    errors.push(`${call.name}: invalid authentication.`);
  if (call.authentication !== "none") {
    try {
      const audience = new URL(call.audience ?? "");
      if (new URL(call.endpoint).origin !== audience.origin) throw Error();
    } catch {
      errors.push(
        `${call.name}: the audience must be the origin the endpoint is on.`,
      );
    }
  } else if (call.audience) {
    errors.push(`${call.name}: an unauthenticated call has no audience.`);
  }
  try {
    if (call.body.trim()) JSON.parse(call.body);
  } catch {
    errors.push(`${call.name}: the request body must be valid JSON.`);
  }
  return errors;
}

/** One attempt to deliver a webhook. */
export interface Delivery {
  id: string;
  call: Webhook;
  state: "pending" | "delivered" | "failed";
  attempts: number;
  nextAttempt: string;
  status: number;
  problem?: string;
  created: string;
}

/** List webhook delivery attempts, most recent first. */
export async function deliveries(
  cursor?: string,
  limit = 25,
): Promise<{ items: Delivery[]; next?: string }> {
  return read("/webhooks/deliveries", { query: { cursor, limit } });
}

/** Retry a failed delivery. Refused (409) for anything else. */
export async function retryDelivery(id: string): Promise<void> {
  await write("POST", `/webhooks/deliveries/${encodeURIComponent(id)}:retry`);
}

export interface Settings {
  uploadLimit: number;
  ordosAddress: string;
  idPrefix: string;
  apiURL?: string;
  version: number;
  updatedAt: string;
  /** The events a webhook can trigger on, besides a process state. */
  triggers: string[];
}

/** Read the installation's configuration. */
export async function readSettings(): Promise<Settings> {
  return read<Settings>("/settings");
}

/** Save the installation's configuration. */
export async function saveSettings(
  next: { uploadLimit: number; ordosAddress: string; idPrefix: string },
  version: number,
): Promise<Settings> {
  return write<Settings>("PUT", "/settings", { body: { ...next, version } });
}

/* Signing key: the board's own outgoing credential for federated webhooks. */

/** Public signing key for outgoing webhooks. */
export interface SigningKey {
  /** Subject claim for outgoing webhook tokens. */
  account: string;
  keyId: string;
  publicKey: string;
}

/** Read the active outgoing public key. */
export async function signingKey(): Promise<SigningKey> {
  return read<SigningKey>("/signingKey");
}

/** Rotate the key immediately, preserving the account. */
export async function rotateSigningKey(account: string): Promise<SigningKey> {
  return write<SigningKey>("POST", "/signingKey:rotate", {
    body: { account },
  });
}

/** Read the accounts. Name matches the login or the display name,
 * case-insensitively. */
export async function users(name?: string): Promise<BoardUser[]> {
  const listed = await readAll<AccountBody>("/iam/users", { query: { name } });
  return listed.map((one) => ({
    login: one.id,
    name: one.name,
    roles: one.roles,
    enabled: one.enabled,
  }));
}

/** Add an account. A person needs a password; the board keeps only its hash.
 * Roles are assigned separately, through Assignments. */
export async function createUser(
  login: string,
  password: string,
  name?: string,
): Promise<void> {
  await write("POST", `/iam/users/${encodeURIComponent(login)}`, {
    body: { name, password },
  });
}

/** Change a user's name or enabled state. Omitted fields stay unchanged;
 * disabling revokes every session. Roles are not editable here. */
export async function updateUser(
  login: string,
  change: { name?: string; enabled?: boolean },
): Promise<void> {
  await write("PATCH", `/iam/users/${encodeURIComponent(login)}`, {
    body: change,
  });
}

/** Reset a user's password without their current one. Revokes every
 * credential the account holds. */
export async function resetUserPassword(
  login: string,
  password: string,
): Promise<void> {
  await write("POST", `/iam/users/${encodeURIComponent(login)}:resetPassword`, {
    body: { password },
  });
}

/** Remove an account. */
export async function deleteUser(login: string): Promise<void> {
  await write("DELETE", `/iam/users/${encodeURIComponent(login)}`);
}

/** One credential an account holds. */
export interface BoardSession {
  id: string;
  created: string;
  expires: string;
}

/** Read the sessions an account holds. */
export async function sessionsOf(login: string): Promise<BoardSession[]> {
  return readAll<BoardSession>(
    `/iam/users/${encodeURIComponent(login)}/sessions`,
  );
}

/** Revoke one session. Whoever was using it is signed out. */
export async function revokeSession(
  login: string,
  session: string,
): Promise<void> {
  await write(
    "DELETE",
    `/iam/users/${encodeURIComponent(login)}/sessions/${encodeURIComponent(session)}`,
  );
}

/** Change your own password. Every session you hold ends with it. */
export async function changePassword(
  current: string,
  next: string,
): Promise<void> {
  await write("PUT", "/auth/password", { body: { current, next } });
}

/** A service account: what a program signs in as. */
export interface ServiceAccount {
  id: string;
  name: string;
  enabled: boolean;
  roles: BoardUser["roles"];
}

/** A registered public key. The private key is returned once at creation. */
export interface ServiceKey {
  id: string;
  publicKey: string;
  created: string;
}

/** Private credentials returned only at key creation. */
export interface ServiceCredentials {
  account: string;
  keyID: string;
  privateKey: string;
}

/** Read the service accounts. Name matches the id or the display name,
 * case-insensitively. */
export async function serviceAccounts(
  name?: string,
): Promise<ServiceAccount[]> {
  const listed = await readAll<AccountBody>("/iam/serviceAccounts", {
    query: { name },
  });
  return listed.map((one) => ({
    id: one.id,
    name: one.name,
    roles: one.roles,
    enabled: one.enabled,
  }));
}

/** Add a service account. It cannot authenticate until it has a key. Roles
 * are assigned separately, through Assignments. */
export async function createServiceAccount(
  id: string,
  name?: string,
): Promise<void> {
  await write("POST", `/iam/serviceAccounts/${encodeURIComponent(id)}`, {
    body: { name },
  });
}

/** Read a service account's registered public keys. */
export async function serviceAccountKeys(
  account: string,
): Promise<ServiceKey[]> {
  return readAll<ServiceKey>(
    `/iam/serviceAccounts/${encodeURIComponent(account)}/keys`,
  );
}

/** Generate a service key pair. The private key is returned once. */
export async function generateServiceKey(
  account: string,
): Promise<ServiceKey & { credentials: ServiceCredentials }> {
  const added = await write<ServiceKey & { credentials?: ServiceCredentials }>(
    "POST",
    `/iam/serviceAccounts/${encodeURIComponent(account)}/keys`,
    {
      body: {
        mode: "generate",
        id: `key-${new Date().toISOString().slice(0, 10)}-${Math.random().toString(36).slice(2, 6)}`,
      },
    },
  );
  if (!added.credentials)
    throw new Error("the board did not return the generated private key");
  return { ...added, credentials: added.credentials };
}

/** Register a caller-supplied public key. */
export async function registerServiceKey(
  account: string,
  id: string,
  publicKey: string,
): Promise<void> {
  await write(
    "POST",
    `/iam/serviceAccounts/${encodeURIComponent(account)}/keys`,
    { body: { mode: "register", id, publicKey } },
  );
}

/** Revoke a key. The access tokens it issued stop working with it. */
export async function revokeServiceKey(
  account: string,
  key: string,
): Promise<void> {
  await write(
    "DELETE",
    `/iam/serviceAccounts/${encodeURIComponent(account)}/keys/${encodeURIComponent(key)}`,
  );
}

/** Change a service account's name or enabled state. Roles are not editable
 * here. */
export async function updateServiceAccount(
  id: string,
  change: { name?: string; enabled?: boolean },
): Promise<void> {
  await write("PATCH", `/iam/serviceAccounts/${encodeURIComponent(id)}`, {
    body: change,
  });
}

export async function deleteServiceAccount(id: string): Promise<void> {
  await write("DELETE", `/iam/serviceAccounts/${encodeURIComponent(id)}`);
}

/** One role, builtin or custom, as the role list names it. */
export interface RoleSummary {
  name: BoardRole;
  builtin: boolean;
}

/** One role with the permissions it grants. */
export interface RoleInfo extends RoleSummary {
  permissions: string[];
}

/** One entry of the static permission catalog. */
export interface PermissionInfo {
  name: string;
  description: string;
}

/** Builtin roles and any custom roles this board has defined, by name. */
export async function roles(): Promise<RoleSummary[]> {
  return read<RoleSummary[]>("/iam/roles");
}

/** One role with its permissions. */
export async function role(name: string): Promise<RoleInfo & { etag: string }> {
  const { value, etag } = await readVersioned<RoleInfo>(
    `/iam/roles/${encodeURIComponent(name)}`,
  );
  return { ...value, etag };
}

/** The full set of permissions a role or a binding may hold. */
export async function permissions(): Promise<PermissionInfo[]> {
  return read<PermissionInfo[]>("/iam/permissions");
}

/** Omit the version only when creating a new role. */
export async function saveRole(
  name: string,
  rolePermissions: string[],
  etag?: string,
): Promise<RoleInfo> {
  return write<RoleInfo>("PUT", `/iam/roles/${encodeURIComponent(name)}`, {
    query: etag ? undefined : { allowMissing: true },
    headers: etag ? { "If-Match": etag } : { "If-None-Match": "*" },
    body: { permissions: rolePermissions },
  });
}

/** Delete a custom role. 409 if an identity or a binding still holds it. */
export async function deleteRole(name: string, etag: string): Promise<void> {
  await write("DELETE", `/iam/roles/${encodeURIComponent(name)}`, { headers: { "If-Match": etag } });
}

/** One principal's role set: a user, a service account, or an external
 * federation identity, addressed by its principal string. */
export interface Binding {
  principal: string;
  kind: "user" | "service" | "federation";
  roles: BoardRole[];
}

/** Every principal's roles: local accounts (even those with none) and
 * federation grants together. Principal is a prefix match; role is exact. */
export async function bindings(
  principal?: string,
  role?: string,
): Promise<Binding[]> {
  return readAll<Binding>("/iam/bindings", { query: { principal, role } });
}

/** Principal identifiers preserve the federation attribute value verbatim. */
export function principalString(
  kind: "user" | "service" | "federation",
  id: string,
  criterion?: { attribute: string; value: string },
): string {
  if (kind === "service") return "sa:" + id;
  if (kind === "federation")
    return `fed:${id}:${criterion?.attribute ?? ""}:${criterion?.value ?? ""}`;
  return id;
}

/** Apply only the selected grants and revocations. */
export async function updatePrincipalRoles(
  principal: string,
  add: BoardRole[],
  remove: BoardRole[],
): Promise<Binding> {
  return write<Binding>(
    "PATCH",
    `/iam/bindings/principals/${encodeURIComponent(principal)}`,
    { body: { add, remove } },
  );
}

/** Grant roles, creating a new federation binding when necessary. */
export async function grantPrincipalRoles(
  principal: string,
  roles: BoardRole[],
): Promise<Binding> {
  try {
    return await updatePrincipalRoles(principal, roles, []);
  } catch (error) {
    if (!(error instanceof ApiFailure) || error.code !== "NOT_FOUND")
      throw error;
    return write<Binding>(
      "PUT",
      `/iam/bindings/principals/${encodeURIComponent(principal)}`,
      {
        query: { allowMissing: true },
        headers: { "If-None-Match": "*" },
        body: { roles },
      },
    );
  }
}

/** Revoke every role from a principal. The account, role or federation
 * itself is untouched. */
export async function deletePrincipalBindings(
  principal: string,
): Promise<void> {
  await write(
    "DELETE",
    `/iam/bindings/principals/${encodeURIComponent(principal)}`,
  );
}

/** One named value a binding can require, rendered from a token's claims by
 * a template such as "{{repository}}:{{ref}}". */
export interface FederationAttribute {
  name: string;
  value: string;
}

/** The template whose rendered value identifies one external caller. */
export interface Subject {
  value: string;
}

/** A trusted external token issuer. */
export interface Federation {
  id: string;
  name: string;
  issuer: string;
  discoveryURL: string | null;
  audiences: string[];
  caBundle: string | null;
  attributes: FederationAttribute[];
  subject: Subject;
  enabled: boolean;
  created: string;
  updated: string;
}

/** What is sent to create or replace a federation. */
export interface FederationDraft {
  id: string;
  name?: string;
  issuer: string;
  discoveryURL?: string;
  audiences: string[];
  caBundle?: string;
  attributes: FederationAttribute[];
  subject: Subject;
  enabled?: boolean;
}

/** Trusted external token issuers. Name is a literal, case-insensitive
 * match on the id or the display name. */
export async function federations(name?: string): Promise<Federation[]> {
  return readAll<Federation>("/federations", { query: { name } });
}

export async function getFederation(id: string): Promise<Federation> {
  return read<Federation>(`/federations/${encodeURIComponent(id)}`);
}

/** One federation with the ETag that replacing it requires. */
export async function readFederation(
  id: string,
): Promise<{ federation: Federation; etag: string }> {
  const { value, etag } = await readVersioned<Federation>(
    `/federations/${encodeURIComponent(id)}`,
  );
  return { federation: value, etag };
}

/** Trust a new external token issuer. */
export async function createFederation(
  draft: FederationDraft,
): Promise<Federation> {
  return write<Federation>("POST", "/federations", { body: draft });
}

/** Replace the federation version that `etag` names. 412 if it changed
 * since; 409, naming the offending grants, if the new attributes would orphan
 * an attribute an existing grant requires. */
export async function updateFederation(
  draft: FederationDraft,
  etag: string,
): Promise<Federation> {
  return write<Federation>(
    "PUT",
    `/federations/${encodeURIComponent(draft.id)}`,
    { body: draft, headers: { "If-Match": etag } },
  );
}

/** Delete a federation. Cascades: every grant under it is deleted with it. */
export async function deleteFederation(id: string): Promise<void> {
  await write("DELETE", `/federations/${encodeURIComponent(id)}`);
}

/** Public JWKS URL, using the configured origin behind a proxy. */
export function serviceAccountJWKSURL(
  account: string,
  apiURL?: string,
): string {
  const base = apiURL || window.location.origin;
  return `${base}/api/v1/iam/serviceAccounts/${encodeURIComponent(account)}/jwks.json`;
}

export async function userPage(
  name: string,
  after: string,
  limit: number,
): Promise<Page<BoardUser>> {
  const page = await read<Page<AccountBody>>("/iam/users", {
    query: { name, after, limit },
  });
  return {
    ...page,
    items: page.items.map((one) => ({
      login: one.id,
      name: one.name,
      roles: one.roles,
      enabled: one.enabled,
    })),
  };
}

export function serviceAccountPage(
  name: string,
  after: string,
  limit: number,
): Promise<Page<ServiceAccount>> {
  return read("/iam/serviceAccounts", { query: { name, after, limit } });
}

export function federationPage(
  name: string,
  after: string,
  limit: number,
): Promise<Page<Federation>> {
  return read("/federations", { query: { name, after, limit } });
}

export function bindingsPage(
  principal: string,
  role: string,
  after: string,
  limit: number,
): Promise<Page<Binding>> {
  return read("/iam/bindings", { query: { principal, role, after, limit } });
}
