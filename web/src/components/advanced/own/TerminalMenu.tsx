import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";

export interface MenuPoint {
  x: number;
  y: number;
}

interface TerminalMenuProps {
  at: MenuPoint | null;
  hasSelection: boolean;
  onClose: () => void;
  onClosed: () => void;
  onCopy: () => void;
  onPaste: () => void;
  onSelectAll: () => void;
}

/** What a right click in the terminal offers. It does nothing by itself. */
export function TerminalMenu({ at, hasSelection, onClose, onClosed, onCopy, onPaste, onSelectAll }: TerminalMenuProps) {
  return (
    <DropdownMenu open={at !== null} onOpenChange={(open) => !open && onClose()}>
      {/* A point where the click was, for the menu to stand at. */}
      <DropdownMenuTrigger aria-hidden tabIndex={-1} className="pointer-events-none fixed h-0 w-0" style={{ left: at?.x ?? 0, top: at?.y ?? 0 }} />
      {/* The focus goes back to the terminal once the menu has let go of it, which it does at once:
          while it fades out, keys typed for the terminal would be lost. */}
      <DropdownMenuContent className="data-[state=closed]:!animate-none" align="start" sideOffset={2} onCloseAutoFocus={(event) => (event.preventDefault(), onClosed())}>
        <DropdownMenuItem disabled={!hasSelection} onSelect={onCopy}>
          Copy
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={onPaste}>Paste</DropdownMenuItem>
        <DropdownMenuItem onSelect={onSelectAll}>Select all</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
