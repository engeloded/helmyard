import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";

interface TerminalPasteSheetProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onPaste: (text: string) => void;
}

/** TerminalPasteSheet takes a paste by hand, for a touch screen whose browser does not let the
 *  page read the clipboard. Its field keeps line breaks, which the command line cannot. */
export function TerminalPasteSheet({ open, onOpenChange, onPaste }: TerminalPasteSheetProps) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="top" className="flex flex-col p-4 pt-[max(1rem,env(safe-area-inset-top))]">
        <SheetHeader className="text-left">
          <SheetTitle>Paste into the terminal</SheetTitle>
          <SheetDescription>The browser did not let this page read the clipboard. Hold a finger on the field and choose Paste.</SheetDescription>
        </SheetHeader>
        <PasteField
          onPaste={(text) => {
            onPaste(text);
            onOpenChange(false);
          }}
        />
      </SheetContent>
    </Sheet>
  );
}

function PasteField({ onPaste }: Pick<TerminalPasteSheetProps, "onPaste">) {
  const [text, setText] = useState("");
  return (
    <>
      <textarea
        aria-label="Text to paste"
        value={text}
        onChange={(event) => setText(event.target.value)}
        rows={5}
        autoCapitalize="off"
        autoComplete="off"
        autoCorrect="off"
        spellCheck={false}
        className="w-full rounded-md border border-input bg-background p-3 font-mono text-base text-foreground outline-none focus:border-ring focus-visible:ring-2 focus-visible:ring-ring"
      />
      <Button type="button" disabled={!text} onClick={() => onPaste(text)}>
        Paste into the terminal
      </Button>
    </>
  );
}
