// Numeric password pad, made for the TV remote: digits type directly, arrows move on the pad,
// OK presses. Also works with touch and mouse.
import './pin.css';
import { ApiError, post } from '../shared/api';
import { keyOf } from '../shared/keys';

export interface PinPad {
  el: HTMLElement;
  focus(): void;
  handleKey(e: KeyboardEvent): boolean;
}

const KEYS = ['1', '2', '3', '4', '5', '6', '7', '8', '9', 'apagar', '0', 'entrar'];

function h<K extends keyof HTMLElementTagNameMap>(tag: K, cls = '', text = ''): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag);
  if (cls) el.className = cls;
  if (text) el.textContent = text;
  return el;
}

/** Builds the pad. onDone runs after a successful login. */
export function pinPad(title: string, onDone: () => void): PinPad {
  const el = h('div', 'pin');
  el.appendChild(h('div', 'pin-title', title));
  const dots = h('div', 'pin-dots');
  dots.setAttribute('aria-live', 'polite');
  el.appendChild(dots);
  const msg = h('div', 'pin-msg');
  msg.setAttribute('role', 'status');
  el.appendChild(msg);
  const grid = h('div', 'pin-grid');
  el.appendChild(grid);

  let value = '';
  let busy = false;
  let lockedUntil = 0;
  let index = 0;
  const buttons: HTMLButtonElement[] = [];

  const render = () => {
    dots.textContent = value ? '•'.repeat(value.length) : '····';
    dots.classList.toggle('empty', !value);
  };
  const say = (t: string, bad = true) => {
    msg.textContent = t;
    msg.classList.toggle('bad', bad);
  };

  const submit = async () => {
    if (busy || !value) return;
    if (Date.now() < lockedUntil) return say(`Espere ${Math.ceil((lockedUntil - Date.now()) / 1000)} s`);
    busy = true;
    say('Conferindo…', false);
    try {
      await post('/api/admin/login', { password: value });
      say('', false);
      onDone();
    } catch (e) {
      value = '';
      render();
      if (e instanceof ApiError && e.status === 429) {
        lockedUntil = Date.now() + Number(e.body.retryAfter || 60) * 1000;
        say(e.message);
      } else if (e instanceof ApiError && e.status === 401) {
        const left = Number(e.body.triesLeft || 0);
        say(left ? `Senha errada. Restam ${left} tentativa${left > 1 ? 's' : ''}.` : 'Senha errada.');
      } else say('Sem conexão com o Playline.');
    } finally {
      busy = false;
    }
  };

  const press = (k: string) => {
    if (k === 'apagar') value = value.slice(0, -1);
    else if (k === 'entrar') return submit();
    else if (value.length < 8) value += k;
    say('', false);
    render();
    if (value.length === 8) submit();
  };

  KEYS.forEach((k, i) => {
    const b = h('button', 'pin-key' + (k.length > 1 ? ' wide' : ''), k === 'apagar' ? '⌫' : k === 'entrar' ? 'Entrar' : k);
    b.type = 'button';
    if (k === 'apagar') b.setAttribute('aria-label', 'Apagar');
    b.onclick = () => {
      index = i;
      press(k);
    };
    grid.appendChild(b);
    buttons.push(b);
  });
  render();

  const move = (d: number) => {
    index = Math.max(0, Math.min(KEYS.length - 1, index + d));
    buttons[index].focus();
  };

  return {
    el,
    focus: () => buttons[index].focus(),
    handleKey(e) {
      const k = keyOf(e);
      if (!k) return false;
      if (k === 'digit' || k === 'erase') {
        press(k === 'digit' ? e.key : 'apagar');
        // typed with the remote's number keys: OK now means "Entrar"
        index = KEYS.length - 1;
        buttons[index].focus();
      }
      else if (k === 'up') move(-3);
      else if (k === 'down') move(3);
      else if (k === 'left') move(-1);
      else if (k === 'right') move(1);
      else if (k === 'ok') press(KEYS[index]);
      else return false;
      e.preventDefault();
      return true;
    },
  };
}
