import { useStorageKey } from "../shell/queries";
import {
  Breadcrumbs as SharedBreadcrumbs,
  type BreadcrumbItem,
} from "@kilantis/sienna/components/Breadcrumbs";
import {
  createContext,
  useContext,
  useEffect,
  useState,
  useRef,
  type ReactNode,
} from "react";
import { Link, useLocation } from "@tanstack/react-router";
import { destinations } from "./navigation";

const PageTrailContext = createContext<{
  trail: string | null;
  onReturn?: () => void;
  setReturn: (callback: (() => void) | undefined) => void;
  setTrail: (value: string | null) => void;
}>({ trail: null, setTrail: () => {}, setReturn: () => {} });

export function PageTrailProvider({ children }: { children: ReactNode }) {
  const [trail, setTrail] = useState<string | null>(null);
  const [onReturn, setReturn] = useState<(() => void) | undefined>();
  return (
    <PageTrailContext.Provider
      value={{
        trail,
        setTrail,
        onReturn,
        setReturn: (callback) => setReturn(() => callback),
      }}
    >
      {children}
    </PageTrailContext.Provider>
  );
}

export function useTrail(value: string | null, onReturn?: () => void): void {
  const { setTrail, setReturn } = useContext(PageTrailContext);
  const callback = useRef(onReturn);
  callback.current = onReturn;
  useEffect(() => {
    setTrail(value);
    setReturn(() => callback.current?.());
    return () => {
      setTrail(null);
      setReturn(undefined);
    };
  }, [setTrail, value]);
}

function decoded(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

type Crumb = { path: string; search: Record<string, unknown>; label: string };
export function Breadcrumbs() {
  const location = useLocation();
  const { trail: pageTrail, onReturn } = useContext(PageTrailContext);
  const path = location.pathname.replace(/^\/topics(?=\/|$)/, "/brainstorming");
  const destination = [...destinations]
    .sort((a, b) => b.path.length - a.path.length)
    .find((one) =>
      one.path === "/"
        ? path === "/"
        : path === one.path || path.startsWith(one.path + "/"),
    );
  const detail =
    destination && path.slice(destination.path.length).replace(/^\//, "");
  const current: Crumb = {
    path: location.pathname,
    search: { ...location.search },
    label: detail ? decoded(detail) : (destination?.label ?? "Page not found"),
  };
  const fallback: Crumb[] =
    detail && destination
      ? [
          { path: destination.path, search: {}, label: destination.label },
          current,
        ]
      : [current];
  const storageKey = useStorageKey();
  const historyKey = storageKey("ordos-board-breadcrumb-trail");
  const [history, setHistory] = useState<{ href: string; trail: Crumb[] }>(
    () => {
      try {
        const saved = JSON.parse(
          sessionStorage.getItem(historyKey) ?? "null",
        );
        if (
          saved?.href === location.href &&
          Array.isArray(saved.trail) &&
          saved.trail.every(
            (c: Crumb) =>
              c &&
              typeof c.path === "string" &&
              typeof c.label === "string" &&
              c.search &&
              typeof c.search === "object",
          )
        )
          return saved;
      } catch {
        /* Fall back to the route hierarchy. */
      }
      return { href: location.href, trail: fallback };
    },
  );
  let trail = history.trail;
  if (history.href !== location.href) {
    const existing = trail.findIndex((crumb) => crumb.path === current.path);
    trail = !detail
      ? [current]
      : existing >= 0
        ? [...trail.slice(0, existing), current]
        : [...trail, current];
    setHistory({ href: location.href, trail });
  }
  useEffect(() => {
    try {
      sessionStorage.setItem(historyKey, JSON.stringify(history));
    } catch {
      /* Navigation also works without storage. */
    }
  }, [history, historyKey]);
  const proof =
    destination?.path === "/intents" && location.search.tab === "proof";
  const items: (BreadcrumbItem & { search?: Record<string, unknown> })[] = [
    { key: "home", label: "ordos-board", href: "/" },
    ...trail.map((crumb, index) => ({
      key: crumb.path,
      label: crumb.label,
      href: crumb.path,
      onClick: pageTrail && index === trail.length - 1 ? onReturn : undefined,
      search:
        index === trail.length - 1
          ? { ...crumb.search, tab: "intent" }
          : crumb.search,
    })),
    ...(pageTrail ? [{ key: "page", label: pageTrail }] : []),
    ...(proof ? [{ key: "proof", label: "Proof" }] : []),
  ];
  return (
    <SharedBreadcrumbs
      items={items.map((item, index) => index === items.length - 1
        ? { ...item, label: <span role="heading" aria-level={1}>{item.label}</span> }
        : item)}
      renderLink={(item, props) => (
        <Link
          to={item.href ?? "/"}
          search={items.find((crumb) => crumb.key === item.key)?.search}
          onClick={item.onClick}
          className={props.className}
        >
          {props.children}
        </Link>
      )}
    />
  );
}
