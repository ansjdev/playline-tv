// Plays the server's sound in numbered 1 s pieces (the YouTube/Spotify scheme). The TV stays ~6 s
// behind and asks piece by piece; if a request fails it asks for the SAME piece again, so no part
// of the song is lost. Short drop: continues where it stopped. Long drop (>12 s): back to live.
// Play/pause from the phone is instant: the TV pauses right away and, on resume, plays the reserve
// it already has and joins the new sound without a gap.

const DELAY = 6; // reserve (s): network drops shorter than this are not heard
const RESUME = 3; // after running dry, play again with at least this much
const MAX_LAG = 12; // long drop: jump to live, with the normal reserve
const SEG_TIMEOUT = 1500; // a stuck piece request is cancelled and asked again
const PAUSED_TIMEOUT = 6000; // while paused the server holds requests up to 4 s
const KEEP = 30; // seconds already played kept in memory
export const MIME = 'audio/mp4; codecs="mp4a.40.2"';

export interface WallMark {
  off: number; // ms from the start of the piece
  wall: number; // server time the Soloist played it
}

export interface Range {
  t0: number;
  t1: number;
  wall: number;
}

/** Reads "offsetMs:wall,offsetMs:wall" (X-Wall-Marks). */
export function parseMarks(h: string | null): WallMark[] {
  if (!h) return [];
  const out: WallMark[] = [];
  for (const part of h.split(',')) {
    const [o, w] = part.split(':').map(Number);
    if (isFinite(o) && isFinite(w) && w > 0) out.push({ off: o, wall: w });
  }
  return out;
}

/** Splits the buffered range [t0, t1) of one piece at its wall-time jumps. */
export function wallRanges(t0: number, t1: number, wall: number, marks: WallMark[]): Range[] {
  const out: Range[] = [];
  let start = t0;
  let w = wall;
  for (const m of marks) {
    const at = Math.min(t1, t0 + m.off / 1000);
    if (at > start) out.push({ t0: start, t1: Math.round(at * 1e6) / 1e6, wall: w });
    start = Math.round(at * 1e6) / 1e6;
    w = m.wall;
  }
  if (t1 > start) out.push({ t0: start, t1, wall: w });
  return out;
}

interface Run {
  epoch: number;
  n: number;
  live: number;
  waiting: boolean;
  started: boolean;
  lastT: number;
  lastMove: number;
  lastAppend: number;
  map: Range[];
}

interface Resp {
  status: number;
  body: any;
  next: number;
  wall: number;
  marks: WallMark[];
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

export class LivePlayer {
  private audio!: HTMLAudioElement;
  private sb: SourceBuffer | null = null;
  private run: Run | null = null;
  private timer = 0;
  private restarting = false;
  private userPaused = false;

  constructor(private report: (msg: string) => void) {}

  static supported(): boolean {
    return !!(window.MediaSource && MediaSource.isTypeSupported(MIME));
  }

  private bufEnd(): number {
    const b = this.audio.buffered;
    return b.length ? b.end(b.length - 1) : 0;
  }

  ahead(): number {
    return this.audio ? Math.max(0, this.bufEnd() - this.audio.currentTime) : 0;
  }

  private async req(url: string, timeout: number): Promise<Resp> {
    const ac = new AbortController();
    const t = setTimeout(() => ac.abort(), timeout);
    try {
      const r = await fetch(url, { cache: 'no-store', signal: ac.signal });
      const json = (r.headers.get('content-type') || '').indexOf('json') >= 0;
      const body = r.status === 204 ? null : json ? await r.json() : await r.arrayBuffer();
      return {
        status: r.status,
        body,
        next: Number(r.headers.get('x-next')) || 0,
        wall: Number(r.headers.get('x-wall')) || 0,
        marks: parseMarks(r.headers.get('x-wall-marks')),
      };
    } finally {
      clearTimeout(t);
    }
  }

  // every buffer operation goes through here, one at a time
  private sbOp(fn: () => void): Promise<void> {
    const sb = this.sb!;
    return new Promise((ok, fail) => {
      const off = () => {
        sb.removeEventListener('updateend', end);
        sb.removeEventListener('error', bad);
      };
      const end = () => {
        off();
        ok();
      };
      const bad = () => {
        off();
        fail(new Error('buffer'));
      };
      sb.addEventListener('updateend', end);
      sb.addEventListener('error', bad);
      try {
        fn();
      } catch (e) {
        off();
        fail(e);
      }
    });
  }

  private async append(data: ArrayBuffer): Promise<void> {
    const sb = this.sb!;
    const b = this.audio.buffered;
    const start = b.length ? b.start(0) : 0;
    if (this.audio.currentTime - start > KEEP * 2) await this.sbOp(() => sb.remove(start, this.audio.currentTime - KEEP));
    try {
      await this.sbOp(() => sb.appendBuffer(data));
    } catch (e) {
      if ((e as Error).name !== 'QuotaExceededError') throw e;
      await this.sbOp(() => sb.remove(0, Math.max(0.1, this.audio.currentTime - 5)));
      await this.sbOp(() => sb.appendBuffer(data));
    }
  }

  private async resync(my: Run, info?: any): Promise<void> {
    if (!info || typeof info.epoch !== 'number') info = (await this.req('/live/info', 5000)).body;
    if (info.epoch !== my.epoch) {
      // the server restarted the audio: new header
      const r = await this.req('/live/init?e=' + info.epoch, 8000);
      if (r.status !== 200) throw new Error('sem cabeçalho');
      await this.append(r.body);
      my.epoch = info.epoch;
    }
    my.n = Math.max(info.first, info.next - DELAY - 1);
    this.report('som: ressincronizou');
  }

  private async fetchLoop(my: Run): Promise<void> {
    let fails = 0;
    while (this.run === my) {
      try {
        const r = await this.req(`/live/seg?e=${my.epoch}&n=${my.n}`, this.userPaused ? PAUSED_TIMEOUT : SEG_TIMEOUT);
        if (this.run !== my) return;
        if (r.status === 200) {
          fails = 0;
          my.live = r.next;
          if (r.next && r.next - my.n > MAX_LAG) {
            // fell far behind live (the network really dropped): skip what passed
            my.n = r.next - DELAY - 1;
            this.report('som: rede caiu por muito tempo, voltou pro ao vivo');
            continue;
          }
          const prevEnd = this.audio.buffered.length ? this.bufEnd() : null;
          await this.append(r.body);
          my.n++;
          my.lastAppend = Date.now();
          // buffer map: range [t0, t1) of the player = sound the Soloist played from "wall"
          if (r.wall && this.audio.buffered.length) {
            const t1 = this.bufEnd();
            const t0 = prevEnd != null ? prevEnd : this.audio.buffered.start(this.audio.buffered.length - 1);
            for (const range of wallRanges(t0, t1, r.wall, r.marks)) my.map.push(range);
            while (my.map.length > 400) my.map.shift();
          }
          continue;
        }
        if (r.status === 204) continue; // not out yet: ask again
        if (r.status === 409 || r.status === 410) {
          await this.resync(my, r.body);
          continue;
        }
        throw new Error('HTTP ' + r.status);
      } catch (e) {
        if (this.run !== my) return;
        const err = e as Error;
        if (this.userPaused && err.name === 'AbortError') continue; // paused: nothing to fetch
        fails++;
        if (fails === 3) this.report('som: rede falhando (' + (err.name === 'AbortError' ? 'demorou' : err.message) + '), tentando de novo');
        if (/buffer|InvalidState/i.test(err.message + err.name) && fails > 3) {
          this.report('som: recomeçando o player');
          this.restart();
          return;
        }
        await sleep(Math.min(1000, 150 * fails)); // and ask for the SAME piece again
      }
    }
  }

  private tick(): void {
    const my = this.run;
    const audio = this.audio;
    if (!my || !audio.buffered.length) return;
    const start = audio.buffered.start(0);
    const end = this.bufEnd();
    if (audio.currentTime < start || audio.currentTime > end) audio.currentTime = Math.max(start, end - DELAY);
    if (this.userPaused) return; // paused from the phone: keep the reserve, wait
    const a = this.ahead();
    if (my.waiting) {
      const caughtUp = my.started || (my.live && my.n >= my.live); // first time: start only once live
      if (a >= (my.started ? RESUME : DELAY) && caughtUp) {
        if (!my.started) audio.currentTime = Math.max(start, end - DELAY); // always start with the right reserve
        my.waiting = false;
        my.started = true;
        my.lastMove = Date.now();
        audio.play().catch((e) => this.report('som: play() recusado: ' + e.name));
      }
      return;
    }
    if (a < 0.25) {
      my.waiting = true;
      audio.pause();
      this.report(`som: reserva acabou, esperando juntar ${RESUME} s`);
      return;
    }
    if (a > MAX_LAG) {
      audio.currentTime = end - DELAY;
      this.report(`som: rede caiu por muito tempo (atraso ${a.toFixed(0)} s), voltou pro ao vivo`);
    }
    if (audio.paused) audio.play().catch(() => {});
    if (audio.currentTime !== my.lastT) {
      my.lastT = audio.currentTime;
      my.lastMove = Date.now();
    } else if (Date.now() - my.lastMove > 5000) {
      this.report('som: travou com reserva, recomeçando o player');
      this.restart();
    }
  }

  async start(audio: HTMLAudioElement): Promise<void> {
    this.audio = audio;
    const my: Run = (this.run = { epoch: 0, n: 0, live: 0, waiting: true, started: false, lastT: -1, lastMove: Date.now(), lastAppend: 0, map: [] });
    const info = await this.req('/live/info', 5000);
    if (info.status !== 200) throw new Error('sem /live/info (' + info.status + ')');
    const ms = new MediaSource();
    audio.src = URL.createObjectURL(ms);
    await new Promise((ok) => ms.addEventListener('sourceopen', ok, { once: true }));
    if (this.run !== my) return;
    this.sb = ms.addSourceBuffer(info.body.mime || MIME);
    this.sb.mode = 'sequence';
    const init = await this.req('/live/init?e=' + info.body.epoch, 8000);
    if (init.status !== 200) throw new Error('sem cabeçalho');
    await this.append(init.body);
    my.epoch = info.body.epoch;
    my.n = Math.max(info.body.first, info.body.next - DELAY - 1); // starts with ~5 s of reserve
    this.fetchLoop(my);
    if (!this.timer) this.timer = window.setInterval(() => this.tick(), 250);
  }

  stop(): void {
    this.run = null;
    try {
      this.audio.pause();
      this.audio.removeAttribute('src');
      this.audio.load();
    } catch {
      /* not started */
    }
    this.sb = null;
  }

  async restart(): Promise<void> {
    if (this.restarting) return;
    this.restarting = true;
    this.stop();
    await sleep(500);
    for (let i = 1; ; i++) {
      try {
        await this.start(this.audio);
        break;
      } catch (e) {
        if (i === 1) this.report('som: não consegui recomeçar (' + (e as Error).message + '), tentando de novo');
        await sleep(Math.min(5000, 1000 * i));
      }
    }
    this.restarting = false;
  }

  /** Paused on the phone: stop the sound now, keep everything buffered. */
  pause(): void {
    if (this.userPaused) return;
    this.userPaused = true;
    if (this.audio) this.audio.pause();
  }

  /** Resumed on the phone: play the reserve right away; the new sound joins after it. */
  resume(): void {
    if (!this.userPaused) return;
    this.userPaused = false;
    const my = this.run;
    if (!my) return;
    my.lastMove = Date.now();
    if (my.started && !my.waiting) this.audio.play().catch((e) => this.report('som: play() recusado: ' + e.name));
  }

  /** The TV is waiting for sound (not a pause from the phone). */
  buffering(): boolean {
    return !!this.run && !this.userPaused && (this.run.waiting || this.audio.paused);
  }

  /** Server time at which the Soloist played the sound coming out of the TV now. */
  audibleWall(): number | null {
    const my = this.run;
    if (!my || !my.started) return null;
    const ct = this.audio.currentTime;
    for (let i = my.map.length - 1; i >= 0; i--) {
      const m = my.map[i];
      if (ct >= m.t0 && ct < m.t1 + 0.05) return m.wall + (ct - m.t0) * 1000;
    }
    return null;
  }
}
