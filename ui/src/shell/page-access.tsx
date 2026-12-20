import { useLocation, useMatches } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { pageAllowed, useAllowed } from "./permissions";

/**
 * The page, or a refusal when the caller may not open it. The innermost route
 * that declares an access decides.
 */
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
