import { PageFrame } from "../parts/page-frame";
import { PageActions } from "../shell/page-actions";
import type { ReactElement } from "react";
import { Link } from "@tanstack/react-router";
import { overview } from "../api/api";
import type {
  Notification,
  OverviewData,
  ProcessDefinition,
  RoadmapItem,
} from "../api/api";
import { errorMessage } from "../api/errors";
import {
  formatTime,
  formatDuration,
  secondsSince,
  formatElapsed,
} from "../format";
import { Note } from "../parts/note";
import { State } from "../parts/pill";
import { useAllowed } from "../shell/permissions";
import { useApiQuery } from "../shell/queries";
import { useProcessDefinition } from "../process";
import "./overview.css";

/** Overview of pending decisions, reviews and active work. */
export function Overview(): ReactElement {
  const notifications = useAllowed()("list-notifications") === true;
  const answer = useApiQuery(["to-answer", notifications], () =>
    overview(notifications),
  );
  const processDefinition = useProcessDefinition();
  return (
    <PageFrame page="answer">
      {answer.data === undefined && <Note>Loading overview…</Note>}
      {answer.data !== undefined && !answer.data.ok && (
        <Note error>{errorMessage(answer.data.error)}</Note>
      )}
      {answer.data !== undefined && answer.data.ok && (
        <OverviewContent
          overview={answer.data.value}
          processDefinition={processDefinition}
        />
      )}
    </PageFrame>
  );
}

function OverviewContent({
  overview,
  processDefinition,
}: {
  overview: OverviewData;
  processDefinition: ProcessDefinition | undefined;
}): ReactElement {
  const actions = overview.pendingActions;
  return (
    <>
      <div className="home-summary">
        {actions !== undefined && (
          <div>
            <b>
              {actions.length}
              {overview.moreActions ? "+" : ""}
            </b>
            <span>Unread activity</span>
          </div>
        )}
        <div>
          <b>{overview.openIntents}</b>
          <span>Open intents</span>
        </div>
        <PageActions>
          <Link
            className="ds-button ds-button--quiet overview-roadmap"
            to="/roadmap"
          >
            Open roadmap →
          </Link>
        </PageActions>
      </div>
      {actions !== undefined && actions.length > 0 && (
        <section className="grp">
          <div className="grp__h">
            <span className="grp__t">Unread activity</span>
            {actions.length > 1 && (
              <span className="grp__n">{actions.length}</span>
            )}
          </div>
          {actions.map((one) => (
            <NotificationCard key={one.id} notification={one} />
          ))}
        </section>
      )}
      {actions?.length === 0 && <Note>No unread notifications.</Note>}
      <section className="grp">
        <div className="grp__h">
          <span className="grp__t">Recently updated intents</span>
          <Link className="grp__n" to="/roadmap">
            View all
          </Link>
        </div>
        <div className="card">
          {overview.activeIntents.map((one) => (
            <ActiveIntentRow
              key={one.intent}
              activeIntent={one}
              processDefinition={processDefinition}
            />
          ))}
          {overview.activeIntents.length === 0 && (
            <div className="home-empty">No active work.</div>
          )}
        </div>
      </section>
    </>
  );
}

/** Notifications without an intent have no intent link. */
function NotificationCard({
  notification,
}: {
  notification: Notification;
}): ReactElement {
  const body = (
    <>
      <span className="id">{notification.intent ?? ""}</span>
      <span className="ask__t">{notification.summary}</span>
      <span className="ask__w">
        <b>{formatElapsed(notification.at)}</b>since{" "}
        {formatTime(notification.at)}
      </span>
    </>
  );
  if (!useAllowed()("get-intent") || notification.intent === undefined) {
    return <div className="ask ask--flat">{body}</div>;
  }
  return (
    <Link
      className="ask"
      to="/intents/$intent"
      params={{ intent: notification.intent }}
    >
      {body}
    </Link>
  );
}

function ActiveIntentRow({
  activeIntent,
  processDefinition,
}: {
  activeIntent: RoadmapItem;
  processDefinition: ProcessDefinition | undefined;
}): ReactElement {
  const done =
    activeIntent.progress === undefined || activeIntent.progress.stepCount === 0
      ? 0
      : activeIntent.progress.stepIndex / activeIntent.progress.stepCount;
  const body = (
    <>
      <span className="id">{activeIntent.intent}</span>
      <span className="mov__t">{activeIntent.title}</span>
      <span>
        <State
          processDefinition={processDefinition}
          state={activeIntent.state}
          wide
        />
      </span>
      <span className="mov__s">
        <span className="mov__n">
          {activeIntent.progress === undefined
            ? "no run"
            : activeIntent.progress.summary !== undefined
              ? activeIntent.progress.summary
              : `${activeIntent.progress.step} ${activeIntent.progress.stepIndex}/${activeIntent.progress.stepCount}`}
        </span>
        {done > 0 && (
          <span className="bar">
            <i style={{ width: `${Math.round(done * 100)}%` }} />
          </span>
        )}
      </span>
      <span className="mov__w">
        {formatDuration(secondsSince(activeIntent.moved))}
      </span>
    </>
  );
  if (!useAllowed()("get-intent")) return <div className="mov">{body}</div>;
  return (
    <Link
      className="mov"
      to="/intents/$intent"
      params={{ intent: activeIntent.intent }}
    >
      {body}
    </Link>
  );
}
