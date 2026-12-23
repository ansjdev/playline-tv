// The settings panel: the /admin page and the "Ajustes" overlay on the TV are this same panel.
// One setting per row, big letters, visible focus. Remote: ↑↓ pick the row, ←→ change the value,
// OK confirms, Back closes. Every change is saved at once and reaches the TV in under a second.
import './admin.css';
import { ApiError, get, post } from '../shared/api';
import { backCloses, keyOf } from '../shared/keys';
import type { Settings, Status } from '../shared/types';
import { pinPad, type PinPad } from './pin';
import { type Choice, cycle, IDLE, label, MODES, ON_OFF, pageChoices, POSITIONS, sizeChoices, step, YES_NO } from './rows';

export interface PanelOptions {
  overlay: boolean; // over the TV player (music keeps playing) or the /admin page
  mount?: HTMLElement;
  onClose?: () => void;
}

export interface PanelHandle {
  update(s: Settings): void;
  status(s: Status): void;
}

interface AdminStatus {
  loggedIn: boolean;
  settings?: Settings;
  status?: Status;
  playback?: { connected: boolean; playing: boolean; track?: string; artists?: string };
}

type Patch = Partial<Settings>;

interface ChoiceRow {
  kind: 'choice';
  label: string;
  choices: (s: Settings) => Choice<any>[];
  value: (s: Settings) => any;
  patch: (v: any) => Patch;
  ordered?: boolean;
  hidden?: (s: Settings) => boolean;
  hint?: string;
}
interface TextRow {
  kind: 'text';
  label: string;
  value: (s: Settings) => string;
  placeholder: string;
  save: (v: string) => Promise<void>;
  hidden?: (s: Settings) => boolean;
}
interface ButtonsRow {
  kind: 'buttons';
  items: { label: string; confirm?: string; action: () => Promise<void> | void; hidden?: () => boolean }[];
}
type Row = ChoiceRow | TextRow | ButtonsRow;

function h<K extends keyof HTMLElementTagNameMap>(tag: K, cls = '', text = ''): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag);
  if (cls) el.className = cls;
  if (text) el.textContent = text;
  return el;
}

export function openPanel(o: PanelOptions): PanelHandle {
  const root = h('div', 'panel' + (o.overlay ? ' overlay' : ''));
  root.setAttribute('role', o.overlay ? 'dialog' : 'main');
  root.setAttribute('aria-label', 'Ajustes do Playline');
  const box = h('div', 'panel-box');
  root.appendChild(box);
  (o.mount || document.body).appendChild(root);

  let settings: Settings | null = null;
  let status: Status | null = null;
  let playback: AdminStatus['playback'];
  let pin: PinPad | null = null;
  let rows: Row[] = [];
  let rowEls: HTMLElement[] = [];
  let index = 0;
  let sub = 0; // focused button inside a buttons row
  let armed = ''; // button waiting for a second press to confirm
  let toast: HTMLElement;
  let statusEl: HTMLElement;
  let sizeTimer = 0;
  let closed = false;

  const releaseBack = o.overlay ? backCloses(() => close(true)) : () => {};

  function close(fromBack = false): void {
    if (closed) return;
    closed = true;
    removeEventListener('keydown', onKey, true);
    if (!fromBack) releaseBack();
    root.remove();
    o.onClose?.();
  }

  const say = (t: string, bad = false) => {
    if (!toast) return;
    toast.textContent = t;
    toast.classList.toggle('bad', bad);
  };

  async function save(patch: Patch): Promise<void> {
    try {
      const r = await post<{ settings: Settings }>('/api/admin/settings', patch);
      settings = r.settings;
      say('Salvo. A TV já mudou.');
      refresh();
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return showLogin();
      say((e as Error).message, true);
      refresh();
    }
  }

  async function saveSite(text: string): Promise<void> {
    const v = text.trim();
    if (!v) return;
    say('Conferindo o site…');
    try {
      const c = await get<{ ok: boolean; url: string; reason?: string }>('/api/check-site?url=' + encodeURIComponent(v));
      if (!c.ok) return say(c.reason ? 'Não dá: ' + c.reason + '.' : 'Esse site não pode ser exibido.', true);
      await save({ page: 'site', siteUrl: c.url });
      if (c.reason) say('Salvo (' + c.reason + ').');
    } catch (e) {
      say((e as Error).message, true);
    }
  }

  function defineRows(): Row[] {
    return [
      {
        kind: 'choice',
        label: 'Página',
        choices: pageChoices,
        value: (s) => s.page,
        patch: (v) => ({ page: v }),
        hint: 'O que aparece na tela',
      },
      {
        kind: 'text',
        label: 'Endereço do site',
        value: (s) => s.siteUrl,
        placeholder: 'exemplo.com',
        save: saveSite,
      },
      {
        kind: 'choice',
        label: 'Página interativa',
        choices: () => YES_NO,
        value: (s) => s.interactive,
        patch: (v) => ({ interactive: v }),
        hidden: (s) => s.page === '',
        hint: 'Sim: dá pra clicar e navegar no site',
      },
      {
        kind: 'choice',
        label: 'Esticar o site',
        choices: () => YES_NO,
        value: (s) => s.stretch,
        patch: (v) => ({ stretch: v }),
        hidden: (s) => s.page !== 'site',
        hint: 'Sim: um site de tamanho fixo ocupa a área toda, sem distorcer',
      },
      { kind: 'choice', label: 'Posição do player', choices: () => POSITIONS, value: (s) => s.position, patch: (v) => ({ position: v }) },
      { kind: 'choice', label: 'Modo do player', choices: () => MODES, value: (s) => s.mode, patch: (v) => ({ mode: v }) },
      {
        kind: 'choice',
        label: 'Tamanho',
        choices: sizeChoices,
        value: (s) => s.effectiveSize,
        patch: (v) => ({ size: v }),
        ordered: true,
        hidden: (s) => s.mode === 'hidden',
      },
      {
        kind: 'choice',
        label: 'Letra',
        choices: () => ON_OFF,
        value: (s) => s.lyrics,
        patch: (v) => ({ lyrics: v }),
        // the thin rail (one line on the side) has no room for lyrics
        hidden: (s) => s.mode === 'hidden' || (s.mode === 'inline' && (s.position === 'left' || s.position === 'right')),
      },
      {
        kind: 'choice',
        label: 'A seguir',
        choices: () => ON_OFF,
        value: (s) => s.upNext,
        patch: (v) => ({ upNext: v }),
        hidden: (s) => s.mode === 'hidden',
        hint: 'A próxima música da fila, no lugar da letra da direita',
      },
      { kind: 'choice', label: 'Jam', choices: () => ON_OFF, value: (s) => s.jam, patch: (v) => ({ jam: v }) },
      {
        kind: 'text',
        label: 'Link da Jam',
        value: (s) => s.jamLink,
        placeholder: 'https://spotify.link/…',
        save: (v) => save({ jamLink: v.trim() }),
        hidden: (s) => !s.jam,
      },
      { kind: 'choice', label: 'Liberar parado após', choices: () => IDLE, value: (s) => s.idleReleaseMin, patch: (v) => ({ idleReleaseMin: v }) },
      {
        kind: 'buttons',
        items: [
          {
            label: 'Desconectar',
            action: async () => {
              await post('/api/disconnect');
              say('Aparelho liberado para o próximo.');
            },
          },
          {
            label: 'Trocar site',
            confirm: 'Apagar o link e voltar pra tela inicial?',
            hidden: () => !settings || !settings.siteUrl,
            action: () => save({ page: '', siteUrl: '' }),
          },
          {
            label: 'Renovar o Soloist',
            confirm: 'A música para por alguns segundos. Renovar?',
            action: async () => {
              await post('/api/admin/renew');
              say('Baixando o Soloist novo do Spotify…');
            },
          },
          {
            label: 'Sair',
            action: async () => {
              await post('/api/admin/logout');
              showLogin();
            },
          },
          ...(o.overlay ? [{ label: 'Fechar', action: () => close() }] : []),
        ],
      },
    ];
  }

  function visible(r: Row): boolean {
    if (!settings) return false;
    if (r.kind === 'buttons') return true;
    return !r.hidden || !r.hidden(settings);
  }

  function buttonItems(r: ButtonsRow) {
    return r.items.filter((b) => !b.hidden || !b.hidden());
  }

  function renderStatus(): void {
    if (!statusEl) return;
    statusEl.textContent = '';
    const line = (t: string, cls = '') => statusEl.appendChild(h('div', 'st-line ' + cls, t));
    if (playback && playback.connected) {
      line(playback.track ? (playback.playing ? 'Tocando: ' : 'Pausado: ') + playback.track + (playback.artists ? ' — ' + playback.artists : '') : 'Conectado, nada tocando');
    } else line('Ninguém conectado');
    if (status) {
      line(`Aparelho “${status.deviceName}” · Playline ${status.version}` + (status.address ? ' · ' + status.address : ''));
      if (status.problem) line(status.problem, 'bad');
      else if (status.daysLeft >= 0) line(`Soloist: expira em ${status.daysLeft} dia${status.daysLeft === 1 ? '' : 's'} (renova sozinho)`);
      if (status.renewError) line('Renovação falhou: ' + status.renewError, 'bad');
      for (const n of status.notes || []) line('⚠ ' + n, 'warn');
    }
  }

  function renderRows(): void {
    box.textContent = '';
    pin = null;
    const head = h('div', 'panel-head');
    head.appendChild(h('h1', '', 'Ajustes'));
    head.appendChild(h('div', 'panel-help', o.overlay ? '↑↓ escolhe · ←→ muda · OK confirma · Voltar fecha' : 'Muda na hora na TV, sem parar a música'));
    box.appendChild(head);
    const list = h('div', 'rows');
    box.appendChild(list);
    rows = defineRows().filter(visible);
    rowEls = rows.map((r, i) => {
      const el = h('div', 'row ' + r.kind);
      if (r.kind !== 'buttons') {
        const lab = h('div', 'row-label', r.label);
        el.appendChild(lab);
      }
      if (r.kind === 'choice') {
        const prev = h('button', 'arrow', '◀');
        const val = h('div', 'row-value');
        const next = h('button', 'arrow', '▶');
        prev.type = next.type = 'button';
        prev.tabIndex = next.tabIndex = -1;
        prev.setAttribute('aria-label', 'Anterior');
        next.setAttribute('aria-label', 'Próximo');
        prev.onclick = () => {
          index = i;
          change(-1);
        };
        next.onclick = () => {
          index = i;
          change(1);
        };
        el.append(prev, val, next);
        el.tabIndex = 0;
        el.onclick = (e) => {
          if (e.target === el || (e.target as HTMLElement).classList.contains('row-value')) {
            index = i;
            focusRow();
          }
        };
      } else if (r.kind === 'text') {
        const form = h('form', 'row-form');
        const input = h('input', 'row-input');
        input.type = 'text';
        input.inputMode = 'url';
        input.autocomplete = 'off';
        input.spellcheck = false;
        input.placeholder = r.placeholder;
        const ok = h('button', 'small', 'Salvar');
        ok.type = 'submit';
        form.append(input, ok);
        form.onsubmit = (e) => {
          e.preventDefault();
          r.save(input.value);
        };
        input.onfocus = () => {
          index = i;
          mark();
        };
        el.appendChild(form);
      } else {
        const items = buttonItems(r);
        items.forEach((b, j) => {
          const btn = h('button', 'action', b.label);
          btn.type = 'button';
          btn.onclick = () => {
            index = i;
            sub = j;
            pressButton(r);
          };
          el.appendChild(btn);
        });
      }
      list.appendChild(el);
      return el;
    });
    toast = h('div', 'toast');
    toast.setAttribute('role', 'status');
    box.appendChild(toast);
    statusEl = h('div', 'panel-status');
    box.appendChild(statusEl);
    renderStatus();
    refresh();
    index = Math.min(index, rows.length - 1);
    focusRow();
  }

  /** Updates the values shown, rebuilding only when the set of rows changed. */
  function refresh(): void {
    if (!settings) return;
    const want = defineRows().filter(visible);
    const sameShape =
      want.length === rows.length &&
      want.every((r, i) => r.kind === rows[i].kind && (r.kind === 'buttons' || (r as ChoiceRow).label === (rows[i] as ChoiceRow).label)) &&
      want.every((r, i) => r.kind !== 'buttons' || buttonItems(r).length === (rowEls[i] ? rowEls[i].children.length : -1));
    if (!sameShape) return renderRows();
    rows.forEach((r, i) => {
      const el = rowEls[i];
      if (r.kind === 'choice') {
        const list = r.choices(settings!);
        const v = r.value(settings!);
        (el.querySelector('.row-value') as HTMLElement).textContent = label(list, v);
        el.classList.toggle('single', list.length < 2);
      } else if (r.kind === 'text') {
        const input = el.querySelector('input') as HTMLInputElement;
        if (document.activeElement !== input) input.value = r.value(settings!);
      }
    });
  }

  function mark(): void {
    rowEls.forEach((el, i) => el.classList.toggle('focus', i === index));
  }

  function focusRow(): void {
    mark();
    const r = rows[index];
    const el = rowEls[index];
    if (!r || !el) return;
    if (r.kind === 'buttons') {
      const btns = el.querySelectorAll('button');
      sub = Math.max(0, Math.min(btns.length - 1, sub));
      (btns[sub] as HTMLElement).focus();
    } else if (r.kind === 'text') {
      el.tabIndex = -1;
      el.focus();
    } else el.focus();
    el.scrollIntoView({ block: 'nearest' });
  }

  function change(d: number): void {
    const r = rows[index];
    if (!settings || !r || r.kind !== 'choice') return;
    const list = r.choices(settings);
    if (list.length < 2) return;
    const cur = r.value(settings);
    const v = r.ordered ? step(list, cur, d) : cycle(list, cur, d);
    if (v === cur) return;
    if (r.label === 'Tamanho') {
      // optimistic, saved after the arrows stop
      settings = { ...settings, size: v, effectiveSize: v };
      refresh();
      clearTimeout(sizeTimer);
      sizeTimer = window.setTimeout(() => {
        sizeTimer = 0;
        save(r.patch(v));
      }, 350);
      return;
    }
    save(r.patch(v));
  }

  async function pressButton(r: ButtonsRow): Promise<void> {
    const items = buttonItems(r);
    const b = items[sub];
    if (!b) return;
    if (b.confirm && armed !== b.label) {
      armed = b.label;
      say(b.confirm + ' Aperte de novo para confirmar.');
      return;
    }
    armed = '';
    try {
      await b.action();
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return showLogin();
      say((e as Error).message, true);
    }
  }

  function onKey(e: KeyboardEvent): void {
    if (closed) return;
    if (pin) {
      if (pin.handleKey(e)) return;
      if (keyOf(e) === 'back' && o.overlay) {
        e.preventDefault();
        close();
      }
      return;
    }
    const k = keyOf(e);
    if (!k) return;
    const r = rows[index];
    const inInput = document.activeElement instanceof HTMLInputElement;
    if (inInput && (k === 'left' || k === 'right' || k === 'digit' || k === 'erase' || k === 'ok')) return; // typing
    if (k === 'back') {
      e.preventDefault();
      if (inInput) return focusRow();
      if (o.overlay) close();
      return;
    }
    if (k === 'up' || k === 'down') {
      e.preventDefault();
      armed = '';
      index = Math.max(0, Math.min(rows.length - 1, index + (k === 'up' ? -1 : 1)));
      focusRow();
      return;
    }
    if (!r) return;
    if (r.kind === 'choice' && (k === 'left' || k === 'right' || k === 'ok')) {
      e.preventDefault();
      change(k === 'left' ? -1 : 1);
    } else if (r.kind === 'text' && k === 'ok') {
      e.preventDefault();
      (rowEls[index].querySelector('input') as HTMLInputElement).focus();
    } else if (r.kind === 'buttons' && (k === 'left' || k === 'right')) {
      e.preventDefault();
      armed = '';
      sub += k === 'left' ? -1 : 1;
      focusRow();
    } else if (r.kind === 'buttons' && k === 'ok') {
      e.preventDefault();
      pressButton(r);
    }
  }
  addEventListener('keydown', onKey, true);

  function showLogin(): void {
    settings = null;
    box.textContent = '';
    const head = h('div', 'panel-head');
    head.appendChild(h('h1', '', 'Ajustes'));
    box.appendChild(head);
    pin = pinPad('Digite a senha do admin', load);
    box.appendChild(pin.el);
    if (o.overlay) {
      const back = h('button', 'action ghost', 'Fechar');
      back.type = 'button';
      back.onclick = () => close();
      box.appendChild(back);
    }
    pin.focus();
  }

  async function load(): Promise<void> {
    try {
      const s = await get<AdminStatus>('/api/admin/status');
      if (!s.loggedIn || !s.settings) return showLogin();
      settings = s.settings;
      status = s.status || null;
      playback = s.playback;
      index = 0;
      renderRows();
    } catch {
      box.textContent = '';
      box.appendChild(h('div', 'panel-error', 'Sem conexão com o Playline. Tentando de novo…'));
      setTimeout(load, 3000);
    }
  }
  load();

  // On the /admin page (phone/PC) keep the status fresh; the TV overlay is short-lived.
  if (!o.overlay) {
    window.setInterval(async () => {
      if (closed || pin || !settings || document.hidden) return;
      try {
        const s = await get<AdminStatus>('/api/admin/status');
        if (!s.loggedIn) return showLogin();
        playback = s.playback;
        status = s.status || status;
        renderStatus();
        if (s.settings && !sizeTimer && !(document.activeElement instanceof HTMLInputElement)) {
          settings = s.settings;
          refresh();
        }
      } catch {
        /* offline for a moment */
      }
    }, 5000);
  }

  return {
    update(s) {
      if (!settings || pin) return;
      settings = { ...s, size: sizeTimer ? settings.size : s.size };
      refresh();
    },
    status(s) {
      status = s;
      renderStatus();
    },
  };
}
