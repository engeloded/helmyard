export type SelectionEdge = "start" | "end";

interface EdgePlace {
  x: number;
  top: number;
  bottom: number;
}

/** Where the selected text is, in pixels from the corner of the terminal. */
export interface SelectionShape {
  start: EdgePlace;
  end: EdgePlace;
  /** The terminal's own size. */
  width: number;
  height: number;
  /** What a finger moves now: the text under it, or a handle. */
  moving: "finger" | "handle" | null;
}

interface Box {
  left: number;
  top: number;
  width: number;
  height: number;
}

export interface HandlePlace extends Box {
  /** The knob's middle, from the corner of the handle: beside the text that it moves. */
  knob: { x: number; y: number };
}

/** The least size that a finger hits. */
export const TOUCH_PX = 44;
/** The bar fits between the two handles on the narrowest phone. */
export const BAR = { width: 214, height: 46 };
export const KNOB_PX = 16;
const GAP_PX = 6;

const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(max, value));

const overlap = (a: Box, b: Box) =>
  a.left < b.left + b.width && b.left < a.left + a.width && a.top < b.top + b.height && b.top < a.top + a.height;

type Side = "above" | "below";

const topOf = (place: EdgePlace, side: Side, height: number) =>
  clamp(side === "above" ? place.top - TOUCH_PX : place.bottom, 0, Math.max(height - TOUCH_PX, 0));

function placeHandle(place: EdgePlace, side: Side, left: number, top: number): HandlePlace {
  const radius = KNOB_PX / 2;
  return {
    left,
    top,
    width: TOUCH_PX,
    height: TOUCH_PX,
    knob: {
      x: clamp(place.x - left, radius, TOUCH_PX - radius),
      y: clamp((side === "above" ? place.top - radius : place.bottom + radius) - top, radius, TOUCH_PX - radius),
    },
  };
}

type Handles = Record<SelectionEdge, HandlePlace>;

/** Ways to place the handles, the best first. The first handle stands above its text and the last
 *  one below, so that they never meet and the finger covers neither. At the terminal's edge a
 *  handle changes sides. Where they then meet, or leave no room for the bar, they stand level. */
function handlePlaces({ start, end, width, height }: SelectionShape): Handles[] {
  const startSide = start.top >= TOUCH_PX ? "above" : "below";
  const endSide = end.bottom + TOUCH_PX <= height ? "below" : "above";
  const startTop = topOf(start, startSide, height);
  const endTop = topOf(end, endSide, height);
  const startLeft = clamp(start.x - TOUCH_PX, 0, width - TOUCH_PX);
  const endLeft = clamp(end.x, 0, width - TOUCH_PX);
  const at = (lefts: [number, number], tops: [number, number]): Handles => ({
    start: placeHandle(start, startSide, lefts[0], tops[0]),
    end: placeHandle(end, endSide, lefts[1], tops[1]),
  });
  const middle = clamp((start.x + end.x) / 2 - TOUCH_PX, 0, width - 2 * TOUCH_PX);
  const levelLefts: [number, number] = Math.abs(startLeft - endLeft) >= TOUCH_PX ? [startLeft, endLeft] : [middle, middle + TOUCH_PX];
  const apart = at([startLeft, endLeft], [startTop, endTop]);
  const level = [startTop, endTop, 0, Math.max(height - TOUCH_PX, 0)].map((top) => at(levelLefts, [top, top]));
  return overlap(apart.start, apart.end) ? level : [apart, ...level];
}

/** Beside the selected text where there is room, else over it, but never over a handle. */
function placeBar({ start, end, width, height }: SelectionShape, handles: Box[]): Box | undefined {
  const lowest = Math.max(height - BAR.height, 0);
  const rightmost = Math.max(width - BAR.width, 0);
  const above = Math.min(start.top, ...handles.map(({ top }) => top)) - GAP_PX - BAR.height;
  const below = Math.max(end.bottom, ...handles.map((box) => box.top + box.height)) + GAP_PX;
  const tops = [above, start.top - GAP_PX - BAR.height, below, end.bottom + GAP_PX, lowest / 2, 0, lowest].filter((top) => top >= 0 && top <= lowest);
  const lefts = [clamp((start.x + end.x - BAR.width) / 2, 0, rightmost), rightmost / 2, 0, rightmost];
  const places = tops.flatMap((top) => lefts.map((left) => ({ ...BAR, left, top })));
  return places.find((place) => !handles.some((handle) => overlap(place, handle)));
}

export function layoutSelection(shape: SelectionShape): Handles & { bar: Box } {
  const choices = handlePlaces(shape);
  for (const handles of choices) {
    const bar = placeBar(shape, [handles.start, handles.end]);
    if (bar) return { ...handles, bar };
  }
  // A terminal of a few rows has no room for all: the bar counts more than the handles.
  return { ...choices[0], bar: { ...BAR, left: Math.max(shape.width - BAR.width, 0) / 2, top: 0 } };
}
