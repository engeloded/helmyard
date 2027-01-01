// The own view follows the page: its colours are those of the page's palette, by day and by night.

import { currentPalette } from "../../../lib/palette.ts";
import { searchColours, searchingLook, terminalLook } from "../terminalTheme.ts";

const isDay = () => document.documentElement.classList.contains("light");

export function ownLook(isSearching = false) {
  return (isSearching ? searchingLook : terminalLook)(isDay(), currentPalette());
}

export function ownSearchColours() {
  return searchColours(isDay(), currentPalette());
}

/** Calls `paint` when the page takes another mode or palette. */
export function onLookChange(paint: () => void): () => void {
  const observer = new MutationObserver(paint);
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ["class", "data-palette"] });
  return () => observer.disconnect();
}
