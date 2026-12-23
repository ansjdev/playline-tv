// The bar's DOM. Every setter only touches the page when the value really changed, so the TV
// repaints as little as possible.
import type { LyricLine, RGB, Settings, Status, Track } from '../shared/types';
import { css } from './colors';
import { lineAt } from './lyrics';
import { fmt } from './timeline';

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const BLANK = 'data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw==';

function setText(el: HTMLElement, v: string): void {
  if (el.textContent !== v) el.textContent = v;
}

/** Small stable hash for cache-busting image URLs. */
export function hash(s: string): string {
  let h = 0;
  for (let i = 0; i < s.length; i++) h = (Math.imul(31, h) + s.charCodeAt(i)) | 0;
  return (h >>> 0).toString(36);
}

export class BarView {
  readonly bar = $('bar');
  private title = $('title');
  private artist = $('artist');
  private who = $('who');
  private nextName = $('nextName');
  private nextArtist = $('nextArtist');
  private nextArt = $<HTMLImageElement>('nextArt');
  private art = $<HTMLImageElement>('art');
  private status = $('status');
  private tCur = $('tCur');
  private tDur = $('tDur');
  private fill = $('fill');
  private knob = $('knob');
  private howtoSub = $('howtoSub');
  private jam = $('jam');
  private addJam = $('addJam');
  private qr = $<HTMLImageElement>('qr');
  private qrAdd = $<HTMLImageElement>('qrAdd');
  private jamText = $('jamText');
  private lyrBoxes = [$('lyrL'), $('lyrR')];
  private lyrKey = '';
  private progKey = '';
  private howtoKey = '';

  connected(on: boolean, active: boolean): void {
    this.bar.classList.toggle('off', !on);
    setText(this.who, !on ? '' : active ? 'Conectado no Spotify' : 'Conectado (tocando em outro aparelho)');
  }

  track(t: Track | null, connected: boolean): void {
    setText(this.title, t?.name || (connected ? 'Nada tocando' : 'Ninguém conectado'));
    setText(this.artist, t?.artists || '—');
    const img = t?.cover || BLANK;
    if (this.art.getAttribute('src') !== img) this.art.src = img;
  }

  /** "A seguir": takes the place of the right lyrics column (or a card in the side column). */
  upNext(t: Track | null): void {
    this.bar.classList.toggle('has-next', !!t);
    if (!t) return;
    setText(this.nextName, t.name);
    setText(this.nextArtist, t.artists || '');
    const img = t.cover || BLANK;
    if (this.nextArt.getAttribute('src') !== img) this.nextArt.src = img;
    this.nextArt.classList.toggle('none', !t.cover); // the queue may not have the cover yet
  }

  playing(on: boolean): void {
    this.bar.classList.toggle('playing', on);
  }

  statusText(s: string): void {
    setText(this.status, s);
  }

  progress(pos: number, dur: number): void {
    const p = dur > 0 ? Math.max(0, Math.min(1, pos / dur)) : 0;
    const key = p.toFixed(4) + fmt(pos) + fmt(dur);
    if (key === this.progKey) return;
    this.progKey = key;
    this.fill.style.transform = `scaleX(${p.toFixed(4)})`;
    this.knob.style.transform = `translateX(${(p * 100).toFixed(2)}%)`;
    setText(this.tCur, dur > 0 ? fmt(Math.min(pos, dur)) : '0:00');
    setText(this.tDur, dur > 0 ? fmt(dur) : '0:00');
  }

  howto(st: Status | null): void {
    const key = st ? st.problem + '|' + st.deviceName : '';
    if (key === this.howtoKey) return;
    this.howtoKey = key;
    this.howtoSub.textContent = '';
    const b = document.createElement('b');
    if (st && st.problem) {
      b.textContent = st.problem;
      this.howtoSub.appendChild(b);
      return;
    }
    b.textContent = '“' + (st ? st.deviceName : 'Playline') + '”';
    this.howtoSub.append('No Spotify: ícone de aparelhos → ', b);
  }

  colors(c: RGB[]): void {
    this.bar.style.setProperty('--c1', css(c[0]));
    this.bar.style.setProperty('--c2', css(c[1]));
    this.bar.style.setProperty('--c3', css(c[2]));
  }

  jamQR(s: Settings, address: string): void {
    const show = s.jam && s.mode === 'full';
    const link = show ? s.jamLink : '';
    this.jam.classList.toggle('on', !!link);
    this.addJam.classList.toggle('on', show && !link && !!address);
    if (link) {
      const src = '/api/jam.svg?v=' + hash(link);
      if (this.qr.getAttribute('src') !== src) this.qr.src = src;
      setText(this.jamText, link.replace(/^https?:\/\//, ''));
    } else if (show && address) {
      const src = '/api/jampage.svg?v=' + hash(address);
      if (this.qrAdd.getAttribute('src') !== src) this.qrAdd.src = src;
    }
  }

  lyrics(uri: string, lines: LyricLine[] | null, pos: number): void {
    const has = !!(lines && lines.length);
    this.bar.classList.toggle('has-lyr', has);
    if (!has) {
      this.lyrKey = '';
      return;
    }
    const i = lineAt(lines!, pos);
    const key = uri + ':' + i;
    if (key === this.lyrKey) return;
    this.lyrKey = key;
    const cur = i >= 0 && lines![i].text ? lines![i].text : '♪';
    const nxt = (lines![i + 1] && lines![i + 1].text) || '';
    for (const el of this.lyrBoxes) {
      (el.querySelector('.cur') as HTMLElement).textContent = cur;
      (el.querySelector('.nxt') as HTMLElement).textContent = nxt;
      el.classList.remove('in');
      void el.offsetWidth; // restart the fade-in
      el.classList.add('in');
    }
  }
}
