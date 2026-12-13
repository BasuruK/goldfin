/** Goldfin icon names → Lineicons free font glyph (see lineicons `icons.scss`). */
export const GLYPHS = {
  arrow: 'arrow-right',
  branch: 'git',
  check: 'check',
  chevron: 'chevron-down',
  close: 'xmark',
  copy: 'clipboard',
  edit: 'pencil-1',
  error: 'xmark-circle',
  file: 'file-multiple',
  home: 'home-2',
  info: 'info',
  link: 'link-2-angular-right',
  minus: 'minus',
  moon: 'moon-half-right-5',
  panel: 'layout-26',
  play: 'play',
  plug: 'plug-1',
  settings: 'gear-1',
  sun: 'sun-1',
  trash: 'trash-3'
} as const;

// Outline glyphs missing from the bundled Lineicons set.
export const outlines = new Map<string, string>([
  [
    'table',
    'M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z M3 9h18 M3 15h18 M10 9v12'
  ],
  ['flow', 'M3 9h5v6H3z M16 3h5v6h-5z M16 15h5v6h-5z M8 12h4 M16 6h-4v12h4'],
  [
    'pickaxe',
    'M3 5Q12 1 19 10Q22 14 21 20L3 5Z M12 13L4 21a1.5 1.5 0 0 1-2-2l8-8 M15 6l2-2a1.5 1.5 0 0 1 2 2l-2 2'
  ],
  ['flask', 'M8 3h8 M10 3v7L3.6 19a1.4 1.4 0 0 0 1.2 2h14.4a1.4 1.4 0 0 0 1.2-2L14 10V3 M7 14h10'],
  ['tube', 'M13 3l8 8 M15 5 4 16a3 3 0 0 0 4 4L19 9 M9 11h8']
]);

export type IconName = keyof typeof GLYPHS | 'table' | 'flow' | 'pickaxe' | 'flask' | 'tube';

const glyphs = new Map<string, string>(Object.entries(GLYPHS));

export function glyphForName(name: string): string {
  return glyphs.get(name) ?? GLYPHS.chevron;
}
