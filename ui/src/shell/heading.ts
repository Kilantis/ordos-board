import { useMatches } from "@tanstack/react-router";

/** Page title metadata attached to a route. */
export interface RouteMetadata {
  heading: (named: Record<string, string>) => string;
}

/** Resolve the nearest matched route that supplies a title. */
export function useHeading(): string {
  const matched = useMatches();
  for (let at = matched.length - 1; at >= 0; at -= 1) {
    const metadata = matched[at].staticData as Partial<RouteMetadata>;
    if (metadata.heading !== undefined) {
      return metadata.heading(matched[at].params as Record<string, string>);
    }
  }
  return "ordos-board";
}

declare module "@tanstack/react-router" {
  interface StaticDataRouteOption extends Partial<RouteMetadata> {}
}
