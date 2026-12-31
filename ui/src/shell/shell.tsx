import { AppShell } from "@kilantis/sienna/components/AppShell";
import { CursorPositions } from "../parts/pagination";
import { PageActionsTarget } from "./page-actions";
import { AccountMenu } from "./account-menu";
import { useEffect, useLayoutEffect, useState } from "react";
import type { ReactElement, ReactNode } from "react";
import { useLocation, useNavigate } from "@tanstack/react-router";
import { renewSession, session } from "../api/api";
import { signInPath } from "../pages/sign-in";
import { Navigation } from "./navigation";
import { PageAccess } from "./page-access";
import { useApiQuery } from "./queries";
import { useQueryClient } from "@tanstack/react-query";
import { Breadcrumbs, PageTrailProvider } from "./breadcrumbs";
import { ThemeSwitch } from "./theme";

// How close to its end a session is renewed. An hour is long enough that a
// slow page, a closed laptop or a lost connection still leaves room to renew,
// and short enough that a board's session lifetime still means something.
const renewWithin = 60 * 60 * 1000;

/** Shared sidebar, breadcrumb and slots for page and discussion actions. */
export function Shell({ children }: { children?: ReactNode }): ReactElement {
  const { pathname } = useLocation();
  const [actionsTarget, setActionsTarget] = useState<HTMLDivElement | null>(
    null,
  );
  const [positions] = useState(() => new Map());
  const [collapsed, setCollapsed] = useState(() => {
    try {
      return localStorage.getItem("ordos-board-side") === "folded";
    } catch {
      return false;
    }
  });
  function changeCollapsed(value: boolean) {
    setCollapsed(value);
    try {
      localStorage.setItem("ordos-board-side", value ? "folded" : "open");
    } catch {
      /* The layout still changes for this session. */
    }
  }

  const answer = useApiQuery(["session"], session);
  const cache = useQueryClient();
  const sessionData =
    answer.data !== undefined && answer.data.ok ? answer.data.value : undefined;
  const account = sessionData?.account;
  const [owner, setOwner] = useState(account);
  useLayoutEffect(() => {
    if (owner === account) return;
    cache.removeQueries({ predicate: (query) => query.queryKey[0] !== "session" });
    positions.clear();
    setOwner(account);
  }, [account, owner, cache, positions]);
  const expires = sessionData?.expires;
  useEffect(() => {
    if (expires === undefined) return;
    const left = Date.parse(expires) - Date.now();
    if (!Number.isFinite(left) || left <= 0) return;
    let active = true;
    const timer = window.setTimeout(
      () => {
        void renewSession().then((renewed) => {
          if (active && renewed.ok) cache.setQueryData(["session"], renewed);
        });
      },
      Math.max(0, left - renewWithin),
    );
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [expires, cache, account]);
  // Nothing here is readable without a session, so a refused one sends the
  // person to sign in rather than leaving every panel showing the same refusal.
  const refused =
    answer.data !== undefined &&
    !answer.data.ok &&
    answer.data.error.code === "FORBIDDEN";
  const go = useNavigate();
  useEffect(() => {
    if (refused) void go({ to: signInPath });
  }, [refused, go]);
  if (owner !== account || !account) {
    return <p role="status">{answer.data && !answer.data.ok ? answer.data.error.message : "Loading session…"}</p>;
  }
  return (
    <PageTrailProvider key={account}>
      <CursorPositions.Provider value={positions}>
        <PageActionsTarget.Provider value={actionsTarget}>
          <AppShell
            brand="ordos-board"
            collapsed={collapsed}
            onCollapsedChange={changeCollapsed}
            navigation={<Navigation path={pathname} />}
            breadcrumbs={<Breadcrumbs />}
            account={
              <div className="ds-account-controls">
                <ThemeSwitch />
                <AccountMenu account={sessionData?.account} />
              </div>
            }
            actions={
              <div ref={setActionsTarget} className="ds-page-actions board-page-actions" />
            }
            version={import.meta.env.VITE_BUILD_VERSION ?? "dev"}
          >
            <PageAccess>{children}</PageAccess>
          </AppShell>
        </PageActionsTarget.Provider>
      </CursorPositions.Provider>
    </PageTrailProvider>
  );
}
