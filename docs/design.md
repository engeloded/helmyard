# Design

Read this before you change anything that is seen. CI checks the rules marked **(checked)**.

SessionBay is a quiet bay. Sessions are boats, the lighthouse lights up when one needs you, and the seasons change the
water. The scene gives the mood. Everything in front of it is calm, readable and plain.

## Five rules

1. **Colour says something.** Pick a colour by its meaning in the table below, never by its look.
2. **Use the shared component** for a badge, a banner, a dot, a button, a menu or a dialog. If it lacks something, extend
   it there.
3. **Every theme, day and night.** Nothing is done before it was seen in a light and a dark theme, on desktop and phone.
4. **Colour is never alone.** A state also has a word, an icon or a shape of its own.
5. **Still.** Nothing moves by itself, and nothing pulses **(checked)**. Motion only answers what the user does, and respects
   reduced motion. The one exception is a small spinner while something is really being waited for.

## What colours mean

| Meaning | Token | Used for | Not for |
|---|---|---|---|
| Needs you | `signal` (the light), `warning-*` (words, surfaces) | A question, an approval, a real warning | Decoration, "new", "beta", counts |
| Finished, not seen yet | `news-*` | A turn that ended while the user was away, or one that they marked unread | Any other news |
| The agent is working | `telemetry-*`, `glow` for the dot | Running, calm notes of the agent | Success |
| Good outcome | `success-*` | Connected, passed, merged, done, added lines | Running |
| Error, or it destroys something | `destructive-*` | Failures, Delete, removed lines | A warning that can wait |
| The user's choice | `primary` | The one main button, selected, focus, links | States of a session |
| Everything else | `foreground`, `muted-foreground`, `card`, `muted`, `border` | Text and surfaces | |

The tokens are in `web/src/index.css`. Each theme has its own shades, but amber (`signal`, `warning`) and orchid (`news-*`)
are the same in all of them. So in a component never write a hex value or a Tailwind colour such as `green-500`
**(checked)**, and no opacity of a strong colour as a banner's background **(checked)**: use the `-soft` token.

`signal`, `glow` and a plain `destructive` are fills, not text. For words take `warning-foreground`, `telemetry`, `success`,
`news-text` and `destructive-text`. Words have a contrast of at least 4.5:1 in every theme **(checked)**.

## States of a session

One state has one look everywhere: sidebar, header, tabs, Overview, History. `StateDot` draws the dot and `Badge` the word.

| State | Badge | Dot |
|---|---|---|
| Needs you | `warning` | Amber diamond |
| Running | `running` | Filled circle |
| Finished, not seen or marked unread | `news` | Orchid square |
| Idle, open | `muted` | Ring |
| Paused, starting, stopping | `muted` | Half ring |
| Ended | `muted` | Short line |
| Not known (its server does not answer) | `muted` | Dashed ring |

A new state gets a shape of its own. The choice stands in one place in the code, `LOOKS` in `web/src/lib/sessionState.ts`,
not in each page **(checked)**.

## Components

- **Badge**: one short word about a state. Not a button, and no more than two in a row.
- **Alert**: every banner and callout. In a status colour it is never made by hand **(checked)**; a card that waits for the
  user and a row of a diff are not banners. Say what happened, then what to do. At most one button that stands out.
- **Toast**: the result of what the user just did. What needs a decision is an Alert or a dialog, not a toast.
- **Button**: one `primary` in a view. Its words say what happens: "Delete session", not "OK".
- **Loading**: plain words in `muted-foreground`, or a small spinner. No skeleton or text that pulses.
- **Counts** are plain `muted` numbers. Only a count of what needs the user is amber.
- **Empty states**: one line that says what will be here, and one thing to do. A full page may show `BayShore` behind it.
- **Groups and lists**: a group heading is small `muted-foreground` text. Groups are told apart by room and a heading, not by
  colours of their own. A colour that the user picks for a group is a small mark, never the row's background.
- **Work items** (tickets, issues, pull requests): status columns use the meanings above. "In progress" is not amber, unless
  it waits for the user. Priority is an icon or a word. Colours that come from another service, like labels, stay a small dot.

## Type, room and edges

- Young Serif (`font-display`) is for the title of a page, the greeting, the clock and the name. Never for buttons, rows,
  numbers in tables or text to read.
- All other text is Geist (`font-sans`, and the default). Code, paths and commands are JetBrains Mono (`font-mono`). There is
  no fourth face **(checked)**; only the terminal has the one that the user chose.
- Digits of one number have one height and stand on one line. Young Serif needs `lnum` for that, which `font-display` sets.
  A number that changes in place has `tabular-nums`.
- Words side by side in one line stand on one baseline, also when their face or size differs: `items-baseline`, with an icon
  inside the text and not before it. A badge, a button or a row with a fixed height is centred instead.
- Sizes, and no others **(checked**, but not which of them fits). Two sizes side by side differ enough to be seen as two:
  - `text-sm` (14 px) for the app: names, buttons, rows, errors, and what the user has to act on.
  - `text-xs` (12 px) for side notes: times, counts, badges, the heading of a group, a description below a name. Also
    for the words of a small button (`size="sm"`) inside a card or a row, and the Chat/Terminal switch in a phone's narrow bar.
  - `text-base` (16 px) for reading, titles of cards, and fields on a phone (`text-base md:text-sm`): iOS zooms into a smaller one.
  - `text-lg` and larger steps for headings. The titles in Young Serif have their own sizes.
  - 13 px only for code (`font-mono text-[13px]`), because JetBrains Mono looks larger than Geist at the same size.
- Sentence case. No capitals-only labels, and no small label above a heading.
- Corners: `rounded-md` for controls, `rounded-lg` for banners, `rounded-xl` or `2xl` for cards and dialogs, `rounded-full` for
  badges and dots.
- An edge or a tint separates things. Shadows are only for what floats: menus, dialogs, toasts.
- What is tapped on a phone is at least 44 px high.

## The scene

- In full on the Overview and the login. Quiet behind other pages. Small beside the sidebar's menu and around the message box.
- Never behind a conversation, a terminal, the Browser, the editor, a question or an approval. One exception: a terminal
  that is connecting and still empty, or a session that has ended with nothing to show, has the quiet shore at its foot.
  It is gone with the first output, is never behind text, and changes no size.
- It takes only room that is empty. It never moves a control, adds a scroll bar or makes a list shorter.
- Words on it stand on a surface or in a place that the scene leaves free.
- On a work page it stands back: it is the sky of the title and is gone below it, so that nothing is drawn behind what is
  read.
- Paper and Graphite have no scene, and nothing may depend on it.
- It carries two facts: boats are open sessions, and the lamp is lit while something needs the user. Add no third.

## Themes

Bay is the default. Fern is spring, Lagoon summer, Lichen autumn, Iris winter. Paper and Graphite are plain.
"Follow the seasons" picks one of the four. Names in the configuration never change.

A new theme needs its own status tokens (`telemetry`, `success`, `destructive`, and the `warning` surfaces) for light and
dark **(checked)**, an entry in `lib/palette.ts`, its scene or
none, the editor's colours (`npm run editor-theme`, **checked**) and its terminal
colours (`npm run term-theme`, **checked**).

## Before the pull request

- [ ] Each colour was chosen by its meaning
- [ ] Shared components, no status box made by hand
- [ ] Seen in Iris light and Bay dark at least, at desktop and phone size
- [ ] Empty, loading, error and very long content look right
- [ ] Words and numbers in one line stand on one baseline, in the right face
- [ ] Works with the keyboard, and the focus is seen
- [ ] `npm run design-system:contrast`, `npm run design-system:offtoken` and the tests pass
