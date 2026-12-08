import { IconButton } from "@kilantis/sienna/components/IconButton";

export function DiscussionToggle({
  open,
  controls,
  onClick,
}: {
  open: boolean;
  controls: string;
  onClick: () => void;
}) {
  const label = open ? "Hide discussion" : "Show discussion";
  return (
    <IconButton
      className="discussion-toggle"
      label={label}
      aria-expanded={open}
      aria-controls={controls}
      onClick={onClick}
    >
      <svg
        width="20"
        height="20"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.6"
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
      >
        <rect x="3" y="4" width="18" height="16" rx="2" />
        <path d="M15 4v16" />
        <path d={open ? "m7 9 3 3-3 3" : "m10 9-3 3 3 3"} />
      </svg>
    </IconButton>
  );
}
