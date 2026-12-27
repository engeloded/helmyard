import { useEffect, useRef, useState } from "react";
import { Copy } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { writeClipboardText } from "@/lib/clipboard";
import type { TerminalText } from "@/api/types";
import { COPY_REFUSED, type TerminalNotice } from "./terminalCopyPaste";
import { describeLines } from "./terminalText";

interface TerminalTextSheetProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  loadText: () => Promise<TerminalText>;
  onCopied: (notice: TerminalNotice) => void;
  /** Takes the focus after closing. Without it, the button that opened the sheet has it again. */
  onFocusTerminal?: () => void;
}

/** TerminalTextSheet shows the terminal's text as ordinary text, which a finger can select
 *  and which reaches further back than the screen. */
export function TerminalTextSheet({ open, onOpenChange, loadText, onCopied, onFocusTerminal }: TerminalTextSheetProps) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side="bottom"
        className="flex h-[85dvh] flex-col p-4 pb-safe"
        onCloseAutoFocus={(event) => {
          if (!onFocusTerminal) return;
          event.preventDefault();
          onFocusTerminal();
        }}
      >
        <TextToCopy
          loadText={loadText}
          onCopied={(notice) => {
            onCopied(notice);
            onOpenChange(false);
          }}
        />
      </SheetContent>
    </Sheet>
  );
}

/** The part of the element's text that is selected, or none. */
function selectionIn(element: HTMLElement | null): string {
  const selection = document.getSelection();
  if (!element || !selection?.rangeCount) return "";
  const range = selection.getRangeAt(0).cloneRange();
  if (!range.intersectsNode(element)) return "";
  // A finger easily drags the end over the edge of the text.
  if (!element.contains(range.startContainer)) range.setStart(element, 0);
  if (!element.contains(range.endContainer)) range.setEnd(element, element.childNodes.length);
  const text = range.toString();
  return text.trim() && text;
}

function TextToCopy({ loadText, onCopied }: Pick<TerminalTextSheetProps, "loadText" | "onCopied">) {
  const [loaded, setLoaded] = useState<TerminalText | null>(null);
  const text = loaded?.text ?? null;
  const [error, setError] = useState<string | null>(null);
  const textRef = useRef<HTMLPreElement>(null);
  const loadRef = useRef(loadText);

  // Read once for each opening: text that changes would lose the selection.
  useEffect(() => {
    let closed = false;
    loadRef.current().then(
      (terminal) => {
        if (!closed) setLoaded(terminal);
      },
      (cause: unknown) => {
        if (!closed) setError(`Could not read the terminal: ${cause instanceof Error ? cause.message : String(cause)}`);
      },
    );
    return () => {
      closed = true;
    };
  }, []);

  // The newest text is at the end.
  useEffect(() => {
    if (textRef.current) textRef.current.scrollTop = textRef.current.scrollHeight;
  }, [text]);

  // The dialog cancels all touch moves that do not scroll, so that the page behind stays still. That
  // also stops the finger that extends a selection. The text needs no such lock: its own scrolling
  // does not go on to the page.
  useEffect(() => {
    const element = textRef.current;
    const keepFromDialog = (event: TouchEvent) => event.stopPropagation();
    element?.addEventListener("touchmove", keepFromDialog, { passive: true });
    return () => element?.removeEventListener("touchmove", keepFromDialog);
  }, []);

  const [selected, setSelected] = useState("");
  const copyButtonRef = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    let isKept = false;
    const readSelection = () => {
      if (!isKept) setSelected(selectionIn(textRef.current));
    };
    // A phone ends the selection at the touch, before the button's click comes.
    const handlePress = (event: PointerEvent) => {
      isKept = event.target instanceof Node && Boolean(copyButtonRef.current?.contains(event.target));
    };
    document.addEventListener("selectionchange", readSelection);
    document.addEventListener("pointerdown", handlePress, true);
    return () => {
      document.removeEventListener("selectionchange", readSelection);
      document.removeEventListener("pointerdown", handlePress, true);
    };
  }, []);

  const copy = async (chosen: string) => {
    if (await writeClipboardText(chosen)) onCopied({ text: `Copied ${describeLines(chosen)}` });
    else setError(COPY_REFUSED.text);
  };

  return (
    <>
      <SheetHeader className="text-left">
        <SheetTitle>Terminal text</SheetTitle>
        <SheetDescription>
          {loaded?.screen_only && "Only the current screen is available, because this program runs full screen. "}
          Select what you need and copy it, or copy all.
        </SheetDescription>
      </SheetHeader>
      {error ? (
        <p role="alert" className="text-sm text-destructive-text">
          {error}
        </p>
      ) : null}
      <pre
        ref={textRef}
        tabIndex={0}
        aria-label="Terminal text"
        aria-busy={text === null && error === null}
        className="min-h-0 flex-1 select-text overflow-auto overscroll-contain whitespace-pre-wrap break-words rounded-md border border-border bg-muted p-3 font-mono text-xs text-foreground"
      >
        {text ?? (error ? "" : "Loading…")}
      </pre>
      <div className="flex gap-2">
        <Button ref={copyButtonRef} type="button" className="h-11 flex-1 px-2" disabled={!selected} onClick={() => void copy(selected)}>
          Copy selection
        </Button>
        <Button type="button" variant="outline" className="h-11 flex-1 px-2" disabled={!text} onClick={() => text && void copy(text)}>
          <Copy className="mr-2 h-4 w-4" />
          Copy all
        </Button>
      </div>
    </>
  );
}
