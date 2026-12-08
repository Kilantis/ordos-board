import { useMediaQuery } from "../shell/use-media-query";
import type { ReactNode } from "react";
import { DiscussionToggle } from "./discussion-toggle";
import "./discussion-panel.css";

export function DiscussionPanel({
  id,
  className,
  open,
  onToggle,
  children,
}: {
  id: string;
  className: string;
  open: boolean;
  onToggle: () => void;
  children: ReactNode;
}) {
  const compact = useMediaQuery("(max-width: 1100px)");
  const toggle = (
    <DiscussionToggle
      open={open}
      controls={id + "-content"}
      onClick={onToggle}
    />
  );
  return (
    <>
      {/* Outside the aside so it stays reachable while compact hides it. */}
      {compact && <div className="discussion-toggle-slot">{toggle}</div>}
      <aside
        className={className + " discussion-panel"}
        data-comments-open={open}
        hidden={compact && !open}
      >
        {!compact && toggle}
        <div
          id={id + "-content"}
          className="discussion-panel-content"
          hidden={!open}
        >
          {children}
        </div>
      </aside>
    </>
  );
}
