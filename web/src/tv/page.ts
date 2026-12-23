// The page area: the saved site, the custom HTML of the container, or the start screen. The page
// never talks to the player: if it hangs or falls, the music goes on.
import type { Settings, Status } from '../shared/types';

export type PageKind = 'site' | 'html' | 'start';

export interface StartScreen {
  focus(): void;
  destroy(): void;
  handleKey(e: KeyboardEvent): boolean;
}

/**
 * Where the TV opens the site: straight from it, or, with "Esticar o site", through Playline on
 * its own port (another origin than the player's), which adds the stretching to the page.
 */
export function siteSrc(s: Pick<Settings, 'siteUrl' | 'stretch' | 'stretchPort'>, here: Pick<Location, 'protocol' | 'hostname'>): string {
  if (!s.stretch || !s.stretchPort) return s.siteUrl;
  let u: URL;
  try {
    u = new URL(s.siteUrl);
  } catch {
    return s.siteUrl;
  }
  const host = here.hostname.includes(':') ? `[${here.hostname}]` : here.hostname;
  return `${here.protocol}//${host}:${s.stretchPort}${u.pathname}${u.search}${u.hash}`;
}

export class PageView {
  private srcKey = '';
  private frame: HTMLIFrameElement | null = null;
  private start: StartScreen | null = null;
  private loading = false;
  kind: PageKind = 'start';
  interactive = false;

  constructor(
    private el: HTMLElement,
    private getStatus: () => Status | null,
  ) {}

  apply(s: Settings): void {
    let kind: PageKind = 'start';
    let src = '';
    if (s.page === 'site' && s.siteUrl) {
      kind = 'site';
      src = siteSrc(s, location);
    } else if (s.page === 'html' && s.hasHTML) {
      kind = 'html';
      src = '/page';
    }
    this.kind = kind;
    this.interactive = kind === 'start' || s.interactive;
    const key = kind + '|' + src;
    if (key !== this.srcKey) {
      this.srcKey = key;
      this.clear();
      if (kind === 'start') this.mountStart();
      else this.mountFrame(kind, src);
    }
    if (this.frame) this.setInteractive(this.frame, s.interactive);
  }

  private clear(): void {
    if (this.start) {
      this.start.destroy();
      this.start = null;
    }
    this.frame = null;
    this.el.textContent = '';
  }

  private mountFrame(kind: PageKind, src: string): void {
    const f = document.createElement('iframe');
    f.referrerPolicy = 'no-referrer';
    f.setAttribute('allow', 'autoplay; fullscreen; encrypted-media');
    // The site keeps its own origin (its logins work) but can never navigate the TV page away.
    // The custom HTML gets no origin at all: it cannot reach the player, its cookies or the API.
    f.setAttribute('sandbox', kind === 'html' ? 'allow-scripts' : 'allow-scripts allow-same-origin allow-forms allow-presentation');
    f.src = src;
    f.title = kind === 'html' ? 'Página personalizada' : 'Site';
    this.el.appendChild(f);
    this.frame = f;
  }

  private setInteractive(f: HTMLIFrameElement, on: boolean): void {
    f.classList.toggle('still', !on);
    f.tabIndex = on ? 0 : -1;
    if (on) f.removeAttribute('inert');
    else f.setAttribute('inert', '');
  }

  private async mountStart(): Promise<void> {
    if (this.loading) return;
    this.loading = true;
    try {
      const m = await import('../start/start');
      if (this.kind !== 'start' || this.start) return;
      this.start = m.mountStart(this.el, this.getStatus);
    } finally {
      this.loading = false;
    }
  }

  /** Gives the remote to the page (start screen field, or the interactive iframe). */
  focus(): void {
    if (this.start) this.start.focus();
    else if (this.frame && this.interactive) this.frame.focus();
  }

  /** Keys for the start screen; returns true when handled. */
  handleKey(e: KeyboardEvent): boolean {
    return this.start ? this.start.handleKey(e) : false;
  }
}
