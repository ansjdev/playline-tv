// Synced lyrics: the server finds them (LRCLIB) and the TV asks once per song.
import type { LyricLine } from '../shared/types';

/** Index of the line being sung at pos (ms), -1 before the first. */
export function lineAt(lines: LyricLine[], pos: number): number {
  let i = -1;
  for (let k = 0; k < lines.length && lines[k].t <= pos + 150; k++) i = k;
  return i;
}

type Entry = LyricLine[] | 'loading';

export class Lyrics {
  private cache = new Map<string, Entry>();

  /** Lines for uri if already loaded; starts loading otherwise. */
  get(uri: string): LyricLine[] | null {
    const e = this.cache.get(uri);
    if (e === undefined) {
      this.load(uri);
      return null;
    }
    return e === 'loading' ? null : e;
  }

  private async load(uri: string): Promise<void> {
    this.cache.set(uri, 'loading');
    try {
      const r = await fetch('/api/lyrics?uri=' + encodeURIComponent(uri));
      if (r.status === 404) {
        // the server does not know this song yet (it just started): ask again soon
        setTimeout(() => this.cache.delete(uri), 3000);
        return;
      }
      if (!r.ok) throw new Error(String(r.status));
      const j = (await r.json()) as { lines: LyricLine[] };
      this.cache.set(uri, j.lines || []);
    } catch {
      setTimeout(() => this.cache.delete(uri), 30000); // no internet: try again later
    }
    if (this.cache.size > 40) this.cache.delete(this.cache.keys().next().value as string);
  }
}
