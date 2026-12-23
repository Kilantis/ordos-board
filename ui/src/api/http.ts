/** Same-origin API transport with session cookies and CSRF protection. */
import type { ApiError } from "./models";

/** API path on the origin serving the UI. */
const base = "/api/v1";

/** Request timeout in milliseconds. */
const timeout = 20_000;

/** In-memory CSRF token issued with the session. */
let csrfToken = "";

export function setCSRFToken(token: string): void {
  csrfToken = token;
}

/** Structured HTTP or transport failure. */
export class ApiFailure extends Error {
  readonly code: string;
  readonly args: Record<string, string>;
  readonly fields: { field: string; description: string }[];
  readonly status: number;

  constructor(
    error: ApiError,
    status = 0,
    fields: { field: string; description: string }[] = [],
  ) {
    super(error.message);
    this.name = "ApiFailure";
    this.code = error.code;
    this.args = error.args ?? {};
    this.fields = fields;
    this.status = status;
  }

  /** Error fields consumed by page adapters. */
  get error(): ApiError {
    return { code: this.code, message: this.message, args: this.args };
  }
}

interface RequestOptions {
  method?: string;
  body?: unknown;
  /** A body that is already encoded, such as a recorded proof or a file. */
  raw?: BodyInit;
  headers?: Record<string, string>;
  /** Query parameters. Empty values are left out rather than sent empty. */
  query?: Record<string, string | number | boolean | undefined>;
}

async function send(path: string, options: RequestOptions): Promise<Response> {
  const method = options.method ?? "GET";
  const headers: Record<string, string> = {
    Accept: "application/json",
    ...options.headers,
  };
  if (options.body !== undefined) headers["Content-Type"] = "application/json";
  if (method !== "GET" && method !== "HEAD")
    headers["X-CSRF-Token"] = csrfToken;
  const address = base + path + query(options.query);
  try {
    return await fetch(address, {
      method,
      headers,
      body:
        options.body !== undefined ? JSON.stringify(options.body) : options.raw,
      // The session is a cookie the board set for this origin.
      credentials: "same-origin",
      redirect: "error",
      signal: AbortSignal.timeout(timeout),
    });
  } catch {
    throw new ApiFailure({
      code: "UNREACHABLE",
      message: "The board could not be reached.",
    });
  }
}

function query(values: RequestOptions["query"]): string {
  if (!values) return "";
  const written = new URLSearchParams();
  for (const [name, value] of Object.entries(values)) {
    if (value === undefined || value === "") continue;
    written.append(name, String(value));
  }
  const text = written.toString();
  return text ? `?${text}` : "";
}

/** Decode JSON or throw a structured API error. */
async function decodeResponse<T>(response: Response): Promise<T> {
  if (response.status === 204) return undefined as T;
  let text: string;
  try {
    text = await response.text();
  } catch {
    throw new ApiFailure({
      code: "UNREACHABLE",
      message: "The response could not be received completely.",
    });
  }
  let body: unknown = undefined;
  if (text) {
    try {
      body = JSON.parse(text);
    } catch {
      body = undefined;
    }
  }
  if (response.ok) {
    if (body === undefined)
      throw new ApiFailure(
        { code: "INTERNAL", message: "The server returned invalid JSON." },
        response.status,
      );
    return body as T;
  }
  throw failure(body, response.status);
}

/** Preserve structured errors; provide a fallback for other HTTP failures. */
function failure(body: unknown, status: number): ApiFailure {
  const read = body as
    | {
        code?: string;
        message?: string;
        args?: Record<string, string>;
        details?: { type?: string; field?: string; description?: string }[];
      }
    | undefined;
  const fields = (read?.details ?? [])
    .filter((detail) => detail.type === "field_violations" && detail.field)
    .map((detail) => ({
      field: detail.field ?? "",
      description: detail.description ?? "",
    }));
  return new ApiFailure(
    {
      code: read?.code ?? (status === 0 ? "UNREACHABLE" : "INTERNAL"),
      message: read?.message ?? `The board answered ${status}.`,
      args: read?.args,
    },
    status,
    fields,
  );
}

/** Read a JSON resource. */
export async function read<T>(
  path: string,
  options: Omit<RequestOptions, "method"> = {},
): Promise<T> {
  return decodeResponse<T>(await send(path, { ...options, method: "GET" }));
}

/** Read a JSON resource and the ETag a conditional replacement names. */
export async function readVersioned<T>(
  path: string,
): Promise<{ value: T; etag: string }> {
  const response = await send(path, { method: "GET" });
  const value = await decodeResponse<T>(response);
  return { value, etag: response.headers.get("ETag") ?? "" };
}

/** Send a mutation and decode its response. */
export async function write<T>(
  method: string,
  path: string,
  options: Omit<RequestOptions, "method"> = {},
): Promise<T> {
  return decodeResponse<T>(await send(path, { ...options, method }));
}

/** Read the optional browser destination after local session revocation. */
export async function logoutLocation(): Promise<string | null> {
  const response = await send("/auth/logout", { method: "POST" });
  await decodeResponse<void>(response);
  return response.headers.get("Location");
}

/** Cursor-paginated API response. */
export interface Page<T> {
  items: T[];
  next?: string;
  total?: number;
}

/** Load account, key or session pages using their `after` continuation. */
export async function readAll<T>(
  path: string,
  options: Omit<RequestOptions, "method"> = {},
  limit = 200,
): Promise<T[]> {
  const collected: T[] = [];
  let after: string | undefined;
  for (let page = 0; page < 50; page++) {
    const answered = await read<Page<T>>(path, {
      ...options,
      query: { ...options.query, limit, after },
    });
    collected.push(...(answered.items ?? []));
    after = answered.next;
    if (!after) return collected;
  }
  throw new ApiFailure({
    code: "INTERNAL",
    message: "This collection exceeds the 50-page loading limit.",
  });
}
