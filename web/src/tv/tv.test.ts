import { describe, expect, it } from 'vitest';
import type { Playback, RGB } from '../shared/types';
import { ColorPicker, DEFAULT } from './colors';
import { lineAt } from './lyrics';
import { layoutOf, showsLyrics } from './layout';
import { parseMarks, wallRanges } from './live-player';
import { siteSrc } from './page';
import { fmt, Timeline, upNextOf } from './timeline';

const pb = (over: Partial<Playback>): Playback => ({
  connected: true, active: true, playing: true, status: 'playing', track: null,
  positionMs: 0, positionAt: 0, speed: 1, volume: 100, now: 0, ...over,
});
const track = (uri: string) => ({ uri, name: uri, artists: 'A', album: '', cover: '', durationMs: 200_000 });

describe('Timeline', () => {
  it('shows what was audible, not what is live', () => {
    const tl = new Timeline();
    tl.note(pb({ track: track('a'), positionMs: 10_000, positionAt: 100_000 }), 0);
    tl.note(pb({ track: track('b'), positionMs: 0, positionAt: 150_000 }), 0);
    // the TV is 6 s behind: at 152 s it still plays song a
    expect(tl.at(146_000, null, 0).track?.uri).toBe('a');
    expect(tl.at(146_000, null, 0).pos).toBe(56_000);
    expect(tl.at(151_000, null, 0).track?.uri).toBe('b');
  });

  it('pause freezes the audible position', () => {
    const tl = new Timeline();
    tl.note(pb({ track: track('a'), positionMs: 0, positionAt: 0 }), 0);
    tl.note(pb({ track: track('a'), positionMs: 30_000, positionAt: 30_000, playing: false, status: 'paused' }), 0);
    expect(tl.at(40_000, null, 0)).toMatchObject({ playing: false, pos: 30_000 });
    expect(tl.at(20_000, null, 0)).toMatchObject({ playing: true, pos: 20_000 });
  });

  it('ignores repeated states and applies skew', () => {
    const tl = new Timeline();
    tl.note(pb({ track: track('a'), positionMs: 0, positionAt: 0 }), 500);
    tl.note(pb({ track: track('a'), positionMs: 1000, positionAt: 1000 }), 500);
    expect(tl.segs).toHaveLength(1);
    expect(tl.segs[0].at).toBe(500);
  });

  it('formats times', () => {
    expect(fmt(0)).toBe('0:00');
    expect(fmt(61_500)).toBe('1:01');
    expect(fmt(-5)).toBe('0:00');
  });
});

describe('ColorPicker', () => {
  const red: RGB[] = [[0.3, 0, 0], [0.3, 0, 0], [0.3, 0, 0]];
  const blue: RGB[] = [[0, 0, 0.3], [0, 0, 0.3], [0, 0, 0.3]];

  it('waits 1 s of stability before changing', () => {
    const c = new ColorPicker();
    expect(c.update(0, true, red)).toBeNull();
    expect(c.update(500, true, red)).toBeNull();
    expect(c.update(1000, true, red)).toEqual(red);
    expect(c.update(1200, true, red)).toBeNull(); // already applied
  });

  it('does not flap between two songs at a boundary', () => {
    const c = new ColorPicker();
    c.update(0, true, red);
    c.update(1000, true, red);
    // timeline wobbles between blue and red for a moment
    expect(c.update(2000, true, blue)).toBeNull();
    expect(c.update(2300, true, red)).toBeNull();
    expect(c.update(2600, true, blue)).toBeNull();
    expect(c.update(3700, true, blue)).toEqual(blue);
  });

  it('goes back to the defaults only after 5 s disconnected', () => {
    const c = new ColorPicker();
    c.update(0, true, red);
    c.update(1000, true, red);
    expect(c.update(2000, false, null)).toBeNull();
    expect(c.update(6000, false, null)).toBeNull();
    expect(c.update(7000, false, null)).toBeNull(); // candidate starts
    expect(c.update(8100, false, null)).toEqual(DEFAULT);
  });

  it('keeps colors while the song has none yet', () => {
    const c = new ColorPicker();
    c.update(0, true, red);
    c.update(1000, true, red);
    expect(c.update(5000, true, undefined)).toBeNull();
  });
});

describe('lyrics', () => {
  it('finds the current line', () => {
    const lines = [{ t: 1000, text: 'a' }, { t: 5000, text: 'b' }];
    expect(lineAt(lines, 0)).toBe(-1);
    expect(lineAt(lines, 900)).toBe(0); // 150 ms early, like the old player
    expect(lineAt(lines, 9000)).toBe(1);
  });
});

describe('live player wall map', () => {
  it('parses X-Wall-Marks', () => {
    expect(parseMarks('1000:7000,1500:9000')).toEqual([{ off: 1000, wall: 7000 }, { off: 1500, wall: 9000 }]);
    expect(parseMarks(null)).toEqual([]);
    expect(parseMarks('junk')).toEqual([]);
  });

  it('splits a fragment at wall jumps (pause inside a piece)', () => {
    const r = wallRanges(10, 11, 5000, [{ off: 400, wall: 20_000 }]);
    expect(r).toEqual([{ t0: 10, t1: 10.4, wall: 5000 }, { t0: 10.4, t1: 11, wall: 20_000 }]);
    expect(wallRanges(0, 1, 100, [])).toEqual([{ t0: 0, t1: 1, wall: 100 }]);
  });
});

describe('layoutOf', () => {
  const s = {
    page: '', siteUrl: '', interactive: false, position: 'bottom', mode: 'full', size: 0, lyrics: true, upNext: true, jam: true,
    jamLink: '', idleReleaseMin: 30, effectiveSize: 9, sizeMin: 7.5, sizeMax: 20, hasHTML: false, stretch: false,
    stretchPort: 8081,
  } as const;

  it('bottom/full: horizontal bar scaled against the minimum', () => {
    expect(layoutOf(s)).toEqual({ classes: ['pos-bottom', 'mode-full'], size: '9rem', k: '1.2' });
  });
  it('left/right become a column, except with no bar', () => {
    expect(layoutOf({ ...s, position: 'left' }).classes).toContain('vertical');
    expect(layoutOf({ ...s, position: 'right', mode: 'hidden' }).classes).not.toContain('vertical');
  });
  it('the thin rail (one line on the side) and no bar show no lyrics', () => {
    expect(showsLyrics(s)).toBe(true);
    expect(showsLyrics({ ...s, position: 'left', mode: 'full' })).toBe(true);
    expect(showsLyrics({ ...s, position: 'right', mode: 'inline' })).toBe(false);
    expect(showsLyrics({ ...s, mode: 'hidden' })).toBe(false);
    expect(showsLyrics({ ...s, lyrics: false })).toBe(false);
  });
  it('the next song switches off by class', () => {
    expect(layoutOf({ ...s, upNext: false }).classes).toContain('next-off');
    expect(layoutOf(s).classes).not.toContain('next-off');
  });
  it('no bar takes no space; lyrics and jam switch off by class', () => {
    const l = layoutOf({ ...s, mode: 'hidden', lyrics: false, jam: false });
    expect(l.size).toBe('0rem');
    expect(l.classes).toEqual(['pos-bottom', 'mode-hidden', 'lyrics-off', 'jam-off']);
  });
});

describe('siteSrc', () => {
  const here = { protocol: 'http:', hostname: '192.168.1.10' };
  const site = { siteUrl: 'https://painel.example.com/tv/?sala=2#a', stretch: false, stretchPort: 8081 };

  it('opens the site straight when stretching is off', () => {
    expect(siteSrc(site, here)).toBe(site.siteUrl);
  });
  it('goes through the stretch port of this address, keeping path, query and hash', () => {
    expect(siteSrc({ ...site, stretch: true }, here)).toBe('http://192.168.1.10:8081/tv/?sala=2#a');
    expect(siteSrc({ ...site, stretch: true }, { protocol: 'http:', hostname: '::1' })).toBe('http://[::1]:8081/tv/?sala=2#a');
  });
  it('falls back to the site when there is no port or no valid address', () => {
    expect(siteSrc({ ...site, stretch: true, stretchPort: 0 }, here)).toBe(site.siteUrl);
    expect(siteSrc({ siteUrl: 'nada', stretch: true, stretchPort: 8081 }, here)).toBe('nada');
  });
});

describe('upNextOf', () => {
  const tr = (uri: string) => ({ uri, name: uri.toUpperCase(), artists: 'X', album: '', cover: '', durationMs: 1 });
  it('is the queue\'s next song while the TV plays the Soloist\'s current one', () => {
    expect(upNextOf(tr('a'), { track: tr('a'), next: tr('b') })?.uri).toBe('b');
  });
  it('is the Soloist\'s current song while the TV is still a few seconds behind', () => {
    expect(upNextOf(tr('a'), { track: tr('b'), next: tr('c') })?.uri).toBe('b');
  });
  it('is nothing when nothing plays or the queue is unknown', () => {
    expect(upNextOf(null, { track: tr('a'), next: tr('b') })).toBeNull();
    expect(upNextOf(tr('a'), { track: tr('a') })).toBeNull();
    expect(upNextOf(tr('a'), null)).toBeNull();
  });
});
