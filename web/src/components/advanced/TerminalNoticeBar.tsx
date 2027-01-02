import { useEffect } from "react";
import { X } from "lucide-react";
import { cn } from "@/lib/utils";
import { alertVariants } from "@/components/ui/alert";
import type { TerminalNotice } from "./terminalCopyPaste";
import { Tip } from '@/components/ui/tip';

const CONFIRMATION_MS = 3000;
const FAILURE_MS = 10_000;

interface TerminalNoticeBarProps {
  notice: TerminalNotice | null;
  /** The connection's own note tells it already. */
  isToldElsewhere: boolean;
  /** New output is held back while text is selected. */
  isOutputWaiting: boolean;
  /** The selection was made by touch and has its own buttons. */
  isTouch: boolean;
  /** Must keep its identity between renders: a new one starts the notice's time again. */
  onDone: () => void;
}

/** Ends a notice after its time. */
function useNoticeTime(notice: TerminalNotice | null, onDone: () => void) {
  useEffect(() => {
    if (!notice || notice.pending) return;
    const timer = window.setTimeout(onDone, notice.failed ? FAILURE_MS : CONFIRMATION_MS);
    return () => window.clearTimeout(timer);
  }, [notice, onDone]);
}

/** The time of a notice that is told elsewhere. */
export function NoticeTimer({ notice, onDone }: Pick<TerminalNoticeBarProps, "notice" | "onDone">) {
  useNoticeTime(notice, onDone);
  return null;
}

/** TerminalNoticeBar tells, over a corner of the terminal, what a copy or a paste did. */
export function TerminalNoticeBar({ notice, isToldElsewhere, isOutputWaiting, isTouch, onDone }: TerminalNoticeBarProps) {
  useNoticeTime(notice, onDone);

  return (
    <div role="status" className="pointer-events-none flex flex-col items-end gap-1 p-2 text-xs">
      {notice && !isToldElsewhere ? (
        <div
          className={cn(
            "flex max-w-full items-center gap-2 text-foreground shadow-lg",
            notice.failed ? cn(alertVariants({ variant: "warning", size: "compact" }), "py-1.5 text-xs text-foreground") : "rounded-lg border border-border bg-card px-3 py-1.5",
          )}
        >
          <span>{notice.text}</span>
          {notice.failed ? (
            <Tip label="Dismiss">
              <button
                type="button"
                aria-label="Dismiss"
                // The terminal keeps the focus, so the next key still goes there.
                onMouseDown={(event) => event.preventDefault()}
                onClick={onDone}
                className="min-tap-44 pointer-events-auto inline-flex items-center justify-center"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </Tip>
          ) : null}
        </div>
      ) : null}
      {isOutputWaiting ? (
        <div className="rounded-md border border-border bg-card px-3 py-1.5 text-muted-foreground shadow-lg">
          New output waits while text is selected.{isTouch ? null : " Press Esc or click to go on."}
        </div>
      ) : null}
    </div>
  );
}
