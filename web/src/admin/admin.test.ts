import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Settings } from '../shared/types';
import { cycle, IDLE, label, MODES, pageChoices, POSITIONS, sizeChoices, step } from './rows';

const base: Settings = {
  page: '',
  siteUrl: '',
  interactive: false,
  position: 'bottom',
  mode: 'full',
  size: 0,
  lyrics: true,
  upNext: true,
  jam: true,
  jamLink: '',
  idleReleaseMin: 30,
  effectiveSize: 7.5,
  sizeMin: 7.5,
  sizeMax: 20,
  hasHTML: false,
  stretch: false,
  stretchPort: 8081,
};

describe('rows', () => {
  it('cycles with wrap-around both ways', () => {
    expect(cycle(POSITIONS, 'bottom', 1)).toBe('top');
    expect(cycle(POSITIONS, 'bottom', -1)).toBe('right');
    expect(cycle(MODES, 'hidden', 1)).toBe('full');
    expect(cycle(IDLE, 0, 1)).toBe(15);
  });

  it('size steps stop at the ends', () => {
    const list = sizeChoices(base);
    expect(list[0]).toEqual({ value: 7.5, label: '7,5 (mínimo)' });
    expect(list[list.length - 1].value).toBe(20);
    expect(step(list, 7.5, -1)).toBe(7.5);
    expect(step(list, 7.5, 1)).toBe(8);
    expect(step(list, 20, 1)).toBe(20);
  });

  it('page choices follow what exists', () => {
    expect(pageChoices(base)).toEqual([{ value: '', label: 'Tela inicial' }]);
    const both = pageChoices({ ...base, siteUrl: 'https://www.exemplo.com/x', hasHTML: true });
    expect(both.map((c) => c.value)).toEqual(['site', 'html']);
    expect(both[0].label).toBe('Site: exemplo.com');
  });

  it('labels', () => {
    expect(label(MODES, 'inline')).toBe('Uma linha');
    expect(label(IDLE, 0)).toBe('Nunca');
  });
});

describe('pin pad', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    document.body.textContent = '';
  });

  const key = (k: string) => new KeyboardEvent('keydown', { key: k, cancelable: true });

  it('remote digits type, then OK submits the password in the body', async () => {
    const calls: { url: string; body: string }[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init: RequestInit) => {
        calls.push({ url, body: String(init.body) });
        return new Response('{"ok":true}', { status: 200, headers: { 'content-type': 'application/json' } });
      }),
    );
    const { pinPad } = await import('./pin');
    const done = vi.fn();
    const pad = pinPad('Senha', done);
    document.body.appendChild(pad.el);
    for (const d of ['1', '2', '3', '4']) expect(pad.handleKey(key(d))).toBe(true);
    expect(pad.el.querySelector('.pin-dots')!.textContent).toBe('••••');
    // after typing with number keys the focus is on "Entrar"
    expect((document.activeElement as HTMLElement).textContent).toBe('Entrar');
    pad.handleKey(key('Enter'));
    await vi.waitFor(() => expect(done).toHaveBeenCalled());
    expect(calls[0].url).toBe('/api/admin/login');
    expect(JSON.parse(calls[0].body)).toEqual({ password: '1234' });
  });

  it('a wrong password clears the field and says how many tries are left', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response('{"error":"senha errada","triesLeft":3}', { status: 401, headers: { 'content-type': 'application/json' } })),
    );
    const { pinPad } = await import('./pin');
    const pad = pinPad('Senha', () => {});
    document.body.appendChild(pad.el);
    for (const d of ['9', '9', '9', '9']) pad.handleKey(key(d));
    pad.handleKey(key('Enter'));
    await vi.waitFor(() => expect(pad.el.querySelector('.pin-msg')!.textContent).toContain('Restam 3'));
    expect(pad.el.querySelector('.pin-dots')!.textContent).toBe('····');
  });

  it('arrows move on the pad without leaving it', async () => {
    const { pinPad } = await import('./pin');
    const pad = pinPad('Senha', () => {});
    document.body.appendChild(pad.el);
    pad.focus();
    pad.handleKey(key('ArrowUp'));
    expect((document.activeElement as HTMLElement).textContent).toBe('1');
    pad.handleKey(key('ArrowDown'));
    pad.handleKey(key('ArrowRight'));
    expect((document.activeElement as HTMLElement).textContent).toBe('5');
  });
});
