import type { ReactNode } from "react";
import { FilterBar as SharedFilterBar } from "@kilantis/sienna/components/FilterBar";

export function FilterBar({
  search,
  children,
  className = "",
}: {
  search: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <div className={className}>
      <SharedFilterBar search={search} controls={children} />
    </div>
  );
}
