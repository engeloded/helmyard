import { Button } from "@/components/ui/button";
import { alertVariants } from "@/components/ui/alert";
import { cn } from "@/lib/utils";
import type { TerminalLinkState } from "./terminalLink";

interface ConnectionBannerProps {
  state: TerminalLinkState;
  /** The user just typed something that was not sent. */
  isInputRefused: boolean;
  onReconnect: () => void;
}

/** ConnectionBanner tells, over a corner of the terminal, that its screen is not live. */
export function ConnectionBanner({ state, isInputRefused, onReconnect }: ConnectionBannerProps) {
  if (state.phase === "connected") return null;
  const isStopped = state.phase === "stopped";
  const text = isStopped ? state.text : state.phase === "reconnecting" ? "Reconnecting…" : "Connecting…";
  return (
    <div role="status" className="flex justify-end p-2 pb-0 text-xs">
      <div
        className={cn(
          "flex max-w-full items-center gap-2 shadow-lg",
          isStopped || isInputRefused
            ? cn(alertVariants({ variant: "warning", size: "compact" }), "py-1.5 text-xs text-foreground")
            : "rounded-lg border border-border bg-card px-3 py-1.5 text-muted-foreground",
        )}
      >
        <span>
          {text}
          {isInputRefused ? " Your input was not sent." : null}
        </span>
        {isStopped ? (
          <Button type="button" size="sm" variant="outline" className="min-tap-44 pointer-events-auto shrink-0" onClick={onReconnect}>
            Reconnect
          </Button>
        ) : null}
      </div>
    </div>
  );
}
