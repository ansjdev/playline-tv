// Turns the settings into body classes and CSS variables. The CSS does the rest: changing the
// layout never reloads the page nor touches the player.
import type { Settings } from '../shared/types';

const ALL = ['pos-bottom', 'pos-top', 'pos-left', 'pos-right', 'mode-full', 'mode-inline', 'mode-hidden', 'vertical', 'lyrics-off', 'jam-off', 'next-off'];

export interface Layout {
  classes: string[];
  size: string; // --size: bar height (top/bottom) or width (left/right)
  k: string; // --k: scale of the bar contents against the minimum size
}

export function layoutOf(s: Settings): Layout {
  const vertical = s.position === 'left' || s.position === 'right';
  const classes = ['pos-' + s.position, 'mode-' + s.mode];
  if (vertical && s.mode !== 'hidden') classes.push('vertical');
  if (!s.lyrics) classes.push('lyrics-off');
  if (!s.jam) classes.push('jam-off');
  if (!s.upNext) classes.push('next-off');
  return {
    classes,
    size: s.mode === 'hidden' ? '0rem' : s.effectiveSize + 'rem',
    k: String(s.sizeMin > 0 ? s.effectiveSize / s.sizeMin : 1),
  };
}

/** Lyrics show in every bar but the thin rail (one line on the side) and no bar at all. */
export function showsLyrics(s: Settings): boolean {
  const side = s.position === 'left' || s.position === 'right';
  return s.lyrics && s.mode !== 'hidden' && !(s.mode === 'inline' && side);
}

export function applyLayout(s: Settings, body: HTMLElement, root: HTMLElement): void {
  const l = layoutOf(s);
  for (const c of ALL) body.classList.toggle(c, l.classes.indexOf(c) >= 0);
  root.style.setProperty('--size', l.size);
  root.style.setProperty('--k', l.k);
}
