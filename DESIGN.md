---
name: Goldfin
description: Dark-first neutral tooling for document extraction evaluation.
colors:
  page-bg: "oklch(19.125% 0 none)"
  surface-raised: "oklch(20.904% 0 none)"
  surface-recessed: "oklch(19.125% 0 none)"
  border: "oklch(30.919% 0 none)"
  text-strong: "oklch(96.115% 0 none)"
  text-default: "oklch(81.406% 0 none)"
  text-muted: "oklch(70.900% 0 none)"
  primary-fill: "oklch(96.115% 0 none)"
  primary-on: "oklch(19.125% 0 none)"
  accent-key: "oklch(71.777% 0.14702 260.18)"
  semantic-ok: "oklch(79.410% 0.12336 166.27)"
  semantic-bad: "oklch(74.273% 0.13541 2.56)"
  semantic-warn: "oklch(81.988% 0.12042 77.87)"
  pill-neutral: "oklch(26.448% 0 none)"
typography:
  ui:
    fontFamily: "system-ui, sans-serif"
    fontSize: "13px"
    fontWeight: 600
    lineHeight: 1.5
  page-title:
    fontFamily: "system-ui, sans-serif"
    fontSize: "26px"
    fontWeight: 600
    lineHeight: 1.25
  body:
    fontFamily: "system-ui, sans-serif"
    fontSize: "13px"
    fontWeight: 400
    lineHeight: 1.5
  mono:
    fontFamily: "'IBM Plex Mono', monospace"
    fontSize: "11px"
    fontWeight: 400
    lineHeight: 1.5
rounded:
  button: "10px"
  container: "10px"
  pill: "999px"
spacing:
  xs: "4px"
  sm: "8px"
  md: "16px"
  lg: "24px"
  shell-gap: "32px"
components:
  button-neutral:
    backgroundColor: "{colors.page-bg}"
    textColor: "{colors.text-strong}"
    rounded: "{rounded.button}"
    padding: "0 11px"
    height: "30px"
  button-neutral-hover:
    backgroundColor: "{colors.surface-recessed}"
  button-primary:
    backgroundColor: "{colors.primary-fill}"
    textColor: "{colors.primary-on}"
    rounded: "{rounded.button}"
    padding: "0 11px"
    height: "30px"
  button-danger:
    backgroundColor: "{colors.semantic-bad}"
    textColor: "{colors.primary-on}"
    rounded: "{rounded.button}"
    padding: "0 11px"
    height: "30px"
  chip:
    backgroundColor: "{colors.pill-neutral}"
    textColor: "{colors.text-strong}"
    rounded: "{rounded.pill}"
    padding: "0 11px"
    height: "28px"
---

<!-- Impeccable document pass: YAML frontmatter is normative for tools; the handoff contract below remains binding for humans and agents. Re-run `/impeccable document` after large visual changes. -->

# Goldfin Design System

Version: 1.0, source handoff, 2026-10-04.

## Authority and scope

This is the design contract for Goldfin's reusable web components. It records the approved component design implemented in `Goldfin_Components/src/`, not a new visual direction.

Goldfin evaluates document extraction. Product terminology follows the main repository's `GLOSSARY.md`; this document governs presentation and interaction, not domain behavior.

| Responsibility | Authoritative location |
| --- | --- |
| Design decisions and usage rules | This root `DESIGN.md` |
| Implemented theme tokens and component styles | `Goldfin_Components/src/goldfin.css` |
| Reusable component behavior and API | `Goldfin_Components/src/lib/` and `src/lib/index.js` |
| Showcase compositions and sample state | `Goldfin_Components/src/examples/` and `src/App.svelte` |
| Setup and API examples | `Goldfin_Components/README.md` |
| Pure helper regression tests | `Goldfin_Components/tests/` |

Use this document and the implementation together. A design change updates both in the same reviewed change. Markdown does not drive CSS, and CSS does not regenerate Markdown. Imported component instances share their implementation; copied instances do not synchronize.

The original `goldfin-ds/components.html` is a historical reference snapshot, not a second active implementation. Older Inter/white/blue guidance and the source README's historical statement that the original HTML is the authority are superseded by this contract. Preserve the current Svelte appearance when resolving those conflicts.

## Visual character

The dark reference uses a #141414 canvas, #181818 panels and #1F1F1F floating surfaces. Keep headings and status together at the leading edge, secondary metadata below, and actions at the trailing edge. Use thin tonal dividers within panels. Reserve saturated marks for data and status, with text or symbols alongside. Use 10px panel and control corners, and capsule status badges. Use the monospace role for code and precise values.

Compact, dark-first, neutral tooling. Hierarchy comes from type, alignment, space and subdued surfaces. Primary actions and boolean controls use opposing light/dark tones. Semantic color communicates meaning in conjunction with text or an icon.

Keep the user-approved oval slider grip, compact tables, divided dialog footers and animated mosaic headers. No avatars in the supplied table or timeline designs. Do not introduce new gradients, glass treatments, decorative cards or unregistered colors. The Workflow Probe running state (orbit border, moving color and four signal bars), existing sea and mosaic effects, the Node Graph folder card on `/graphs` (its folder-colour gradients, blurred front flap and glare), and the Prompt library cards on `/prompts` (the same gradients with text and sparkles artwork) are approved exceptions with defined component scope.

## Main app shell

The desktop shell has a persistent left sidebar and a header above the content. The sidebar starts expanded at **258px** (`--w-sidebar-open`) and collapses to a **64px** icon rail (`--w-sidebar-closed`); it remains a navigation landmark in both states. The brand row is **56px** high (`--h-brand`). The brand uses the Goldfin mark and wordmark; collapse hides the wordmark and retains the mark.

**Navigation (shipped):** Home comes first. Build groups Workflows and Node Graphs. Context contains Prompts and Playground. Evaluations contains Test Data and Tests & Evals. All groups start open. The **Integrations** disclosure follows them with the supplied linked-square SVG and a chevron. It reveals the indented **Connectors** link at `/connectors/` and opens when that route is active. On the collapsed rail its icon opens the sidebar and reveals the child link. Use `aria-expanded` and `aria-controls` to expose the disclosure state. Hidden children leave the tab order. The icon inherits `currentColor` for both themes. A rail-collapse control straddles the sidebar edge on desktop (`aria-expanded` reflects open vs collapsed). Below **768px** the same nav is a full-width drawer opened from the top bar, with a scrim and focus moved into the drawer when open. The in-rail control closes the drawer on touch widths.

**Sidebar foot:** a profile disclosure (picture or initials and name, saved in this browser through Settings) opens an in-sidebar menu — theme swap (sun/moon icon) and Settings — without a modal focus trap. Expanded state is ordinary `aria-expanded` disclosure semantics.

Connectors, Node Graphs, Prompts and Test Data share a centered 900px column with their create actions beside the heading when space allows. On Connectors, search, sort, and kind filters sit above the card grid and wrap at narrow widths. The results count reflects the visible cards. A centered empty panel distinguishes an empty Connector list from a search with no matches.

The Playground opens with two centered model cards. Each card is one button with a prominent **OCR** or **LLM** label centered below the illustration. Both cards use transparent isometric artwork. The OCR card depicts document conversion, and the LLM card depicts a prompt and response. The OCR screen takes a Document and shows extracted text. The LLM screen takes editable input text and an optional Prompt. **Use in LLM** copies OCR text into that input for the current visit. The Playground configuration, Workflow Probe and Node settings panels resize by dragging the divider or using arrow keys. Each collapses to a 20px rail with a centered handle. The expand control stays inside the rail, and the hidden panel controls leave the tab order. At narrow widths, the configuration and workspace stack.

**Top bar:** on narrow viewports, the drawer opener; on all widths, the shared theme control (`ThemeToggle`) at the end. Desktop rail collapse is not duplicated in the top bar.

## Themes and colors

Every colour token is declared once on `:root` and holds **both** themes in a single `light-dark()` value. There is no second override block. `color-scheme` starts at `dark` because dark is the default; `body[data-theme="light"]` and `body[data-theme="dark"]` only select a `color-scheme`, they do not redeclare tokens. Keep setting the theme on the document body so portaled dialogs and menus inherit it — `color-scheme` inherits, so this still works. A theme on an inner component wrapper is insufficient.

Colours are written in `oklch()`. A true gray has zero chroma and takes `none` as its hue, which stops a later `color-mix()` dragging it toward red. Derive a tint, hover or transparent variant with `color-mix(in oklch, …)`, never with a second hand-written colour.

Use semantic CSS variables in components. The following values record the current implementation.

### Core tokens

| Token | Role | Dark | Light |
| --- | --- | --- | --- |
| `--ubg` | Page | `oklch(19.125% 0 none)` | `oklch(98.81% 0 none)` |
| `--usurf` | Raised surface | `oklch(20.904% 0 none)` | `oklch(97.865% 0.0017 247.84)` |
| `--uwell` | Recessed surface | `oklch(19.125% 0 none)` | `oklch(98.837% 0.0013 286.38)` |
| `--uline` | Divider/border | `oklch(30.919% 0 none)` | `oklch(92.455% 0.0058 264.53)` |
| `--ufg` | Strong text | `oklch(96.115% 0 none)` | `oklch(17.727% 0.0089 264.32)` |
| `--ufg2` | General text | `oklch(81.406% 0 none)` | `oklch(39.165% 0.0193 257.26)` |
| `--ufg3` | Muted text | `oklch(70.900% 0 none)` | `oklch(52.526% 0.0179 257.24)` |
| `--uprim` | Primary/control fill | `oklch(96.115% 0 none)` | `oklch(18.637% 0.0088 264.34)` |
| `--uprimfg` | Primary/control contrast | `oklch(19.125% 0 none)` | `oklch(100% 0 none)` |
| `--upill` | Neutral pill | `oklch(26.448% 0 none)` | `oklch(95.719% 0.0034 247.86)` |
| `--key` | Accent/key | `oklch(71.777% 0.14702 260.18)` | `oklch(48.82% 0.2172 264.38)` |
| `--ok` | Success | `oklch(79.410% 0.12336 166.27)` | `oklch(50.813% 0.1049 165.61)` |
| `--bad` | Error/destructive | `oklch(74.273% 0.13541 2.56)` | `oklch(53.492% 0.2026 27.61)` |
| `--warn` | Warning | `oklch(81.988% 0.12042 77.87)` | `oklch(52.939% 0.118 63.6)` |

Boolean state is two-tone, not accent blue. Keep `--key` for its existing accent roles. Colors do not authorize invented processing states; application state and visible labels must agree.

### Motion tokens

| Token | Value | Use |
| --- | --- | --- |
| `--ease-out` | `cubic-bezier(.22, 1, .32, 1)` | The house curve. Anything that moves in space. |
| `--ease-in-out` | `cubic-bezier(.77, 0, .175, 1)` | Two-way state changes. |
| `--duration-press` | `150ms` | Press feedback, colour fades. |
| `--duration-ui` | `180ms` | Hover, focus, small state changes. |
| `--duration-menu` | `200ms` | Menus, popovers. |
| `--duration-panel` | `320ms` | Panels, disclosure, collapse. |

Never `ease-in` on UI. Never `transition: all`. A transition that moves or scales something belongs inside `@media (prefers-reduced-motion: no-preference)`; the layout state it animates stays outside, so the component is still correct when motion is refused. There is no global rule that strips motion after the fact.

### Font role tokens

`--font-ui` (system sans), `--font-body` (system sans), `--font-mono` (IBM Plex Mono). Declare the family once in `tokens.css` and reference the role; do not retype a stack in a component.

### Specialist tokens

| Token | Dark | Light |
| --- | --- | --- |
| `--uout` | `oklch(21.789% 0.0197 160.35)` | `oklch(97.248% 0.0099 155.1)` |
| `--uoutline` | `oklch(32.17% 0.0429 158.45)` | `oklch(91.154% 0.0292 156.6)` |
| `--uhl` | `oklch(28.257% 0.0395 257.77)` | `oklch(93.816% 0.0208 261.77)` |
| `--uhead` | `oklch(20.904% 0 none)` | `oklch(100% 0 none)` |
| `--uprompt` | `oklch(18.22% 0 none)` | `oklch(96.995% 0.0029 264.54)` |
| `--upwell` | `oklch(15.907% 0 none)` | `oklch(100% 0 none)` |
| `--uresult` | `oklch(22.645% 0 none)` | `oklch(100% 0 none)` |
| `--urun` | `oklch(23.929% 0 none)` | `oklch(100% 0 none)` |
| `--urunfield` | `oklch(26.862% 0 none)` | `oklch(100% 0 none)` |
| `--urunwell` | `oklch(20.904% 0 none)` | `oklch(97.865% 0.0017 247.84)` |
| `--urunline` | `oklch(34.070% 0 none)` | `oklch(92.455% 0.0058 264.53)` |
| `--umenu` | `oklch(23.929% 0 none)` | `oklch(100% 0 none)` |
| `--str` | `oklch(86.898% 0.0198 252.89)` | `oklch(37.17% 0.0392 257.29)` |
| `--num` | `oklch(83.686% 0.1644 84.43)` | `oklch(52.939% 0.118 63.6)` |
| `--p` | `oklch(64.045% 0.0189 256.32)` | `oklch(55.102% 0.0234 264.36)` |
| `--cnt` | `var(--ufg3)` | Inherited alias |
| `--badbg` | `color-mix(in oklch, var(--bad) 10%, transparent)` | `oklch(95.875% 0.0174 17.46)` |
| `--okbg` | `color-mix(in oklch, var(--ok) 10%, transparent)` | `oklch(95.634% 0.0192 167.93)` |
| `--runchip` | `oklch(57.504% 0.1637 261.7 / 0.16)` | `oklch(94.721% 0.0207 261.77)` |
| `--runchipfg` | `oklch(77.23% 0.1154 263.77)` | `oklch(48.82% 0.2172 264.38)` |
| `--runtext` | `oklch(95.697% 0.0203 264.47)` | `oklch(18.196% 0.0044 264.46)` |
| `--seawater` | `oklch(20.067% 0.0576 266.48)` | `oklch(95.306% 0.0166 259.42)` |
| `--seawater2` | `oklch(23.833% 0.0798 266.19)` | `oklch(100% 0 none)` |
| `--seawave` | `oklch(38.183% 0.1459 264.62)` | `oklch(80.757% 0.061 257.79)` |
| `--sel` | `oklch(57.504% 0.1637 261.7 / 0.32)` | `color-mix(in oklch, var(--key) 16%, transparent)` |
| `--hover` | `oklch(100% 0 none / 0.05)` | `oklch(0% 0 none / 0.05)` |
| `--scrim` | `oklch(0% 0 none / 0.58)` | `color-mix(in oklch, var(--uprim) 34%, transparent)` |

Keep existing shadow tokens `--runshadow`, `--uheadshadow`, `--urunshadow`, `--upwellshadow` and `--umenushadow` centralized in the same stylesheet. Reuse their current theme-specific definitions; do not scatter replacement shadows through consumers.

## Typography

| Role | Family and fallback | Current sizing |
| --- | --- | --- |
| General UI and page headings | system-ui, sans-serif | Base 13px / 1.5; section titles 15px; page title 26px |
| Explanatory content where specified | system-ui, sans-serif | Follow the existing component rule |
| Code, values and metadata | IBM Plex Mono, monospace | Typically 11–12px; preserve existing per-component rules |
| Tables | Inherited UI family | 14px / 1.5 |

Body and controls share the native system sans. Font roles are not interchangeable. Use the existing weights and tabular numerals for comparable numeric values. Keep numbers and their units together.

The showcase source entry loads IBM Plex Mono 400/500/600 from Google Fonts. CSS fallbacks must remain usable if web fonts fail. An application importing only the component CSS must also supply the fonts. Deployment needing offline fonts must host them deliberately.

Selected segments use a graphite fill and bright text in dark mode. The token budget pairs blue with lavender for completion tokens.

The compact 13px UI, smaller metadata, table padding and component-specific dimensions preserve the approved design; they are exceptions to a generic 16px-body/8px-grid baseline. Do not silently enlarge or normalize them during transfer. Dense metadata is not the recommended style for long reading passages.

This is why the shared reset deliberately omits `input { font-size: max(16px, 1rem) }`, which every other reset adds to stop iOS Safari zooming when a field takes focus. Applying it would resize every control in this design. The trade-off is recorded here on purpose: **on iOS, focusing a Goldfin input will zoom the page, and the user must pinch back out.** If that proves unacceptable, the fix is a deliberate design change to the compact type scale, not a reset rule.

## Spacing, shape and layout

Field labels and descriptions share a 4px gap, with 8px to the control. Stack related choice tiles 8px apart. Let tab groups and read-only label/value pairs wrap inside their available width. Use at least 44px on both axes for touch icon buttons and tab targets. Increased contrast strengthens panel and field boundaries in both themes.

- Default structural rhythm uses 4/8px steps and 12/16/24px grouping. Preserve existing optical exceptions such as 7/11px button geometry.
- Borders are generally 1px. Common containers use 10px corners; standard buttons use 10px. Rounded pills, switch tracks and slider thumbs retain their deliberate capsule shapes.
- Standard buttons are 30px high; neutral chips are 28px. Existing small variants keep their own dimensions.
- Tables retain 6px vertical and 16px horizontal cell padding. The default table is a ruled list. Contained tables use 10px corners. Do not restore the earlier 12px vertical padding.
- Lay content out in normal flex/grid flow. Reserve absolute positioning for intentional overlays, chrome and decorative mosaic layers.
- Keep `@layer od-layout` first in the shared stylesheet. Compose existing `od-row`, `od-field`, `od-fill`, `od-stat`, `od-cell`, `od-tile` and `od-screen` primitives.
- Stacked labels, helpers, values and captions are separate block-level pieces. Data can truncate or clamp only when the full value remains accessible. Authored headings and action labels must fit without truncation.
- Column counts are **intrinsic, not a breakpoint ladder**. Grids use `repeat(auto-fit, minmax(min(100%, N), 1fr))` and components that appear in slots of different widths use a container query. A table collapses to cards when its own container is under 480px, not when the viewport is; a horizontal timeline lays out when its container is over 768px. Keep viewport media queries for things that genuinely belong to the viewport, such as coarse-pointer touch targets.
- Showcase page padding reflows below 768px and the page measure widens at 1440px. Product layouts must also accommodate 375px without page-level horizontal overflow.
- Use full image frames for content-bearing images; preserve intrinsic ratios. Only deliberately decorative media may crop.

## CSS rules

- Write logical properties, never physical: `padding-inline`, `margin-block`, `inset-inline-start`, `border-start-start-radius`. Physical values remain only where no logical form exists, such as horizontal `box-shadow` offsets and the mosaic mask.
- Put every `:hover` rule inside `@media (hover: hover) and (pointer: fine)`. A tap is not a hover, and an unguarded hover sticks after a tap.
- Give every pressable an `:active` state.
- Style focus with `:focus-visible` and `outline`. **Never `outline: none`.** A component that draws its own ring with `box-shadow` keeps the outline and sets `outline-color: transparent`, so forced-colors mode can still repaint it.
- One focus ring for the whole library: `2px solid var(--ufg)` at `3px` offset. It is pinned by e2e; do not change the value.
- Use `overflow: clip` to cut off overflow, and `overflow: hidden` only where `text-overflow: ellipsis` must draw on a browser where `clip` is untested. Keep `auto` on real scroll areas and add `overscroll-behavior: contain` to them.
- Give an icon `flex: none` so it cannot be squeezed by the label beside it. Size travels as the `--icon-size` custom property, so a consumer can retune an icon to its label with a `cap` value without editing markup.
- Space between siblings belongs to the parent, through `gap`. A child carries no block margin for a gap it could have inherited.
- Name only custom properties that exist. A `var(--name)` that nothing declares invalidates its whole declaration, and the property silently drops to its initial value: no gap, no border, no focus ring. Give a `var()` a fallback only where a consumer may leave the property unset (`--od-cols`). `tests/css-variables.test.ts` fails on a fallback-less `var()` that nothing in `src/` or `Goldfin_Components/src/` declares; the `--bits-*` properties bits-ui sets at runtime are exempt.
- Naming utilities beat inline `style` attributes. One-off showcase spacing gets a named class in the stylesheet, not a `style=""`.

The shared CSS currently includes global selectors, legacy reference rules and showcase layout rules. Importing it affects the host document. Integrate deliberately; extracting a separately scoped production stylesheet is future work, not part of this handoff.

## Icons

Use `Icon.svelte` for the existing family: 24-unit viewbox, outline strokes, round caps/joins and 1.8 stroke width. Typical controls use 16–18px glyphs. Decorative glyphs are hidden from assistive technology; their parent control still needs an accessible name. Do not use emoji as functional icons.

When a control shows both an icon and a text label, **icon first, label second** in markup and in reading order. Do not trail the label with a decorative arrow unless the design artefact calls for it.

## Component contract

Goldfin components are the application-facing API. Bits UI remains an upstream interaction dependency, not a fork. Native HTML handles simple elements. Business operations, persistence, model requests and domain validation belong to the product application.

### Buttons, boolean controls and cards

- Preserve primary, neutral, text, warning, danger and small variants where supplied.
- Checkbox, radio and switch selected states use `--uprim` / `--uprimfg`; invalid states retain explicit error treatment. Ticks remain visually centered.
- Switch geometry: default 36×20px with 16px thumb; small 28×16px with 12px thumb. State badges communicate On/Off as well as appearance.
- Switch cards use ruled rows with a leading icon and trailing switch; preserve selected styling and native keyboard interaction.
- Group selection and indeterminate state derive from the selected values, not an unrelated visual flag.

### Sliders

- Scalar value with explicit min/max/step, live formatted value and persistent label.
- Capsule thumb with the decorative `< | >` grip; do not restore the round dot.
- Default track 4px, thumb 28×16px; small track 2px, thumb 24×12px.
- Default interaction area is 32px; coarse-pointer styling expands it to 44px.
- Disabled sliders remain visible and cannot change. Preserve focus indication and decimal/integer formatting.
- Temperature and token limits in examples are illustrative; model-specific constraints are product data.

### Dialogs and mosaic

- Ordinary forms use `Dialog`; confirmations use `ConfirmDialog`.
- Titles and descriptions share the mosaic header, left-aligned and vertically centered with the icon. Form fields stay below the header.
- The mosaic band spans the full header. Align paired footer actions to the right. Keep the subtle icon drop shadow and separated footer across confirmation, deletion and suite creation.
- Tile pitch is 10px; column delays are 60ms. The 5-second cycle contains a broad 1.2-second pulse, traveling left to right. Each tile has randomized intensity; peaks refresh each pass.
- The mosaic band is masked from `--modal-header-height`, not from the header's rendered height. A header grows when its description wraps, and a percentage mask made the decoration render at two different sizes for no reason other than line count; a test asserts two dialogs with different header heights resolve to the same mask.
- Mosaic content is decorative and aria-hidden. The observer/listener are cleaned up on unmount, and animation pauses when the document is hidden.
- Confirmations use the existing Cancel-first focus behavior. Escape/scrim dismissal is allowed when idle; pending confirmation blocks dismissal and duplicate execution.
- Confirmation succeeds only after the application callback resolves. Rejection keeps the dialog open with retryable error feedback. Reopening resets prior result/error state.
- Keep clear close/cancel paths and focus restoration. Verify their browser behavior during product integration; this handoff does not certify it.

### Forms, menus and navigation

- The Connector dialog reveals a Models panel beside the form after model discovery; narrow viewports stack it below inside the same focus trap and scroll area. The form moves into place and the panel enters on transform/opacity using `--duration-menu` and `--ease-out`; reduced motion shows the final layout directly.
- New model IDs start disabled. Toggles persist per Connector. A changed provider, base URL or Credential blocks model use until discovery succeeds again; a refresh retains matching selections and never applies a stale response. Custom model/deployment IDs can be added for every provider and survive catalog refresh; they stay Unverified until checked.
- Model discovery is currently a **simulated UI preview**, opened explicitly with **Preview models**, not proof of connection or provider access. Example IDs are marked Sample; custom IDs are marked Unverified until checked. Sample and unverified IDs cannot be used in a Run. Real discovery and checks belong to the worker.
- The Models panel uses a compact two-column table: model name and source first, small (`sm`) toggle last. Its bounded, keyboard-accessible list scrolls independently beneath a sticky header; custom entry and footer remain outside the scroll area.
- Both Connector panels fit their own content instead of stretching the form below API Key. Custom entry is labelled **Model ID** and saves on Enter, then clears the input; there is no Add model ID button or repeated Run-availability footer. Sample and Unverified row labels and the simulated-catalog notice remain.
- Integrations child links share a muted branch rail: a vertical stem on the sublist and a short horizontal elbow per row. The branches are decorative, follow the disclosure reveal and stay hidden in the collapsed rail.
- Menu links, disclosure triggers and select triggers use color feedback, never press scaling. Integrations expands and collapses on an interruptible 200ms house-easing transition; its chevron tracks the same state. Keyboard activation and reduced motion use the final layout immediately. Closing removes child links from keyboard and accessibility navigation immediately, while the visual transition completes.
- Delete is absent during Add Connector. It appears when configuring an already added Connector; creating and editing are distinct dialog modes.

- Inputs keep visible labels, adjacent useful errors, required markers and validation on blur.
- Selection menus choose values; action menus invoke actions. Do not conflate those APIs.
- Preserve single/multiple selection, disabled options and selected/highlighted states.
- Tabs switch content; segmented controls express one selection. Retain keyboard operation and explicit selected state. The selection is one indicator element that slides to the selected segment, so a change reads as movement rather than a cross-fade; it is placed without transition on first paint and must not resize the control.
- FileDrop selects and validates a local file; it does not upload it. Full production validation remains application-owned.

### Tables

- Plain and contained variants; no avatars.
- Semantic headers and keyboard-accessible sort controls, ascending/descending feedback and compact spacing.
- Sort raw numeric size/time values rather than formatted labels. Preserve stable sorting, missing values last in either direction and non-mutating input handling.
- Row IDs must be unique. Keep mobile reflow and reachable sorting.

### Loading and timelines

- Preserve the ring/dot loaders and supplied 12 loading patterns.
- A loading button keeps one size across every state. During an operation a dotted spinner sits beside the working label. An icon-only button centers the spinner. The text returns when the operation finishes. A dialog or form trigger is the standard button size and is not stretched by its container.
- Loading state must describe a real operation or clearly labeled local example. Cancellation and stale callbacks must not revive an outdated result.
- The Workflow Nodes timeline uses sequential Probe durations. Hatched sections show time before a node starts. Replay moves the playhead locally and never sends a request.
- Preserve the 11 timeline layouts, status markers/connectors and native collapsible disclosures; no avatars.
- Show the application's real state with text as well as visual cues. Sample events are not production records.

### Data and special actions

- Run is exclusive to the main LLM test case by default, but optional props widen the same control without changing sample behaviour: `ariaLabel`, `runningText`, `doneText`, `stoppedText`, and `keyshortcuts` (surfaced as `aria-keyshortcuts`); `onStop` runs when the operator stops a busy run, before the stopped status text settles; `trigger()` starts or stops from a parent shortcut handler. Busy `aria-label` is `Stop: {ariaLabel}`. Workflows supply `probeElapsed` to display elapsed time with a stop indicator, orbit border, drifting color and four pulsing bars. Reduced motion keeps the signal static. Other uses keep the sea effect. App callbacks own real execution; sample mode is local. The sea rises as one body — water, crest and wave bands travel together — so the leading edge of the rise is a wave and never the straight edge of a sheet. Each wave band is a fixed height.
- JSONViewer provides escaped JSON text, line presentation, token colouring and a labelled region; it has no header and no whole-output disclosure. A line whose value is null carries a gutter dot and a full-width error band, including null array elements. A line that opens an object or array reports its direct child count. Any such line is also a fold control: the whole line toggles on click, Enter or Space, carries `aria-expanded`, and shows ▾ when open or ▸ when folded. Folding hides descendants and keeps original line numbers. Each line folds on its own. It is not a draggable or editable tree. Optional `fill` makes the outer box the only scroller; optional `clampStrings` truncates long string leaves with an expand control; optional `activeLine` highlights a line, unfolds its ancestors, and scrolls it into view; `collapseAll()` / `expandAll()` fold or unfold the tree (exported on the component instance).
- CopyButton uses the browser clipboard and reports failure; clipboard availability depends on the browser context. On success the label swaps to "Copied!" and returns to its default label afterwards. The two labels are one overlapping cell, so the swap never resizes the button, and the swap is decorative — the status line carries the announcement.
- SplitPane currently collapses/restores a pane. It is not a draggable splitter.
- BudgetBar maps usage onto a 64-cell matrix and retains exact counts in its legend; it is not billing or a model-pricing authority.
- Status chips pair an explicit label and dot with a 10% tonal fill. Use an outlined button for secondary actions, a filled button for the primary action, underlined tabs for views, and inset segments for short mode switches. FileDrop highlights the target while a file is dragged over it.
- `FieldGroup` renders its label, optional aside and content with no divider of its own. A stacked-group rule was removed: the only composition using it wanted the groups read as one block, and a divider there was noise. Separate the groups in CSS at the call site if a future composition needs it.

## Public inventory

The current barrel exports 56 components in two groups: 32 composed components, then 24 individual parts.

Composed: Slider, MosaicHeader, ConfirmDialog, Dialog, Button, Icon, Checkbox, CheckboxGroup, RadioGroup, Switch, SwitchCard, Input, Select, StatusSelect, DropdownMenu, Tabs, SegmentedControl, Pill, Chip, Spinner, LoadingTask, LoadingSearch, Table, BudgetBar, RunButton, CopyButton, SplitPane, FileDrop, JSONViewer, Timeline, TimelineItem and FieldGroup.

Individual parts exist so a screen can build its own instead of settling for the array shape: `DialogHeader`, `DialogBody`, `DialogFooter`, `SwitchControl`, `TableSortButton`, `TableEmpty`, `TimelineMarker`, `TabList`, `TabTrigger`, `TabContent`, `MenuItem`, `MenuSeparator`, `MenuLabel`, `SegmentedItem`, `Mosaic`, `Sea`, `JSONLine`, `LoadingButton`, `LoadingOverlay`, `LoadingStatus`, `ReadRow`, `Section`, `Skeleton`, `ThemeToggle`.

The parts are additive. The composed component stays the convenient default and keeps its props; a part only earns its place where the composed shape cannot express what a screen needs. `SegmentedItem` still renders the `.seg-btn` class because the sliding thumb measures that class. `Mosaic` and `Sea` are the animated systems lifted out of `MosaicHeader` and `RunButton`, which keep their own props and output.

API examples live in the source README and example files. `src/lib/` holds only what a screen imports: the 56 exported components, their pure helpers, and `index.js`. LoadingGallery, TimelineGallery, TableExamples and TokenGallery are showcase compositions and live in `src/examples/`, not `src/lib/`. Keep sample state out of reusable primitives: `src/lib/` file count matches the export count.

## Motion and accessibility requirements

The existing switch transition is 180ms. Ordinary state transitions should remain within 150–300ms and larger transitions within 400ms unless the already-approved timed sea/mosaic effect applies. Animate transform/opacity rather than layout dimensions in new interactions.

`cubic-bezier(.22,1,.32,1)` is the house easing curve. It reaches half its travel in roughly the first eighth of its duration, so it reads as responsive rather than soft. Use it for anything that moves in space. A duration given with no easing function inherits the browser default and is a defect: `.dd-trigger svg` carried `transform 150ms` with no curve while the timeline disclosure used a different one, so two chevrons meaning the same thing disagreed. The disclosure chevrons now share 180ms on the house curve.

Two disclosure surfaces must not disagree. More generally, one meaning gets one duration and one curve; where a second surface expresses the same state change, match the first rather than choosing independently.

A state change is not finished when the value changes, it is finished when the change is seen. A press on a button scales to 0.97 over 150ms; the dialog rises into place rather than dissolving; loading content fades to its working state over 150ms and the in-button spinner fades rather than appearing from nothing. Prefer an interruptible property — opacity, transform — over `visibility`, which cannot be retargeted mid-flight.

Entering and leaving a busy state are not symmetric. The Run label keeps its 400ms colour fade on the way in, where the user is committing, and returns over 200ms on the way out, where the system is only reporting back and the water is still draining. Slow where a person decides, fast where the system answers.

A dialog is centred by its own `transform: translate(-50%,-50%)`, and an entrance keyframe that animates `transform` from an untransformed state overwrites that centring for the whole duration. The entrance keyframe must restate the centring translate it replaces, or the dialog animates in from off-centre. A test asserts this.

Reduced-motion styling disables animations and transitions. Avoid dependence on animation for status or comprehension. Because a tile's randomisation is driven by the animation's own iteration event, killing the animation also stops that work; a reduced-motion guard in the script layer would guard a path that cannot be reached.

Product integration must retain accessible names, labels, focus order, visible focus, keyboard controls, disabled behavior, non-color state cues and system zoom. General final focus styling is a 2px foreground outline with 3px offset; the slider thumb uses its explicit accent outline.

Coarse-pointer controls need at least 44px interaction targets. The coarse-pointer block covers `.ctl`, `.dd-trigger`, `.btn`, `.seg-btn`, `.tab` and `.table-sort`; a narrow viewport separately covers the table sort. Those two conditions are complementary — a wide tablet was previously uncovered. This is not a blanket certification of every exported control. Mobile consumers must retain sufficient spacing between adjacent targets. A loading button is a positioning context so its absolutely centred spinner resolves against the button rather than an ancestor.

Integration acceptance must assess each theme independently: at least 4.5:1 for body text and 3:1 for large text/essential graphics. These are requirements, not a claim that every inherited color pairing has been audited.

## Dependencies and integration boundaries

Current private starter versions:

| Dependency | Pinned version |
| --- | --- |
| Svelte | 5.57.1 |
| Bits UI | 2.19.5 |
| Vite | 8.3.2 |
| Svelte Vite plugin | 7.3.1 |

The lockfile records transitive versions. Transfer source and lockfile, not installed dependencies or generated builds. Keep the library local; no package publication or component factory is needed.

The main repository specifies SvelteKit with static output. Its future application host should reuse these component sources and styling deliberately, rather than nest another starter inside the product. This handoff does not create the product host, API integration or deployment configuration.

## Change procedure

1. Make the smallest authorized change to a shared token or reusable component.
2. Update this contract when design intent changes; update API examples when the public API changes.
3. Keep relevant helper tests with new logic. Native presentation/glue does not need tests that merely repeat upstream behavior.
4. Update affected compositions and rebuild the consumer/showcase as required.
5. Product integration owns browser, keyboard, theme and responsive verification before release.

## Verification status and remaining work

Existing generation compiled component candidates and checked selected pure logic before writing source. The showcase generation completed previously. Browser interactions, focus restoration, responsive rendering and visual parity were not independently verified.

A later motion pass changed only `goldfin.css` and added stylesheet tests. It did not change any component, so the public inventory and `src/lib/index.js` are unchanged. It was verified by reading source and by three regression tests that assert the cross-file contracts the motion work depends on: the entrance keyframe restating the dialog's centring translate, the button being a positioning context for the centred spinner, and `RunButton` still emitting the `aria-busy` the asymmetric label fade selects on. Those assertions are non-vacuous; each was checked against a deliberately broken value.

**Browser verification: now performed, in Chromium.** An e2e suite existed and was committed (`e2e/components.spec.js` with eleven tests covering MosaicHeader peak refresh, the focus ring, ARIA validity, JSONViewer, CopyButton, Timeline, FileDrop, Select and Tabs). It could never run: `playwright.config.ts` pointed `testDir` at a non-existent absolute path and the file lived at the repository root while the components live in `Goldfin_Components/`, so the `@playwright/test` import resolved to two different module instances and every invocation failed. The config now lives beside its own `package.json`, drives the Vite dev server, and runs twenty-six tests: the original eleven plus fifteen covering the motion decisions recorded above.

That pass verifies, in a rendered browser, that a closing dialog restores focus to its trigger and never falls back to `body`; that the dialog stays centred through its entrance and not merely at rest; that a pressed button settles to `matrix(0.97, 0, 0, 0.97, 0, 0)`; that the loading spinner never changes the button box; that the Run label fades at 0.4s going in and 0.2s coming out; that the mosaic does not animate under reduced motion; that the table sort reaches 44px on a coarse pointer with the pointer actually coarse; and that 375px produces no horizontal overflow. The dialog-centring assertions were mutation-checked against the pre-fix keyframe and do fail without it.

Only Chromium was exercised. Firefox and WebKit are installed and configured for in spirit but were not run, so the `-webkit-` prefixed paths and Safari's `<dialog>` behaviour are unverified. The remaining gap is cross-browser, not unverified-anywhere.

This handoff adds documentation and packages unchanged source; it adds no new component/domain logic and does not claim new tests, rendering or archive validation. Archive contents are selected during creation, not inspected after generation.

Remaining work: transfer into the main repository, integrate a real screen using its product host and review runtime behavior there. External font hosting, production CSS scoping and the documented JSONViewer/SplitPane limitations remain explicit integration considerations.
