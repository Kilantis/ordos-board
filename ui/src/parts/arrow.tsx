import type { ReactElement } from "react";

/** Disclosure icon; CSS rotates it when its section is open. */
export function Arrow(): ReactElement {
  return (
    <svg className="arrow" viewBox="0 0 16 16" aria-hidden="true">
      <path d="M6 4l4 4-4 4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}
