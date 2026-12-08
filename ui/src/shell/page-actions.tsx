import { createContext, useContext } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";

export const PageActionsTarget = createContext<HTMLElement | null>(null);

export function PageActions({
  children,
  target,
}: {
  children: ReactNode;
  target?: HTMLElement | null;
}) {
  const scope = useContext(ActionsScope);
  const shellTarget = useContext(PageActionsTarget);
  if (scope && !scope.enabled) return null;
  const wrapped = scope ? (
    <fieldset className="scoped-page-actions" disabled={scope.disabled}>
      {children}
    </fieldset>
  ) : (
    <>{children}</>
  );
  const destination = target === undefined ? shellTarget : target;
  return destination
    ? createPortal(wrapped, destination)
    : target === undefined
      ? wrapped
      : null;
}

const ActionsScope = createContext<{
  enabled: boolean;
  disabled: boolean;
} | null>(null);
export function PageActionsScope({
  enabled,
  disabled,
  children,
}: {
  enabled: boolean;
  disabled: boolean;
  children: ReactNode;
}) {
  return (
    <ActionsScope.Provider value={{ enabled, disabled }}>
      {children}
    </ActionsScope.Provider>
  );
}
