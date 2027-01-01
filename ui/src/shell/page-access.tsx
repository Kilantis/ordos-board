import { useLocation, useMatches } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { pageAllowed, useAllowed } from "./permissions";

/** Apply the access rule from the innermost route that declares one. */
export function PageAccess({ children }: { children: ReactNode }): ReactNode {
  const can = useAllowed();
  const { search } = useLocation();
  const matches = useMatches();
  const declared = [...matches]
    .reverse()
    .find((match) => match.staticData.access !== undefined)?.staticData.access;
  const allowed = pageAllowed(can, declared, search);
  if (allowed === undefined) return null;
  return allowed ? (
    children
  ) : (
    <p role="alert">You do not have permission to view this page.</p>
  );
}
