// The font a terminal draws with, and when it is there.

export const FALLBACK_FONT_FAMILY = "monospace";
export const FONT_FAMILY = `'JetBrains Mono', ${FALLBACK_FONT_FAMILY}`;

/** Whether the web font is on its way. WebKit's check() says true of a font that another part of the
 *  page asked for a moment ago, and its cells would then be measured with the fallback. */
export function isFontArriving(): boolean {
  return [...document.fonts].some((face) => /JetBrains Mono/.test(face.family) && (face.status === "loading" || face.status === "error"));
}

/** The font family to draw with once the web font has loaded, or the fallback without it.
 *  xterm measures its cells when the family changes, not when the font arrives. */
export async function loadTerminalFont(font: string): Promise<string> {
  try {
    await document.fonts.load(font);
    return FONT_FAMILY;
  } catch (error) {
    console.debug("Terminal font failed to load; continuing with the fallback.", error);
    return FALLBACK_FONT_FAMILY;
  }
}
