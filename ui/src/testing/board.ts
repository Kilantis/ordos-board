/** Fictional project fixtures for UI tests, independent of ordos behavior.
 * The fetch fake in server.ts serves them through the production API adapters.
 * Timestamps are relative to module load. */

import type { Recorded } from "./recorded";
import type {
  RunProgress,
  DetailField,
  SummaryPoint,
  Verdict,
  RunStep,
  DocumentSection,
} from "../api/api";
import { recorded } from "./recorded";

/** Message fixture; the fetch fake supplies IDs and author metadata. */
export interface TestMessage {
  who: string;
  step?: string;
  at: string;
  text: string;
  files?: { name: string; bytes: number }[];
  note?: string;
  /** Set when the comment is tagged as being about the intent's filed proof. */
  proof?: boolean;
  /** When it was last rewritten. */
  edited?: string;
}

/** A configured state as these records hold it, before it has a key. There
 * is no grouping or roadmap status above a state anymore. */
export interface DeclaredState {
  state: string;
  note: string;
}

/** The moment the board was opened, which every duration is counted from. */
const opened = Date.now();

/** ago writes the moment that many seconds before the board was opened. */
export function ago(seconds: number): string {
  return new Date(opened - seconds * 1000).toISOString();
}

/** minutes, hours and days, so the moments below are read as the drawings write them. */
const minute = 60;
const hour = 60 * minute;
const day = 24 * hour;

/** The one account this invented installation signs in. */
export const account = "tester@example.invalid";

/** Example run workflows reported by the external service. */
export const coding = [
  "prepare-branch",
  "plan",
  "code",
  "checks",
  "review",
  "proof",
  "wait-ci",
  "leave-draft",
];
export const refining = [
  "read-comment",
  "write-intent",
  "check-criteria",
  "publish",
];

/** Demo source record used to derive the roadmap, intent and execution views. */
export interface DemoIntent {
  intent: string;
  title: string;
  /** The half-line the roadmap draws under the title. */
  want: string;
  state: string;
  /** When it last moved. */
  moved: number;
  /** The workflow working it, and how far it has got. */
  workflow?: string[];
  step?: number;
  /** What the list says about this row, where anything needs saying. */
  summary?: string;
  /** Where a run ended rather than moved on. */
  ended?: string;
  branch?: string;
  request?: string;
  facts: DetailField[];
  short: string;
  points: SummaryPoint[];
  writtenBy: string;
  published: string;
  document: DocumentSection[];
  conversation: TestMessage[];
  /** Whether a proof has been recorded for it. */
  proof: boolean;
  /** The intents this one comes after, by identifier. */
  dependsOn?: string[];
  /** How long it has been waiting on a person, and what it is waiting for. */
  waiting?: {
    question: string;
    reason: string;
    since: number;
  };
}

/** Read criteria from the document so list and detail views stay consistent. */
export function criteria(intent: DemoIntent): string[] {
  return (
    intent.document.find((section) => section.title === "criteria")?.items ?? []
  );
}

export function open(intent: DemoIntent): string | undefined {
  const section = intent.document.find((one) => one.open === true);
  const body = section?.body;
  return body === undefined || body === "Nothing." ? undefined : body;
}

export function runProgress(intent: DemoIntent): RunProgress | undefined {
  if (intent.ended !== undefined) {
    return { step: "", stepIndex: 0, stepCount: 0, summary: intent.ended };
  }
  if (intent.workflow === undefined || intent.step === undefined) {
    return undefined;
  }
  return {
    step: intent.workflow[intent.step - 1],
    stepIndex: intent.step,
    stepCount: intent.workflow.length,
  };
}

export function steps(intent: DemoIntent): RunStep[] {
  if (intent.workflow === undefined || intent.step === undefined) {
    return [];
  }
  return intent.workflow.map((step, index) => ({
    step,
    status:
      index + 1 < intent.step!
        ? "done"
        : index + 1 === intent.step!
          ? "now"
          : "not reached",
    jobs: step === "code" ? 3 : step === "review" ? 5 : undefined,
    elapsed:
      index + 1 < intent.step!
        ? [4, 72, 362, 198, 124, 0, 0, 0][index % 8]
        : index + 1 === intent.step!
          ? 124
          : undefined,
  }));
}

/* ── the process this installation declares ─────────────────────────────── */

/** Demo process; stopped is outside the normal sequence. There is no
 * grouping or roadmap status above a state anymore. */
export const declared: {
  stages: DeclaredState[];
  exceptionStates: DeclaredState[];
} = {
  stages: [
    {
      state: "parked",
      note: "On the roadmap, and nobody has asked for an intent yet.",
    },
    {
      state: "to specify",
      note: "You have asked for an intent. ordos has not started writing it.",
    },
    {
      state: "being specified",
      note: "ordos is writing the intent.",
    },
    {
      state: "unready",
      note: "The intent carries an open question. Nothing moves until you answer it.",
    },
    {
      state: "ready",
      note: "You have accepted the intent. It waits on whatever is holding it.",
    },
    {
      state: "ready to code",
      note: "Nothing holds it. It starts when ordos has a place for it.",
    },
    {
      state: "in code",
      note: "ordos is writing the change on a branch of its own.",
    },
    {
      state: "at review",
      note: "ordos is reviewing what it wrote, and recording the proof.",
    },
    {
      state: "ready to merge",
      note: "The request has left draft. The merge happens in the code repository.",
    },
    {
      state: "merged",
      note: "The forge reported that the request landed, and the intent closed itself.",
    },
  ],
  exceptionStates: [
    {
      state: "stopped",
      note: "A job failed and nothing runs on this intent until somebody looks at it.",
    },
  ],
};

/* ── the project ────────────────────────────────────────────────────────── */

/** Demo intents, independent of the current ordos implementation. */
export const intentRecords: DemoIntent[] = [
  {
    intent: "ORD-31",
    title: "The process loader and validator",
    want: "the engine refuses a bad declaration before a run starts",
    state: "merged",
    moved: 4 * day,
    ended: "closed by !118",
    branch: "intent/ORD-31",
    request: "!118 merged",
    facts: [
      { label: "identifier", value: "intent/ORD-31" },
      { label: "run", value: "1 · ended 4 days ago" },
      { label: "opened", value: "2 Aug" },
      { label: "merged", value: "4 Aug · 11:02" },
    ],
    short:
      "Every declaration an installation carries is read and checked as one whole before any run starts, and a fault names the file and the field.",
    points: [
      {
        title: "Why now",
        body: "Nothing else can be trusted while a bad declaration can reach a run: every intent after this one assumes the process it names was loaded whole.",
      },
      {
        title: "What it changes",
        body: "A load is a candidate until it holds. An installation that refuses one keeps the process it was already running.",
      },
      { title: "Still open", body: "Nothing." },
    ],
    writtenBy: "ordos",
    published: "2 Aug · 09:40",
    document: [
      {
        title: "what it is",
        body: "Every declaration an installation carries is read and checked as one whole before any run starts, and a fault names the file and the field.",
      },
      {
        title: "architecture",
        body: "internal/process gains a loader that reads the whole tree into a candidate, validates it, and swaps it in under a lock. Nothing partial is ever visible to the scheduler.",
      },
      {
        title: "behaviour",
        body: "A conflicting or invalid declaration refuses the whole load and names every fault, not only the first. A running installation keeps its previous load when a candidate does not hold.",
      },
      {
        title: "criteria",
        items: [
          "A conflicting or invalid declaration refuses the whole load.",
          "Every fault is reported, not only the first.",
          "A running installation keeps its previous load when a candidate does not hold.",
        ],
      },
      {
        title: "out of scope",
        body: "Reloading without restarting, which is ORD-64.",
      },
      { title: "open", body: "Nothing.", open: true },
    ],
    conversation: [
      {
        who: "you",
        at: ago(6 * day),
        text: "One fault at a time is useless — I want every fault a load has, in one printing.",
      },
      {
        who: "ordos",
        step: "write-intent",
        at: ago(6 * day - 8 * minute),
        text: "Taken, as a criterion: every fault is reported, not only the first.",
        note: "run 1 · succeeded in 1m 54s",
      },
    ],
    proof: true,
  },
  {
    intent: "ORD-38",
    title: "The run store",
    want: "what a run keeps once it ends, and how long it keeps it",
    state: "merged",
    moved: 2 * day,
    ended: "closed by !131",
    branch: "intent/ORD-38",
    request: "!131 merged",
    facts: [
      { label: "identifier", value: "intent/ORD-38" },
      { label: "run", value: "2 · ended 2 days ago" },
      { label: "opened", value: "12 Aug" },
      { label: "merged", value: "18 Aug · 16:20" },
    ],
    dependsOn: ["ORD-31"],
    short:
      "What a run wrote is kept for thirty days after it ends, and what is kept is named rather than being whatever happened to be on disk.",
    points: [
      {
        title: "Why now",
        body: "The Docker driver throws a container away when a job ends. Without a store, what the job wrote goes with it.",
      },
      {
        title: "What it changes",
        body: "A run declares what it publishes; the store keeps that and nothing else, and drops it on a clock rather than when disk runs short.",
      },
      { title: "Still open", body: "Nothing." },
    ],
    writtenBy: "ordos",
    published: "12 Aug · 14:05",
    document: [
      {
        title: "what it is",
        body: "A run keeps what it published for thirty days, and the store answers for it after the run has ended and its containers are gone.",
      },
      {
        title: "architecture",
        body: "internal/store owns the retention clock. The scheduler publishes; nothing else writes. A read after expiry is a miss, not an error.",
      },
      {
        title: "behaviour",
        body: "A retry replaces what the previous attempt published rather than doubling it. Dropping a run drops what it kept in the same transaction.",
      },
      {
        title: "criteria",
        items: [
          "What a run published is readable for thirty days after it ends.",
          "A retry replaces the previous attempt's publication.",
          "Dropping a run drops what it kept, in one transaction.",
        ],
      },
      {
        title: "out of scope",
        body: "Any store that is not the installation's own disk.",
      },
      { title: "open", body: "Nothing.", open: true },
    ],
    conversation: [
      {
        who: "you",
        at: ago(9 * day),
        text: "Thirty days, and it drops on a clock — I do not want a store that empties itself when the disk is tight.",
      },
      {
        who: "ordos",
        step: "write-intent",
        at: ago(9 * day - 6 * minute),
        text: "Written into behaviour, and the criterion names the thirty days rather than a setting.",
        note: "run 2 · succeeded in 2m 12s",
      },
    ],
    proof: true,
  },
  {
    intent: "ORD-42",
    title: "The docker runner",
    want: "one container per job, on the image the step names",
    state: "at review",
    moved: 11 * minute + 40,
    workflow: coding,
    step: 5,
    branch: "intent/ORD-42",
    request: "!142 draft",
    facts: [
      { label: "identifier", value: "intent/ORD-42" },
      { label: "run", value: "5 · started 14:38" },
      { label: "loop", value: "2 of 3" },
      { label: "opened", value: "19 Aug" },
      { label: "ready since", value: "22 Aug · 09:21" },
    ],
    dependsOn: ["ORD-38"],
    short:
      "One container per job, on the image its step names, holding only the paths that step declared — and gone when the job ends.",
    points: [
      {
        title: "Why now",
        body: "ORD-43 runs the same contract on a cluster, and cannot start until the contract has one implementation behind an interface.",
      },
      {
        title: "What it changes",
        body: "The engine stops knowing anything about Docker; it names an image, paths, limits and a token.",
      },
      {
        title: "Still open",
        body: "Nothing. The last question was answered on 22 August and the intent went ready.",
      },
    ],
    writtenBy: "ordos",
    published: "22 Aug · 14:31",
    document: [
      {
        title: "what it is",
        body: "One container per job, started on the image its step names, with the paths that step declared and nothing else.",
      },
      {
        title: "architecture",
        body: "internal/runner gains a Docker driver behind the runner interface. The driver receives the job's declared paths, its limits and its token, and returns the container's exit code and its output stream.",
      },
      {
        title: "behaviour",
        body: "A job runs in a container of its own and never sees another job's files. The container is gone when the job ends, whether it succeeded or not. A retry starts an empty container and reads durable material again.",
      },
      {
        title: "ux and ui",
        body: "The follow-up page shows a job's container: its image, its limits, its attempts, and its output while it runs.",
      },
      {
        title: "criteria",
        items: [
          "The server starts the runner as a plugin and supervises it.",
          "A job runs on the image its step names, with the paths that step declared and nothing else.",
          "The token minted for the job is in the container, and the container is gone when the job ends.",
          "A job that exceeds its limit is recorded as failed, and its last successful publication is preserved.",
        ],
      },
      {
        title: "out of scope",
        body: "The Kubernetes driver, which is ORD-43. Any cache of downloaded images.",
      },
      { title: "open", body: "Nothing.", open: true },
    ],
    conversation: [
      {
        who: "you",
        at: ago(2 * day + 4 * hour),
        text: "Nothing here says what happens when the image a step names is not on the machine.",
      },
      {
        who: "ordos",
        step: "refinement",
        at: ago(2 * day + 4 * hour - 4 * minute),
        text: "Not decided. Written into the intent under open, and the intent stays unready until it is answered.",
      },
      {
        who: "you",
        at: ago(1 * day + 9 * hour),
        text: "Pull it, and fail the job if the pull fails. Here is what the log looks like today, and the layout I want on the job page.",
        files: [
          { name: "pull-failure.log", bytes: 4096 },
          { name: "job-page.png", bytes: 188416 },
        ],
        note: "ordos fetched both · they live under the intent and travel with it",
      },
      {
        who: "ordos",
        step: "write-intent",
        at: ago(1 * day + 9 * hour - 7 * minute),
        text: "Taken. open is now empty and a criterion was added: a pull that fails records the job as failed. The intent is ready.",
        note: "run 6 · succeeded in 2m 41s",
      },
      {
        who: "you",
        at: ago(1 * day + 4 * hour),
        text: "The review found the token in the working notes. Make sure the proof shows it is gone, not just that it was fixed.",
      },
    ],
    proof: true,
    waiting: {
      question:
        "Six scenarios passed, one recording stopped without closing. Every criterion is carried by a named test, and a pre-merge check refuses the stopped one.",
      reason:
        "run 4 · recorded yesterday 18:12 · your remark on the container scenario started run 5",
      since: 4 * hour + 12 * minute,
    },
  },
  {
    intent: "ORD-43",
    title: "The kubernetes runner",
    want: "the same contract, on a cluster",
    state: "unready",
    moved: 5 * hour + 4 * minute,
    workflow: refining,
    step: 2,
    facts: [
      { label: "identifier", value: "intent/ORD-43" },
      { label: "run", value: "3 · waiting on you" },
      { label: "opened", value: "24 Aug" },
    ],
    dependsOn: ["ORD-42"],
    short:
      "The same isolated job contract as the Docker driver, run on a cluster, reporting container output and termination to the server.",
    points: [
      {
        title: "Why now",
        body: "The contract exists and has one implementation behind it. A second is what proves the interface was the right line.",
      },
      {
        title: "What it changes",
        body: "Nothing in the engine. A cluster is a second plugin, not a second path.",
      },
      {
        title: "Still open",
        body: "What an evicted pod counts as. Nothing moves on this intent until it is answered.",
      },
    ],
    writtenBy: "ordos",
    published: "24 Aug · 18:12",
    document: [
      {
        title: "what it is",
        body: "The same isolated job contract as the Docker driver, run on a cluster, reporting container output and termination to the server.",
      },
      {
        title: "architecture",
        body: "A second driver behind the same runner interface. Nothing of Kubernetes crosses into the engine, and a cluster that is unreachable stops the job rather than the server.",
      },
      {
        title: "criteria",
        items: [
          "A pod runs one job and reports its output and its termination.",
          "The driver reports an evicted pod as an attempt failure.",
        ],
      },
      {
        title: "out of scope",
        body: "Any scheduling of its own: the cluster schedules.",
      },
      {
        title: "open",
        body: "Should a pod evicted by the cluster count as an attempt failure, or as the job never having started? The two lead to different retry behaviour.",
        open: true,
      },
    ],
    conversation: [
      {
        who: "ordos",
        step: "refinement",
        at: ago(5 * hour + 4 * minute),
        text: "An eviction is not a failure of the job and not a success. I cannot finish the criteria without knowing which it counts as, so the intent stays unready.",
      },
    ],
    proof: false,
    waiting: {
      question:
        "Should a pod evicted by the cluster count as an attempt failure, or as the job never having started? The two lead to different retry behaviour and the intent cannot be finished either way.",
      reason:
        "asked by refinement · the intent stays unready until it is answered",
      since: 5 * hour + 4 * minute,
    },
  },
  {
    intent: "ORD-44",
    title: "The hooks face",
    want: "one endpoint, verification before storage",
    state: "in code",
    moved: 3 * minute + 12,
    workflow: coding,
    step: 3,
    branch: "intent/ORD-44",
    facts: [
      { label: "identifier", value: "intent/ORD-44" },
      { label: "run", value: "7 · started 15:02" },
      { label: "loop", value: "1 of 3" },
      { label: "opened", value: "26 Aug" },
      { label: "ready since", value: "27 Aug · 10:44" },
    ],
    short:
      "One endpoint receives every delivery, verifies it against the hook that claims its path, and stores it before replying.",
    points: [
      {
        title: "Why now",
        body: "Every event ordos reacts to arrives this way. Until it verifies before it stores, a forge that is wrong about its own secret fills the store.",
      },
      {
        title: "What it changes",
        body: "One endpoint rather than one per forge, and the hook declaration decides what a path accepts.",
      },
      { title: "Still open", body: "Nothing." },
    ],
    writtenBy: "ordos",
    published: "27 Aug · 10:44",
    document: [
      {
        title: "what it is",
        body: "One endpoint receives every delivery, verifies it against the hook that claims its path, and stores it before replying.",
      },
      {
        title: "architecture",
        body: "internal/hooks holds the declarations and the verification. The server writes the delivery and answers; nothing runs inside the request.",
      },
      {
        title: "behaviour",
        body: "A delivery that fails verification is refused and not stored. An accepted delivery is stored before the reply, so a sender that retries on a timeout cannot lose one.",
      },
      {
        title: "criteria",
        items: [
          "A delivery that fails verification is refused and not stored.",
          "An accepted delivery is stored before the reply.",
          "The same delivery sent twice is stored once.",
        ],
      },
      {
        title: "out of scope",
        body: "What a delivery starts, which the process decides.",
      },
      { title: "open", body: "Nothing.", open: true },
    ],
    conversation: [
      {
        who: "you",
        at: ago(2 * day),
        text: "Verify before you store. A forge with the wrong secret should fill nothing.",
      },
      {
        who: "ordos",
        step: "write-intent",
        at: ago(2 * day - 5 * minute),
        text: "Taken as the first criterion.",
        note: "run 7 · succeeded in 1m 38s",
      },
    ],
    proof: false,
  },
  {
    intent: "ORD-47",
    title: "The agent library",
    want: "the agents a step can name, and what each one is given",
    state: "being specified",
    moved: 48,
    workflow: refining,
    step: 4,
    facts: [
      { label: "identifier", value: "intent/ORD-47" },
      { label: "run", value: "8 · started 15:04" },
      { label: "opened", value: "28 Aug" },
    ],
    short:
      "The agents a step may name, what each one is handed, and what it is allowed to reach while it works.",
    points: [
      {
        title: "Why now",
        body: "Every workflow names agents already, and what each is given is decided in the step rather than once.",
      },
      {
        title: "What it changes",
        body: "A step names an agent; it no longer describes one.",
      },
      { title: "Still open", body: "ordos is still writing it." },
    ],
    writtenBy: "ordos",
    published: "—",
    document: [
      {
        title: "what it is",
        body: "A library of named agents. A step names one, and the library decides what that agent is handed and what it may reach.",
      },
      {
        title: "criteria",
        items: [
          "A step names an agent and declares nothing else about it.",
          "An agent the library does not hold refuses the load.",
        ],
      },
      { title: "open", body: "ordos is writing this intent now.", open: true },
    ],
    conversation: [
      {
        who: "you",
        at: ago(3 * minute),
        text: "Write it: the agents a step can name, and what each one gets. Do not put the profiles in the workflow.",
      },
    ],
    proof: false,
  },
  {
    intent: "ORD-51",
    title: "The ordos-app adapter",
    want: "ordos-board, spoken to like any other tracker",
    state: "stopped",
    moved: 41 * minute,
    workflow: coding,
    step: 2,
    branch: "intent/ORD-51",
    facts: [
      { label: "identifier", value: "intent/ORD-51" },
      { label: "run", value: "9 · stopped 41m ago" },
      { label: "loop", value: "1 of 3" },
      { label: "opened", value: "25 Aug" },
      { label: "ready since", value: "26 Aug · 17:30" },
    ],
    short:
      "The line between the engine and this board, so that ordos reaches ordos-board as it reaches any other tool: through an adapter, and never directly.",
    points: [
      {
        title: "Why now",
        body: "The board is the reason the adapter exists. If ordos knew this board, the separation the project is built on would be gone.",
      },
      {
        title: "What it changes",
        body: "ordos hands the adapter a file and the version before it; the adapter derives what that difference means.",
      },
      {
        title: "Still open",
        body: "Nothing. The run stopped on a job, not on a question.",
      },
    ],
    writtenBy: "ordos",
    published: "26 Aug · 17:30",
    document: [
      {
        title: "what it is",
        body: "An adapter that speaks to ordos-board, written against the same interface as the GitLab adapter and given no privilege they do not have.",
      },
      {
        title: "architecture",
        body: "internal/tracker gains one more implementation. The engine hands it a file and the version before it, and receives what changed in the words the tracker knows.",
      },
      {
        title: "criteria",
        items: [
          "The engine names no route and no field of ordos-board.",
          "An adapter that cannot reach the board stops the run and says so.",
        ],
      },
      { title: "open", body: "Nothing.", open: true },
    ],
    conversation: [
      {
        who: "ordos",
        step: "plan",
        at: ago(41 * minute),
        text: "The job that builds the adapter failed twice on the same step. Nothing runs on this intent until somebody looks at it.",
        note: "run 9 · stopped at plan",
      },
    ],
    proof: false,
  },
  {
    intent: "ORD-60",
    title: "The follow-up page",
    want: "what is running, what stopped, what it cost",
    state: "ready to merge",
    moved: 1 * hour + 22 * minute,
    workflow: coding,
    step: 8,
    branch: "intent/ORD-60",
    request: "!139 out of draft",
    facts: [
      { label: "identifier", value: "intent/ORD-60" },
      { label: "run", value: "10 · ended 08:40" },
      { label: "loop", value: "1 of 3" },
      { label: "opened", value: "20 Aug" },
      { label: "ready since", value: "21 Aug · 11:10" },
    ],
    short:
      "The pages an operator watches ordos through: what is running, what stopped and why, and what all of it costs.",
    points: [
      {
        title: "Why now",
        body: "ordos is debugged by reading a log. One page that says what is running is the difference between watching it and guessing.",
      },
      {
        title: "What it changes",
        body: "It reads the server's API and holds no work of its own, which is what keeps it out of this board's way.",
      },
      {
        title: "Still open",
        body: "Nothing. It is waiting for you to merge it.",
      },
    ],
    writtenBy: "ordos",
    published: "21 Aug · 11:10",
    document: [
      {
        title: "what it is",
        body: "The pages that ship with ordos: what is running, what stopped and why, what waits on a person, and what has been spent.",
      },
      {
        title: "architecture",
        body: "It reads the server's API and holds nothing. Where it names an element it links to the tracker the project uses, and it never holds an opinion about that element.",
      },
      {
        title: "ux and ui",
        body: "Drawn in graphite, on the same fifteen colours this board is drawn in: blue running, violet waiting on a person, red stopped, green done.",
      },
      {
        title: "criteria",
        items: [
          "Every figure it draws comes from one reading, so two figures cannot disagree.",
          "It holds no work of its own and stores nothing.",
          "Where it names an element it links out to the tracker.",
        ],
      },
      {
        title: "out of scope",
        body: "Anything a person answers, which is this board.",
      },
      { title: "open", body: "Nothing.", open: true },
    ],
    conversation: [
      {
        who: "ordos",
        step: "leave-draft",
        at: ago(1 * hour + 22 * minute),
        text: "Every check is green and the request left draft. The merge happens in the code repository; this intent closes itself when the forge says the request landed.",
        note: "run 10 · succeeded in 24m 06s",
      },
    ],
    proof: false,
    waiting: {
      question:
        "Ready for you to read and merge. The merge happens in the code repository; this item closes itself when the forge says the request is merged.",
      reason: "!139 · pipeline green · 14 files changed",
      since: 1 * hour + 22 * minute,
    },
  },
];

/** Intents without a document yet. */
export const unwritten: {
  intent: string;
  title: string;
  want: string;
  moved: number;
}[] = [
  {
    intent: "ORD-63",
    title: "The retry policy",
    want: "how many times, and how long between",
    moved: 3 * day,
  },
  {
    intent: "ORD-64",
    title: "Reloading the process",
    want: "a new declaration without stopping the server",
    moved: 5 * day,
  },
  {
    intent: "ORD-67",
    title: "The second forge",
    want: "github, as one more adapter",
    moved: 6 * day,
  },
  {
    intent: "ORD-71",
    title: "The cost ledger",
    want: "what a run spent, and on what",
    moved: 8 * day,
  },
];

/** The order the roadmap stands in, which a person changes and the board keeps. */
export let order: string[] = [
  "ORD-31",
  "ORD-38",
  "ORD-42",
  "ORD-43",
  "ORD-44",
  "ORD-47",
  "ORD-51",
  "ORD-60",
  "ORD-63",
  "ORD-64",
  "ORD-67",
  "ORD-71",
];

/** When ordos last pushed anything to this board. */
export const updatedAt = ago(48);

/** Find an intent fixture by its identifier. */
export function findIntent(id: string): DemoIntent | undefined {
  return intentRecords.find((one) => one.intent === id);
}

/* ── the proofs recorded on this project ────────────────────────────────── */

/** Fictional proof fixtures, including a stopped recording. */
export const files: Record<string, Recorded> = {
  "ORD-42": recorded,
  "ORD-38": {
    ...recorded,
    id: "ORD-38",
    title: "A run keeps what it wrote",
    sections: structuredClone(recorded.sections),
  },
  "ORD-31": {
    ...recorded,
    id: "ORD-31",
    title: "An interrupted scenario",
    verdict: "interrupted",
    sections: [
      {
        type: "scenarios",
        title: "CLI scenarios",
        surface: "cli",
        scenarios: [
          {
            id: "restart",
            title: "Restart a plugin",
            status: "interrupted",
            steps: [],
          },
        ],
      },
    ],
  },
};

/** What the board holds about each recorded file beyond the file itself: what
 * it counted in it, and when it received it. Whether the reader has read it
 * is tracked separately, by version, since a new recording is always unread. */
export const about: Record<
  string,
  {
    scenarios: {
      passed: number;
      failed: number;
      interrupted: number;
      skipped: number;
      surfaces: number;
    };
    recorded: string;
  }
> = {
  "ORD-42": {
    scenarios: {
      passed: 2,
      failed: 0,
      interrupted: 0,
      skipped: 0,
      surfaces: 1,
    },
    recorded: ago(1 * day + 3 * hour),
  },
  "ORD-38": {
    scenarios: {
      passed: 2,
      failed: 0,
      interrupted: 0,
      skipped: 0,
      surfaces: 1,
    },
    recorded: ago(2 * day),
  },
  "ORD-31": {
    scenarios: {
      passed: 0,
      failed: 0,
      interrupted: 1,
      skipped: 0,
      surfaces: 1,
    },
    recorded: ago(4 * day),
  },
};

/** Read the recorded proof verdict. */
export function verdict(named: string): Verdict {
  return files[named].verdict;
}

/* ── what the board answers ─────────────────────────────────────────────── */

// Restore mutable fixtures between tests.
const pristine = {
  intents: structuredClone(intentRecords),
  proofs: structuredClone(files),
  order: [...order],
};

export function restore(): void {
  intentRecords.splice(
    0,
    intentRecords.length,
    ...structuredClone(pristine.intents),
  );
  for (const key of Object.keys(files)) delete files[key];
  Object.assign(files, structuredClone(pristine.proofs));
  order = [...pristine.order];
}
