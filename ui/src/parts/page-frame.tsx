import type { ReactNode } from "react";
import "./page-frame.css";

/** Shared full-width content frame for list and settings pages. */
export function PageFrame({
  page,
  view,
  children,
}: {
  page: string;
  view?: string;
  children: ReactNode;
}) {
  return (
    <div className="page page-frame" data-page={page} data-view={view}>
      <div className="wrap">{children}</div>
    </div>
  );
}
