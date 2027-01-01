import type { ReactNode, TouchEvent } from "react";
import { KNOB_PX, layoutSelection, type HandlePlace, type SelectionEdge, type SelectionShape } from "./selectionLayout";
import type { FingerPoint, TouchSelection } from "./terminalTouchSelection";

interface TerminalSelectionOverlayProps {
  shape: SelectionShape;
  selection: Pick<TouchSelection, "grab" | "dragTo" | "release" | "selectAll">;
  onCopy: () => void;
  onCancel: () => void;
  /** Where Select all is to take more than the screen. */
  onSelectAll?: () => void;
}

/** TerminalSelectionOverlay lies over the terminal and holds what changes and copies a selection
 *  made by touch. It takes no room, since that would resize the agent. */
export function TerminalSelectionOverlay({ shape, selection, onCopy, onCancel, onSelectAll }: TerminalSelectionOverlayProps) {
  // The word is still under the finger.
  if (shape.moving === "finger") return null;
  const { start, end, bar } = layoutSelection(shape);
  return (
    <div className="pointer-events-none absolute inset-0 z-20 select-none [-webkit-touch-callout:none]">
      <Handle edge="start" place={start} selection={selection} />
      <Handle edge="end" place={end} selection={selection} />
      {shape.moving ? null : (
        <div
          role="toolbar"
          aria-label="Selected text"
          style={bar}
          className="pointer-events-auto absolute flex overflow-hidden rounded-md border border-border bg-card text-sm font-medium text-foreground shadow-lg"
          // The focus stays where it is, and with it the keyboard: open or closed.
          onMouseDown={(event) => event.preventDefault()}
        >
          <BarButton className="w-[60px]" onClick={onCopy}>
            Copy
          </BarButton>
          <BarButton className="w-[84px] border-x border-border" onClick={onSelectAll ?? selection.selectAll}>
            Select all
          </BarButton>
          <BarButton className="w-[68px]" onClick={onCancel}>
            Cancel
          </BarButton>
        </div>
      )}
    </div>
  );
}

function BarButton({ className, onClick, children }: { className: string; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" className={`h-full shrink-0 active:bg-accent ${className}`} onClick={onClick}>
      {children}
    </button>
  );
}

interface HandleProps {
  edge: SelectionEdge;
  place: HandlePlace;
  selection: TerminalSelectionOverlayProps["selection"];
}

/** A touch goes on at the element where it began, so the handle follows the finger anywhere. */
function Handle({ edge, place: { knob, ...box }, selection }: HandleProps) {
  const withFinger = (act: (at: FingerPoint) => void) => (event: TouchEvent) => {
    act(event.targetTouches[0]);
  };
  return (
    <div
      aria-hidden
      data-selection-handle={edge}
      style={box}
      className="pointer-events-auto absolute touch-none"
      onTouchStart={withFinger((at) => selection.grab(edge, at))}
      onTouchMove={withFinger(selection.dragTo)}
      onTouchEnd={selection.release}
      onTouchCancel={selection.release}
      onMouseDown={(event) => event.preventDefault()}
    >
      <span
        className="absolute -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-background bg-primary shadow"
        style={{ left: knob.x, top: knob.y, width: KNOB_PX, height: KNOB_PX }}
      />
    </div>
  );
}
