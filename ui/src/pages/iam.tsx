/** Shared identity controls. */
import { RoleSelect } from "@kilantis/sienna/components/RoleSelect";
import { useState } from "react";
import type { ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { PageActions } from "../shell/page-actions";
import { PageFrame } from "../parts/page-frame";
import { roles, type BoardRole } from "../api/configuration";
import { useAllowed } from "../shell/permissions";
import "./iam.css";

// Preserve custom role names exactly as entered.
const builtinLabels: Record<string, string> = {
  reader: "Reader",
  editor: "Editor",
  admin: "Admin",
  integration: "Integration",
};

export function roleLabel(role: BoardRole): string {
  if (role === "") return "No role";
  return Object.hasOwn(builtinLabels, role) ? builtinLabels[role] : role;
}

/** Built-in roles and any custom roles this board has defined. */
export function useRoleCatalog() {
  const allowed = useAllowed()("list-roles") === true;
  const catalog = useQuery({
    queryKey: ["roles"],
    queryFn: roles,
    enabled: allowed,
  });
  return {
    data: allowed ? catalog.data : undefined,
    isError: catalog.isError,
    isPending: catalog.isPending,
  };
}

export function rolesLabel(roles: BoardRole[]): string {
  return roles.length ? roles.map(roleLabel).join(", ") : "No role";
}

/** Keep assigned roles selectable even when the catalog is incomplete. */
export function RoleMultiSelect({
  label,
  values,
  disabled,
  onChange,
}: {
  label: string;
  values: BoardRole[];
  disabled?: boolean;
  onChange: (roles: BoardRole[]) => void;
}) {
  const catalog = useRoleCatalog();
  const known = (catalog.data ?? []).map((role) => role.name);
  const missing = values.filter((role) => !known.includes(role));
  return (
    <RoleSelect
      label={label}
      values={values}
      options={[...known, ...missing].map((name) => ({
        value: name,
        label: roleLabel(name),
      }))}
      disabled={disabled}
      onChange={onChange}
    />
  );
}

/** The shared frame of the identity pages. */
export function IamPage({
  view,
  title,
  related,
  action,
  children,
}: {
  view: string;
  title: string;
  related?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <PageFrame page="iam" view={view}>
      <PageActions>
        {action}
        {related}
      </PageActions>
      <section aria-label={title}>{children}</section>
    </PageFrame>
  );
}

/** Refresh affected queries after a successful account change. */
export function useAccountAction(keys: readonly (readonly unknown[])[]) {
  const cache = useQueryClient();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  async function run(action: string, mutate: () => Promise<string>) {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const message = await mutate();
      for (const key of keys) await cache.invalidateQueries({ queryKey: key });
      setNotice(message);
    } catch (thrown) {
      setError(thrown instanceof Error ? thrown.message : `Could not ${action}.`);
    } finally {
      setBusy(false);
    }
  }
  return { busy, notice, error, run, setNotice, setError };
}

export function ActionReport({
  error,
  notice,
}: {
  error: string;
  notice: string;
}) {
  return (
    <>
      {error !== "" && <p role="alert">{error}</p>}
      <p role="status">{notice}</p>
    </>
  );
}
