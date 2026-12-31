import { ErrorState } from "@kilantis/sienna/components/states";
import { Intents } from "./pages/kanban";
import { Topics } from "./pages/topics";
import {
  redirect,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  useLocation,
} from "@tanstack/react-router";
import { lazy, Suspense, useEffect } from "react";
import type { SearchSchemaInput } from "@tanstack/react-router";
import type { ReactElement } from "react";
import { Explore } from "./pages/explore";
import { Overview } from "./pages/overview";
import { OneIntent } from "./pages/intent";
import { Roadmap, parseRoadmapSearch } from "./pages/roadmap";
const Settings = lazy(() =>
  import("./pages/settings").then((module) => ({ default: module.Settings })),
);
const ProcessEditor = lazy(() =>
  import("./pages/workflow-editor").then((module) => ({
    default: module.ProcessEditor,
  })),
);
const Webhooks = lazy(() =>
  import("./pages/webhook-editor").then((module) => ({
    default: module.Webhooks,
  })),
);
const WebhookDeliveries = lazy(() =>
  import("./pages/webhook-deliveries").then((module) => ({
    default: module.WebhookDeliveries,
  })),
);
const SigningKey = lazy(() =>
  import("./pages/signing-key").then((module) => ({
    default: module.SigningKey,
  })),
);
import { SignIn, signInPath } from "./pages/sign-in";
const Users = lazy(() =>
  import("./pages/users").then((module) => ({ default: module.Users })),
);
const ServiceAccounts = lazy(() =>
  import("./pages/service-accounts").then((module) => ({
    default: module.ServiceAccounts,
  })),
);
const Assignments = lazy(() =>
  import("./pages/assignments").then((module) => ({
    default: module.Assignments,
  })),
);
const Roles = lazy(() =>
  import("./pages/roles").then((module) => ({ default: module.Roles })),
);
const Federations = lazy(() =>
  import("./pages/federations").then((module) => ({
    default: module.Federations,
  })),
);
import { Note } from "./parts/note";
import type { RouteMetadata } from "./shell/heading";
import { useHeading } from "./shell/heading";
import { Shell } from "./shell/shell";
import type { RouteAccess } from "./shell/permissions";

const root = createRootRoute({
  component: PageTitle,
  errorComponent: PageError,
  notFoundComponent: NotAPage,
  staticData: { heading: () => "not a page" } satisfies RouteMetadata,
});

// Update the browser title when the route changes.
function PageTitle(): ReactElement {
  const title = useHeading();
  const { pathname } = useLocation();
  useEffect(() => {
    document.title = `ordos-board — ${title}`;
  }, [title]);
  return (
    <>
      <Outlet />
      {pathname === signInPath && (
        <footer className="build-version">
          {import.meta.env.VITE_BUILD_VERSION ?? "dev"}
        </footer>
      )}
    </>
  );
}

const signingIn = createRoute({
  getParentRoute: () => root,
  path: signInPath,
  component: SignIn,
  staticData: { heading: () => "sign in" } satisfies RouteMetadata,
});

// Share navigation across application pages.
const framed = createRoute({
  getParentRoute: () => root,
  id: "framed",
  errorComponent: () => (
    <Shell>
      <PageError />
    </Shell>
  ),
  component: () => (
    <Shell>
      <Outlet />
    </Shell>
  ),
});

const overviewPage = createRoute({
  getParentRoute: () => framed,
  path: "/",
  component: Overview,
  staticData: {
    access: "list-intents",
    heading: () => "overview",
  } satisfies RouteMetadata & RouteAccess,
});

const roadmap = createRoute({
  getParentRoute: () => framed,
  path: "/roadmap",
  component: () => <Roadmap search={roadmap.useSearch()} />,
  validateSearch: (search: Record<string, unknown> & SearchSchemaInput) =>
    parseRoadmapSearch(search),
  staticData: {
    access: "list-intents",
    heading: () => "roadmap",
  } satisfies RouteMetadata & RouteAccess,
});

const intents = createRoute({
  getParentRoute: () => framed,
  path: "/intents",
  component: () => <Intents search={intents.useSearch()} />,
  validateSearch: (search: Record<string, unknown> & SearchSchemaInput) => {
    const { query, pending } = parseRoadmapSearch(search);
    return { query, pending };
  },
  staticData: {
    access: { allOf: ["list-intents", "get-process"] },
    heading: () => "intents",
  } satisfies RouteMetadata & RouteAccess,
});
// The accounts screen became the IAM pages; its old address still leads there.
const accounts = createRoute({
  getParentRoute: () => framed,
  path: "/accounts",
  beforeLoad: () => {
    throw redirect({ to: "/iam/users", replace: true });
  },
});
const identities = createRoute({
  getParentRoute: () => framed,
  path: "/iam",
  beforeLoad: () => {
    throw redirect({ to: "/iam/users", replace: true });
  },
});
const iamUsers = createRoute({
  getParentRoute: () => framed,
  path: "/iam/users",
  component: () => (
    <Suspense fallback={<p>Loading…</p>}>
      <Users />
    </Suspense>
  ),
  staticData: {
    access: "list-users",
    heading: () => "users",
  } satisfies RouteMetadata & RouteAccess,
});
const iamServiceAccounts = createRoute({
  getParentRoute: () => framed,
  path: "/iam/service-accounts",
  component: () => (
    <Suspense fallback={<p>Loading…</p>}>
      <ServiceAccounts />
    </Suspense>
  ),
  staticData: {
    access: "list-service-accounts",
    heading: () => "service accounts",
  } satisfies RouteMetadata & RouteAccess,
});
const iamFederations = createRoute({
  getParentRoute: () => framed,
  path: "/iam/federations",
  component: () => (
    <Suspense fallback={<p>Loading…</p>}>
      <Federations />
    </Suspense>
  ),
  staticData: {
    access: "list-federations",
    heading: () => "identity federations",
  } satisfies RouteMetadata & RouteAccess,
});
const iamAssignments = createRoute({
  getParentRoute: () => framed,
  path: "/iam/assignments",
  component: () => (
    <Suspense fallback={<p>Loading…</p>}>
      <Assignments />
    </Suspense>
  ),
  staticData: {
    access: "list-iam-bindings",
    heading: () => "assignments",
  } satisfies RouteMetadata & RouteAccess,
});
const iamRoles = createRoute({
  getParentRoute: () => framed,
  path: "/iam/roles",
  component: () => (
    <Suspense fallback={<p>Loading…</p>}>
      <Roles />
    </Suspense>
  ),
  staticData: {
    access: "list-roles",
    heading: () => "roles",
  } satisfies RouteMetadata & RouteAccess,
});
const brainstorming = createRoute({
  getParentRoute: () => framed,
  path: "/brainstorming",
  staticData: {
    access: "list-topics",
    heading: () => "brainstorming",
  } satisfies RouteMetadata & RouteAccess,
  component: () => <Topics />,
});
const brainstorm = createRoute({
  getParentRoute: () => framed,
  path: "/brainstorming/$topic",
  staticData: {
    access: "get-topic",
    heading: () => "brainstorming",
  } satisfies RouteMetadata & RouteAccess,
  component: () => <Topics named={brainstorm.useParams().topic} />,
});

const oneIntent = createRoute({
  getParentRoute: () => framed,
  path: "/intents/$intent",
  validateSearch: (
    search: Record<string, unknown> & SearchSchemaInput,
  ): { tab: "intent" | "proof" } => ({
    tab: search.tab === "proof" ? "proof" : "intent",
  }),
  component: () => {
    const { intent } = oneIntent.useParams();
    // Reset local form state when switching intents.
    return (
      <OneIntent key={intent} named={intent} tab={oneIntent.useSearch().tab} />
    );
  },
  staticData: {
    access: "get-intent",
    heading: (named) => named.intent,
  } satisfies RouteMetadata & RouteAccess,
});

const proofs = createRoute({
  getParentRoute: () => framed,
  path: "/proofs",
  beforeLoad: () => {
    throw redirect({
      to: "/roadmap",
      search: { pending: true },
      replace: true,
    });
  },
});
const oneProof = createRoute({
  getParentRoute: () => framed,
  path: "/proofs/$proof",
  beforeLoad: ({ params }) => {
    // Proof is a singleton of its intent now: an old link's address is the
    // intent ID itself.
    throw redirect({
      to: "/intents/$intent",
      params: { intent: params.proof },
      search: { tab: "proof" },
      replace: true,
    });
  },
});

const settings = createRoute({
  getParentRoute: () => framed,
  path: "/settings",
  component: () => (
    <Suspense fallback={<p>Loading settings…</p>}>
      <Settings />
    </Suspense>
  ),
  staticData: {
    access: "get-settings",
    heading: () => "settings",
  } satisfies RouteMetadata & RouteAccess,
});

const processEditor = createRoute({
  getParentRoute: () => framed,
  path: "/process",
  component: () => (
    <Suspense fallback={<p>Loading the process…</p>}>
      <ProcessEditor />
    </Suspense>
  ),
  staticData: {
    access: "get-process",
    heading: () => "process states",
  } satisfies RouteMetadata & RouteAccess,
});

const webhooksEditor = createRoute({
  getParentRoute: () => framed,
  path: "/webhooks",
  component: () => (
    <Suspense fallback={<p>Loading webhooks…</p>}>
      <Webhooks />
    </Suspense>
  ),
  staticData: {
    access: "list-webhooks",
    heading: () => "webhooks",
  } satisfies RouteMetadata & RouteAccess,
});

const webhookDeliveries = createRoute({
  getParentRoute: () => framed,
  path: "/webhooks/deliveries",
  component: () => (
    <Suspense fallback={<p>Loading deliveries…</p>}>
      <WebhookDeliveries />
    </Suspense>
  ),
  staticData: {
    access: "list-webhook-deliveries",
    heading: () => "webhook deliveries",
  } satisfies RouteMetadata & RouteAccess,
});

const signingKeyPage = createRoute({
  getParentRoute: () => framed,
  path: "/signing-key",
  component: () => (
    <Suspense fallback={<p>Loading the signing key…</p>}>
      <SigningKey />
    </Suspense>
  ),
  staticData: {
    access: "get-signing-key",
    heading: () => "signing key",
  } satisfies RouteMetadata & RouteAccess,
});

const overview = createRoute({
  getParentRoute: () => framed,
  path: "/overview",
  beforeLoad: () => {
    throw redirect({ to: "/", replace: true });
  },
});

const activity = createRoute({
  getParentRoute: () => framed,
  path: "/activity",
  component: () => <Explore page="activity" />,
  staticData: {
    access: "list-notifications",
    heading: () => "activity",
  } satisfies RouteMetadata & RouteAccess,
});

const runs = createRoute({
  getParentRoute: () => framed,
  path: "/runs",
  component: () => <Explore page="runs" />,
  staticData: {
    access: { allOf: ["list-runs", "get-intent"] },
    heading: () => "runs",
  } satisfies RouteMetadata & RouteAccess,
});

const dependencies = createRoute({
  getParentRoute: () => framed,
  path: "/dependencies",
  beforeLoad: () => {
    throw redirect({ to: "/roadmap", replace: true });
  },
  staticData: { heading: () => "dependencies" } satisfies RouteMetadata,
});

const topics = createRoute({
  getParentRoute: () => framed,
  path: "/topics",
  component: () => <Topics />,
  staticData: {
    access: "list-topics",
    heading: () => "topics",
  } satisfies RouteMetadata & RouteAccess,
});
const topic = createRoute({
  getParentRoute: () => framed,
  path: "/topics/$topic",
  component: () => <Topics named={topic.useParams().topic} />,
  staticData: {
    access: "get-topic",
    heading: () => "topic discussion",
  } satisfies RouteMetadata & RouteAccess,
});

const execution = createRoute({
  getParentRoute: () => framed,
  path: "/runs/$intent",
  component: () => (
    <Explore
      key={execution.useParams().intent}
      page="runs"
      named={execution.useParams().intent}
    />
  ),
  staticData: {
    access: "get-intent",
    heading: (named) => `${named.intent} · execution`,
  } satisfies RouteMetadata & RouteAccess,
});

// Show the unmatched address.
function NotAPage(): ReactElement {
  const { pathname } = useLocation();
  return (
    <Shell>
      <div className="page">
        <Note>{`This board serves no page at ${pathname}.`}</Note>
      </div>
    </Shell>
  );
}

const tree = root.addChildren([
  signingIn,
  framed.addChildren([
    overviewPage,
    roadmap,
    intents,
    accounts,
    identities,
    iamUsers,
    iamServiceAccounts,
    iamFederations,
    iamAssignments,
    iamRoles,
    brainstorming,
    brainstorm,
    oneIntent,
    proofs,
    oneProof,
    settings,
    processEditor,
    webhooksEditor,
    webhookDeliveries,
    signingKeyPage,
    overview,
    activity,
    runs,
    execution,
    dependencies,
    topics,
    topic,
  ]),
]);

// Restore scroll position when navigating back.
export const router = createRouter({
  routeTree: tree,
  scrollRestoration: true,
});

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}

function PageError(): ReactElement {
  return (
    <ErrorState
      title="Could not open this page"
      description={<a href="/">Back to overview</a>}
      retryLabel="Reload page"
      onRetry={() => window.location.reload()}
    />
  );
}
