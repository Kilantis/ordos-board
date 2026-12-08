import { useEffect, useState, type ReactElement } from "react";
import { Link } from "@tanstack/react-router";
import {
  Navigation as SharedNavigation,
  NavSection,
  NavItem,
} from "@kilantis/sienna/components/Navigation";
import { SectionIcon } from "@kilantis/sienna/components/SectionIcon";
import { Star } from "@kilantis/sienna/components/icons";
import { useSession } from "./queries";

export interface Destination {
  path: string;

  label: string;

  group: string;

  /** The permission a reader needs for this page to be worth offering. */
  needs?: string;
}

export const destinations: Destination[] = [
  {
    path: "/",
    label: "Overview",
    group: "Work",
  },
  {
    path: "/brainstorming",
    label: "Brainstorming",
    group: "Work",
  },
  {
    path: "/roadmap",
    label: "Roadmap",
    group: "Work",
  },

  {
    path: "/intents",
    label: "Intents",
    group: "Work",
  },
  {
    path: "/activity",
    label: "Activity",
    group: "Work",
  },
  {
    path: "/runs",
    label: "Runs",
    group: "Work",
  },

  {
    path: "/iam/users",
    label: "Users",
    group: "IAM",
    needs: "iam.users.list",
  },
  {
    path: "/iam/service-accounts",
    label: "Service accounts",
    group: "IAM",
    needs: "iam.serviceAccounts.list",
  },
  {
    path: "/iam/federations",
    label: "Identity federations",
    group: "IAM",
    needs: "federations.list",
  },
  {
    path: "/iam/assignments",
    label: "Role assignments",
    group: "IAM",
    needs: "iam.bindings.list",
  },
  {
    // GET /iam/roles has no permission requirement: any authenticated caller
    // may read the catalog.
    path: "/iam/roles",
    label: "Roles",
    group: "IAM",
  },
  {
    path: "/process",
    label: "Editor",
    group: "Process",
    needs: "process.get",
  },
  {
    path: "/webhooks",
    label: "Webhooks",
    group: "Process",
    needs: "webhooks.list",
  },
  {
    path: "/webhooks/deliveries",
    label: "Deliveries",
    group: "Process",
    needs: "webhooks.deliveries.list",
  },
  {
    path: "/settings",
    label: "Settings",
    group: "Configuration",
    needs: "settings.get",
  },
  {
    path: "/signing-key",
    label: "Signing key",
    group: "Configuration",
    needs: "signingKey.get",
  },
];

export function Navigation({ path }: { path: string }): ReactElement {
  const selected = selectedDestination(path);
  const session = useSession();
  const offered = destinations.filter(
    (one) => !one.needs || (session?.permissions.includes(one.needs) ?? true),
  );
  const groups = [...new Set(offered.map((one) => one.group))];
  const activeGroup = offered.find((one) => one.path === selected)?.group;
  const [expanded, setExpanded] = useState<Record<string, boolean>>({
    [activeGroup ?? "Work"]: true,
  });
  useEffect(() => {
    if (activeGroup)
      setExpanded((current) => ({ ...current, [activeGroup]: true }));
  }, [activeGroup]);
  const scope = `ordos-board-nav-favorites:${session?.account ?? ""}`;
  function readFavorites(): string[] {
    if (!session?.account) return [];
    try {
      const saved: unknown = JSON.parse(localStorage.getItem(scope) ?? "[]");
      return Array.isArray(saved)
        ? saved.filter((item): item is string => typeof item === "string")
        : [];
    } catch {
      return [];
    }
  }
  const [saved, setSaved] = useState(() => ({ scope, paths: readFavorites() }));
  if (saved.scope !== scope) setSaved({ scope, paths: readFavorites() });
  const favorites = saved.scope === scope ? saved.paths : [];
  function toggleFavorite(path: string, enabled: boolean): void {
    const paths = enabled
      ? [...favorites.filter((one) => one !== path), path]
      : favorites.filter((one) => one !== path);
    setSaved({ scope, paths });
    try {
      localStorage.setItem(scope, JSON.stringify(paths));
    } catch {
      /* Session preference still works. */
    }
  }
  function item(one: Destination) {
    return (
      <NavItem
        key={one.path}
        label={one.label}
        selected={one.path === selected}
        favorite={session?.account ? favorites.includes(one.path) : undefined}
        onFavoriteChange={(enabled) => toggleFavorite(one.path, enabled)}
        favoriteLabel={`${favorites.includes(one.path) ? "Remove" : "Add"} ${one.label} ${favorites.includes(one.path) ? "from" : "to"} favorites`}
        render={({ href: _href, ...props }) => (
          <Link {...props} to={one.path} />
        )}
      />
    );
  }
  const favoriteItems = offered.filter((one) => favorites.includes(one.path));
  return (
    <SharedNavigation label="Sections">
      {favoriteItems.length > 0 && (
        <NavSection
          key={`favorites:${path}`}
          label="Favorites"
          icon={<Star />}
          defaultOpen
        >
          {favoriteItems.map(item)}
        </NavSection>
      )}
      {groups.map((group) => (
        <NavSection
          key={`${group}:${path}`}
          label={group}
          icon={
            <SectionIcon
              name={
                group === "Work"
                  ? "roadmap"
                  : group === "IAM"
                    ? "users"
                    : group === "Process"
                      ? "workflows"
                      : "settings"
              }
            />
          }
          active={group === activeGroup}
          open={!!expanded[group]}
          onOpenChange={(open) =>
            setExpanded((current) => ({ ...current, [group]: open }))
          }
        >
          {offered.filter((one) => one.group === group).map(item)}
        </NavSection>
      ))}
    </SharedNavigation>
  );
}

/** Select the longest matching navigation path, including legacy topic links. */
function selectedDestination(path: string): string | undefined {
  if (path.startsWith("/intents/")) return "/intents";
  if (path.startsWith("/topics")) return "/brainstorming";
  let selectedPath: string | undefined;
  for (const destination of destinations) {
    const leads =
      destination.path === "/"
        ? path === "/"
        : path === destination.path || path.startsWith(`${destination.path}/`);
    if (
      leads &&
      (selectedPath === undefined ||
        destination.path.length > selectedPath.length)
    ) {
      selectedPath = destination.path;
    }
  }
  return selectedPath;
}
