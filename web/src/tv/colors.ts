// Background colors without jumps or flapping: they follow the song that is AUDIBLE, change only
// after it has been stable for 1 s, and go back to the defaults only after 5 s disconnected. The
// fade itself is CSS (@property, 1.5 s).
import type { RGB } from '../shared/types';

export const DEFAULT: RGB[] = [
  [0.06, 0.38, 0.2],
  [0.08, 0.18, 0.38],
  [0.28, 0.1, 0.32],
];

const STABLE_MS = 1000;
const DISCONNECTED_MS = 5000;

const key = (c: RGB[]) => c.map((x) => x.map((v) => v.toFixed(3)).join(',')).join(';');

export class ColorPicker {
  private applied = key(DEFAULT);
  private candidate = '';
  private since = 0;
  private offSince = 0;

  /** Returns the colors to apply now, or null to keep the current ones. */
  update(now: number, connected: boolean, colors: RGB[] | null | undefined): RGB[] | null {
    let want: RGB[];
    if (!connected) {
      if (!this.offSince) this.offSince = now;
      if (now - this.offSince < DISCONNECTED_MS) return null;
      want = DEFAULT;
    } else {
      this.offSince = 0;
      if (!colors || colors.length < 3) return null; // song without colors yet: keep
      want = colors;
    }
    const k = key(want);
    if (k === this.applied) {
      this.candidate = '';
      return null;
    }
    if (k !== this.candidate) {
      this.candidate = k;
      this.since = now;
      return null;
    }
    if (now - this.since < STABLE_MS) return null;
    this.applied = k;
    this.candidate = '';
    return want;
  }
}

export const css = (c: RGB) => `rgb(${Math.round(c[0] * 255)}, ${Math.round(c[1] * 255)}, ${Math.round(c[2] * 255)})`;
