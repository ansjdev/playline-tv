// Timeline of what the Soloist played and when. The screen (song, cover, time, lyrics, colors)
// shows what is coming out of the TV NOW: with the segmented audio, every piece says the exact
// moment the Soloist played it, so if the sound stalls the screen stalls too, and if it jumps the
// screen follows.
import type { Playback, Track } from '../shared/types';

export interface Seg {
  uri: string;
  track: Track | null;
  pos: number; // track position at `at`
  at: number; // local clock
  playing: boolean;
  from: number; // local time this segment starts to apply
}

/**
 * The song the TV will play after the one it is playing. The TV plays a few seconds behind the
 * Soloist: right after a change, the Soloist's current song is still to come here.
 */
export function upNextOf(audible: Track | null, live: Pick<Playback, 'track' | 'next'> | null): Track | null {
  if (!audible || !live) return null;
  if (live.track && live.track.uri && live.track.uri !== audible.uri) return live.track;
  return live.next || null;
}

export interface Audible {
  track: Track | null;
  pos: number;
  playing: boolean;
  seg: Seg | null;
}

const MAX = 80;

export class Timeline {
  segs: Seg[] = [];

  /** Records a Soloist state. skew = local clock - server clock. */
  note(p: Playback, skew: number, now = Date.now()): void {
    const last = this.segs[this.segs.length - 1];
    if (!p.track || !p.track.uri) {
      if (last && last.uri) this.push({ uri: '', track: null, pos: 0, at: now, playing: false, from: Math.max(now, last.from + 1) });
      return;
    }
    const at = p.positionAt + skew;
    const pos = p.positionMs || 0;
    const playing = !!p.playing;
    const uri = p.track.uri;
    if (last && last.uri === uri && last.playing === playing && Math.abs(last.pos + (last.playing ? at - last.at : 0) - pos) < 1500) {
      last.track = p.track; // same moment, maybe new details (colors)
      return;
    }
    let from = last && last.uri === uri ? at : playing ? at - pos : at;
    if (last) from = Math.max(from, last.from + 1);
    this.push({ uri, track: p.track, pos, at, playing, from });
  }

  private push(s: Seg): void {
    this.segs.push(s);
    if (this.segs.length > MAX) this.segs.shift();
  }

  /** What was playing at local time A (live = the latest state, used before any record). */
  at(A: number, live: Playback | null, skew: number, now = Date.now()): Audible {
    let seg: Seg | null = null;
    for (const s of this.segs) if (s.from <= A) seg = s;
    if (!seg) {
      if (!live) return { track: null, pos: 0, playing: false, seg: null };
      const pos = live.positionMs + (live.playing ? now - skew - live.positionAt : 0);
      return { track: live.track, pos, playing: live.playing, seg: null };
    }
    return { track: seg.track, pos: seg.pos + (seg.playing ? A - seg.at : 0), playing: seg.playing, seg };
  }
}

export const fmt = (ms: number): string => {
  const s = Math.max(0, Math.floor((ms || 0) / 1000));
  return Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0');
};
