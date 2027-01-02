import { msSinceUse, PAGE_ID } from "@/lib/pageUse";

/** The bridge address for a viewer of this grid: the attach starts at the viewer's own size. The
 *  time since the last use tells the daemon whether another viewer has a better claim to the
 *  window, as when this page connects again while nobody looks at it. */
export function addressFor(connectUrl: string, cols: number, rows: number): string {
  const url = new URL(connectUrl);
  url.searchParams.set("cols", String(cols));
  url.searchParams.set("rows", String(rows));
  url.searchParams.set("viewer", PAGE_ID);
  url.searchParams.set("idle_ms", String(msSinceUse()));
  return url.toString();
}
