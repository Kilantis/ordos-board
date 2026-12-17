import { RoleSelect } from "@kilantis/sienna/components/RoleSelect";
/** Shared identity controls. */
import { useState } from "react";
import type { ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMay } from "../shell/queries";
import { PageActions } from "../shell/page-actions";
import { PageFrame } from "../parts/page-frame";
import { roles, type BoardRole, type RoleInfo } from "../api/configuration";
import "./iam.css";

// Only the four builtin roles get a friendlier display label; a custom
// role's name is already what an operator chose to call it.
const builtinLabels: Record<string, string> = {
  reader: "Reader",
  editor: "Editor",
  admin: "Admin",
  integration: "Integration",
};

/** The role as people read it. An account may hold none, since roles are
 * granted from Assignments and a new account starts without one. */
export function roleLabel(role: BoardRole): string {
  if (role === "") return "No role";
  return Object.hasOwn(builtinLabels, role) ? builtinLabels[role] : role;
}

/** Builtin roles and any custom roles this board has defined. */
export function useRoleCatalog() {
  const enabled = useMay("iam.roles.list");
  return useQuery({ queryKey: ["roles"], queryFn: roles, enabled });
}

/** How a set of roles reads: each name joined, or "No role" when empty. */
export function rolesLabel(roles: BoardRole[]): string {
  return roles.length ? roles.map(roleLabel).join(", ") : "No role";
}

/** Choose any number of roles from the live catalog: an IAM binding may
 * hold several roles at once. */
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
  if (!catalog.isEnabled) {
    return (
      <label className="fld">
        {label} (one name per line)
        <textarea
          disabled={disabled}
          defaultValue={values.join("\n")}
          onChange={(event) =>
            onChange(
              event.target.value
                .split("\n")
                .map((name) => name.trim())
                .filter(Boolean),
            )
          }
        />
      </label>
    );
  }
  const known = catalog.data ?? [];
  const missing = values.filter(
    (role) => !known.some((one) => one.name === role),
  );
  const options: RoleInfo[] = [
    ...known,
    ...missing.map((role) => ({ name: role, builtin: false, permissions: [] })),
  ];
  return (
    <RoleSelect
      label={label}
      values={values}
      options={options.map((one) => ({
        value: one.name,
        label: roleLabel(one.name),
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

/** Run one account change at a time and say how it went. */
export function useAccountAction(keys: readonly (readonly unknown[])[]) {
  const cache = useQueryClient();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  async function run(what: string, doing: () => Promise<string>) {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const done = await doing();
      for (const key of keys) await cache.invalidateQueries({ queryKey: key });
      setNotice(done);
    } catch (thrown) {
      setError(thrown instanceof Error ? thrown.message : `Could not ${what}.`);
    } finally {
      setBusy(false);
    }
  }
  return { busy, notice, error, run, setNotice, setError };
}

/** What the last action said, for both outcomes. */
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
