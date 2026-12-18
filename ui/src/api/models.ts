/** Shared UI models. Wire response types are defined beside their adapters. */

/** A process state, referred to by the key the board stores. */
export type IntentState = string;

/** A state in the ordered process or outside it. */
export interface ProcessState {
  key: string;
  name: string;
  note: string;
  outside: boolean;
}

/** The configured process: the ordered sequence, and what sits outside it. */
export interface ProcessDefinition extends SnapshotMetadata {
  stages: ProcessState[];
  exceptionStates: ProcessState[];
  version: number;
}

/** Latest run progress. Step numbers start at one. */
export interface RunProgress {
  step: string;
  stepIndex: number;
  stepCount: number;
  summary?: string;
}

/** A stable code and its context. Pages display it through errorMessage. */
export interface ApiError {
  code: string;
  message: string;
  args?: Record<string, string>;
}

/** A page adapter's result or structured API error. */
export type ApiResult<T> =
  | { ok: true; value: T }
  | { ok: false; error: ApiError };

/** Resource update time; aggregated lists may use their fetch time. */
export interface SnapshotMetadata {
  updatedAt: string;
}

/** A recorded event, independent of webhook delivery. */
export interface Notification {
  id: string;
  /** An event name such as "intent.comment" or "proof.created". */
  kind: string;
  /** Absent for an event that is not about one intent, such as a brainstorm. */
  intent?: string;
  /** A pre-rendered one-line description of what happened. */
  summary: string;
  at: string;
}

/** Recent unread notifications and open intents. */
export interface OverviewData extends SnapshotMetadata {
  pendingActions: Notification[];
  moreActions: boolean;
  openIntents: number;
  activeIntents: RoadmapItem[];
}

/** Roadmap row; its intent may not have a document yet. */
export interface RoadmapItem {
  position: number;
  closed: boolean;
  intent: string;
  title: string;
  want: string;
  state: IntentState;
  comments: number;
  unread: number;
  proof: boolean;
  /** Unread proof, comment or merge-request-ready notification. */
  pending: boolean;
  moved: string;
  short: string;
  open?: string;
  written: boolean;
  progress?: RunProgress;
}

/** The roadmap, in the project's order. */
export interface Roadmap extends SnapshotMetadata {
  next?: string;
  items: RoadmapItem[];
}

/** How far a reported step got. */
export type RunStepStatus = "done" | "now" | "not reached";

/** One step of a reported run. */
export interface RunStep {
  step: string;
  status: RunStepStatus;
  jobs?: number;
  elapsed?: number;
}

/** A labelled value about the work. */
export interface DetailField {
  label: string;
  value: string;
}

/** A titled paragraph of the summary. */
export interface SummaryPoint {
  title: string;
  body: string;
}

/** One part of the document. */
export interface DocumentSection {
  type?: string;
  data?: Record<string, unknown>;
  title: string;
  body?: string;
  items?: string[];
  open?: boolean;
}

/** An attached file, as the board records it. */
export interface Attachment {
  /** The board's identifier, absent for a file being attached right now. */
  id?: string;
  name: string;
  bytes: number;
}

/** One message of a conversation. */
export interface Message {
  id: string;
  /** Proof ID when the comment is tagged as being about the filed proof. */
  proof?: string;
  who: string;
  /** Whether the reader wrote it. A reply from a workflow step is not theirs. */
  mine: boolean;
  automated: boolean;
  step?: string;
  at: string;
  text: string;
  files?: Attachment[];
  note?: string;
}

/** A related intent, as it is listed beside another. */
export interface Dependency {
  intent: string;
  title: string;
  state: IntentState;
  closed: boolean;
}

/** Intent detail, including dependencies and discussion. */
export interface Intent extends SnapshotMetadata {
  /** Prevents document, dependency and run edits until reopened; independent
   * of which state the intent is in. */
  closed: boolean;
  /** Unread proof, comment or merge-request-ready notification. */
  pending: boolean;
  position: number;
  created: string;
  dependencies: Dependency[];
  dependents: Dependency[];
  intent: string;
  title: string;
  want: string;
  state: IntentState;
  branch?: string;
  request?: string;
  progress?: RunProgress;
  steps: RunStep[];
  facts: DetailField[];
  short: string;
  points: SummaryPoint[];
  writtenBy: string;
  published: string;
  document: DocumentSection[];
  conversation: Message[];
  previousComments?: string;
  comments: number;
  unread: number;
  proof: boolean;
  recording?: string;
}

export type Verdict = "passed" | "failed" | "interrupted" | "incomplete";
export type ResultStatus = "passed" | "failed" | "interrupted" | "skipped";

export interface ProofStep {
  type: string;
  title: string;
  status?: ResultStatus;
  data: Record<string, unknown>;
}

export interface ProofScenario {
  criteria?: string[];
  id: string;
  title: string;
  status: ResultStatus;
  test?: string;
  steps: ProofStep[];
}

export interface ProofSection {
  type: string;
  title: string;
  body?: string;
  surface?: string;
  scenarios?: ProofScenario[];
  data?: unknown;
  [field: string]: unknown;
}

export interface Proof extends SnapshotMetadata {
  id: string;
  intent: string;
  title: string;
  summary?: string;
  sections: ProofSection[];
  verdict: Verdict;
  run?: number;
  recorded: string;
}

/** What somebody signs in with. */
export interface Credentials {
  account: string;
  password: string;
}

/** Who is signed in, until when, and what they may do. */
export interface Session {
  account: string;
  name: string;
  /** The roles this account holds. May be empty until Assignments grants one. */
  roles: string[];
  kind: "user" | "service";
  /** When the session stops working unless it is renewed. */
  expires: string;
  /** Permission names used to enable UI controls. The server still checks every request. */
  permissions: string[];
}

/** The resource a conversation belongs to. A proof-tagged comment is an
 * intent comment with `proof` set, not a thread of its own. */
export interface Thread {
  about: "intents" | "topics";
  id: string;
}

/** One intent's latest reported run, as the Runs screen lists it. `/runs`
 * carries no title, so this is joined client-side against `/intents`. */
export interface RunSummary {
  intent: string;
  title: string;
  state: IntentState;
  closed: boolean;
  short: string;
  branch?: string;
  request?: string;
  progress?: RunProgress;
  steps: RunStep[];
  proof: boolean;
}

/** A page of intents' latest runs. */
export interface RunsPage extends SnapshotMetadata {
  next?: string;
  items: RunSummary[];
}

/** A queued, running or paused run in ordos, read when the page asks. */
export interface OrdosRun {
  id: string;
  workflow: string;
  state: "queued" | "running" | "paused";
  step?: string;
  since: string;
  steps: { name: string; state: "done" | "current" | "pending" }[];
  /** The element ordos runs it for, such as ord-42. */
  element: string;
  /** The intent the element names, when exactly one does. */
  intent?: string;
  title?: string;
  url: string;
}

/** What ordos is executing for intents, or why it could not be read. */
export interface OrdosRuns extends SnapshotMetadata {
  address?: string;
  problem?: string;
  truncated: boolean;
  items: OrdosRun[];
}

/** A page of the board's persisted event log, across every intent. */
export interface ActivityPage extends SnapshotMetadata {
  next?: string;
  items: Notification[];
}

export interface RoadmapQuery {
  cursor?: string;
  closed?: boolean;
  size?: number;
  query?: string;
  order?: "priority" | "updated";
  state?: string;
  pending?: boolean;
}
