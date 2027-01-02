import { lazy, Suspense, useState } from "react";
import { createPortal } from "react-dom";
import { Button } from "./Button";
import { Dialog } from "./Dialog";
import { Icon } from "./Icon";

const VimEditor = lazy(() => import("./VimEditor"));

export function Advanced({ text, change, disabled }: {
  text: string;
  change: (value: string) => void;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const close = () => setOpen(false);
  return (
    <>
      <Button size="sm" disabled={disabled} aria-haspopup="dialog" aria-label="Open Vim editor" title="Open Vim editor" onClick={() => setOpen(true)}>
        <Icon name="terminal" />
        Vim
      </Button>
      {open && createPortal(
        <Dialog title="Edit draft" onClose={close}>
          <div onKeyDown={(e) => {
            e.stopPropagation();
            if (e.key === "Escape") e.preventDefault();
          }}>
            <Suspense fallback="Loading editor…">
              <VimEditor initial={text} change={change} close={close} />
            </Suspense>
          </div>
        </Dialog>, document.body,
      )}
    </>
  );
}
