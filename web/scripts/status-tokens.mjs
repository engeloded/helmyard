// What the status colours owe: the text that lies on their soft surfaces and the edges that stand alone.
// contrast-floor-lint.mjs holds every palette and mode to them.

export const STATUS_PAIRS = [
  { name: "telemetry on telemetry-soft (running badge)", fg: "--telemetry", bg: "--telemetry-soft", floor: 4.5 },
  { name: "success on card (added lines, connected)", fg: "--success", bg: "--card", floor: 4.5 },
  { name: "foreground on success-soft (added line)", fg: "--foreground", bg: "--success-soft", floor: 4.5 },
  { name: "muted-foreground on success-soft", fg: "--muted-foreground", bg: "--success-soft", floor: 4.5 },
  { name: "foreground on warning-soft (callout body)", fg: "--foreground", bg: "--warning-soft", floor: 4.5 },
  { name: "muted-foreground on warning-soft (callout aside)", fg: "--muted-foreground", bg: "--warning-soft", floor: 4.5 },
  { name: "warning-border on card (edge of an amber control)", fg: "--warning-border", bg: "--card", floor: 3.0 },
  { name: "warning-border on background", fg: "--warning-border", bg: "--background", floor: 3.0 },
  { name: "destructive-text on destructive-soft (error banner)", fg: "--destructive-text", bg: "--destructive-soft", floor: 4.5 },
  { name: "foreground on destructive-soft (error banner body)", fg: "--foreground", bg: "--destructive-soft", floor: 4.5 },
  { name: "muted-foreground on destructive-soft", fg: "--muted-foreground", bg: "--destructive-soft", floor: 4.5 },
];
