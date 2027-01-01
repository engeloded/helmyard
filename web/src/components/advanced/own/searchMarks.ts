import type { SearchAddon } from "@xterm/addon-search";
import type { Terminal } from "@xterm/xterm";

/**
 * Takes all marks of a search away. xterm keeps a mark whose line was deleted: it takes its
 * place out of its list only after the line's marker has forgotten it (seen in 6.0), so a tick
 * stays at the top of the scrollbar. The search's marks are the only decorations of the own
 * view, so all of them go. Without xterm's inner service, only the addon's own go.
 */
export function clearSearchMarks(term: Terminal, addon: SearchAddon): void {
  addon.clearDecorations();
  const service = (term as unknown as { _core?: { _decorationService?: { reset?: () => void } } })._core?._decorationService;
  if (!service?.reset) return;
  service.reset();
  // Draws the scrollbar anew.
  term.options.theme = { ...term.options.theme };
}
