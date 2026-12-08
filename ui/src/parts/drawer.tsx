import type { ReactElement, ReactNode, RefObject } from "react";
import { useBlocker } from "@tanstack/react-router";
import { FormPanel } from "@kilantis/sienna/components/FormPanel";

export function Drawer({
  frame,
  title,
  busy,
  error,
  dirty,
  onClose,
  children,
}: {
  frame: RefObject<HTMLDialogElement | null>;
  title: string;
  busy: boolean;
  error?: string;
  dirty: boolean;
  onClose: () => void;
  children: ReactNode;
}): ReactElement {
  function mayClose(): boolean {
    return !busy && (!dirty || window.confirm("Discard unsaved changes?"));
  }
  useBlocker({
    shouldBlockFn: () => !mayClose(),
    enableBeforeUnload: dirty || busy,
  });

  return (
    <FormPanel
      open
      title={title}
      dialogRef={frame}
      busy={busy}
      dirty={dirty}
      beforeClose={mayClose}
      onClose={onClose}
    >
      <div className="board-form">
        {error && <p role="alert">{error}</p>}
        {children}
      </div>
    </FormPanel>
  );
}
