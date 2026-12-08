import type { ReactElement } from "react";
import { Pagination } from "@kilantis/sienna/components/Pagination";

export function Pager({
  compact = false,
  page,
  next,
  rowCount,
  size,
  onPage,
  onSize,
}: {
  compact?: boolean;
  page: number;
  next?: string;
  rowCount?: number;
  size: number;
  onPage: (page: number) => void;
  onSize: (size: number) => void;
}): ReactElement {
  return (
    <Pagination
      page={page}
      rowCount={rowCount}
      pageSize={size}
      pageSizeOptions={[20, 50, 100, 200]}
      onPageSizeChange={compact ? undefined : onSize}
      hasPrevious={page > 1}
      hasNext={Boolean(next)}
      onPrevious={() => onPage(page - 1)}
      onNext={() => onPage(page + 1)}
      labels={{ pageSize: "Rows" }}
    />
  );
}
