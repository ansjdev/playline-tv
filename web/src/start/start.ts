// Start screen, when no site was chosen yet: search Google or type an address. Suggestions come
// from Google's autocomplete (through the server), which already includes sites ("netflix" ->
// netflix.com). Choosing a site checks that it can be shown inside another page, asks for the
// admin password and saves it; the TV then shows the site.
import './start.css';
import { ApiError, get, post } from '../shared/api';
import { backCloses, keyOf } from '../shared/keys';
import type { Status, Suggestion } from '../shared/types';
import { pinPad, type PinPad } from '../admin/pin';
import type { StartScreen } from '../tv/page';

function h<K extends keyof HTMLElementTagNameMap>(tag: K, cls = '', text = ''): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag);
  if (cls) el.className = cls;
  if (text) el.textContent = text;
  return el;
}

interface Item {
  kind: 'site' | 'search' | 'google';
  text: string;
  url?: string;
}

export function mountStart(host: HTMLElement, getStatus: () => Status | null): StartScreen {
  const el = h('div', 'start');
  host.appendChild(el);

  // ---- search view ----
  const home = h('div', 'start-home');
  const logo = h('div', 'start-logo', 'Playline');
  const form = h('form', 'start-form');
  const input = h('input', 'start-input');
  input.type = 'text';
  input.inputMode = 'search';
  input.autocomplete = 'off';
  input.spellcheck = false;
  input.placeholder = 'Pesquise no Google ou digite um endereço';
  input.setAttribute('aria-label', 'Pesquise no Google ou digite um endereço');
  form.appendChild(input);
  const list = h('ul', 'start-list');
  list.setAttribute('role', 'listbox');
  const note = h('div', 'start-note');
  note.setAttribute('role', 'status');
  const hint = h('div', 'start-hint', 'O site escolhido fica salvo. Para trocar depois: Ajustes → Trocar site.');
  home.append(logo, form, list, note, hint);
  el.appendChild(home);

  let items: Item[] = [];
  let index = -1; // -1 = the input
  let timer = 0;
  let seq = 0;
  let mode: 'home' | 'google' | 'pin' = 'home';
  let pin: PinPad | null = null;
  let pendingUrl = '';
  let releaseBack: (() => void) | null = null;

  const say = (t: string, bad = false) => {
    note.textContent = t;
    note.classList.toggle('bad', bad);
  };

  function renderList(): void {
    list.textContent = '';
    items.forEach((it, i) => {
      const li = h('li', 'start-item ' + it.kind);
      li.setAttribute('role', 'option');
      li.appendChild(h('span', 'icon', it.kind === 'site' ? '↗' : it.kind === 'google' ? 'G' : '⌕'));
      li.appendChild(h('span', 'label', it.text));
      if (it.kind === 'site') li.appendChild(h('span', 'tag', 'Abrir site'));
      li.onclick = () => choose(i);
      list.appendChild(li);
    });
    mark();
  }

  function mark(): void {
    Array.prototype.forEach.call(list.children, (li: HTMLElement, i: number) => li.classList.toggle('focus', i === index));
    input.classList.toggle('focus', index === -1);
    const cur = list.children[index] as HTMLElement | undefined;
    if (cur) cur.scrollIntoView({ block: 'nearest' });
  }

  async function suggest(q: string): Promise<void> {
    const my = ++seq;
    if (!q.trim()) {
      items = [];
      index = -1;
      return renderList();
    }
    try {
      const r = await get<{ items: Suggestion[]; google: string }>('/api/suggest?q=' + encodeURIComponent(q));
      if (my !== seq) return;
      items = r.items.map((s) => ({ kind: s.kind, text: s.kind === 'site' ? s.label || s.text : s.text, url: s.url }));
      items.push({ kind: 'google', text: `Ver resultados no Google para “${q.trim()}”`, url: r.google });
    } catch {
      if (my !== seq) return;
      items = [{ kind: 'google', text: `Ver resultados no Google para “${q.trim()}”`, url: 'https://www.google.com/search?igu=1&q=' + encodeURIComponent(q.trim()) }];
    }
    if (index >= items.length) index = items.length - 1;
    renderList();
  }

  input.addEventListener('input', () => {
    clearTimeout(timer);
    say('');
    timer = window.setTimeout(() => suggest(input.value), 220);
  });
  form.onsubmit = (e) => {
    e.preventDefault();
    if (index >= 0) return choose(index);
    // Enter on the input: the first site if any, else Google
    const first = items.findIndex((i) => i.kind === 'site');
    if (first >= 0) choose(first);
    else if (input.value.trim()) {
      suggest(input.value).then(() => choose(items.findIndex((i) => i.kind === 'site') >= 0 ? items.findIndex((i) => i.kind === 'site') : items.length - 1));
    }
  };

  function choose(i: number): void {
    const it = items[i];
    if (!it) return;
    if (it.kind === 'site' && it.url) checkAndSave(it.url);
    else if (it.kind === 'google' && it.url) openGoogle(it.url);
    else if (it.kind === 'search') openGoogle('https://www.google.com/search?igu=1&q=' + encodeURIComponent(it.text));
  }

  // ---- Google results inside the screen ----
  const google = h('div', 'start-google');
  const bar = h('form', 'start-gbar');
  const back = h('button', 'start-back', '← Voltar');
  back.type = 'button';
  const fixLabel = h('label', 'start-fixlabel', 'Achou? Digite o endereço pra fixar:');
  const fix = h('input', 'start-fix');
  fix.type = 'text';
  fix.inputMode = 'url';
  fix.autocomplete = 'off';
  fix.spellcheck = false;
  fix.placeholder = 'exemplo.com';
  fix.id = 'start-fix';
  fixLabel.htmlFor = 'start-fix';
  const fixBtn = h('button', 'start-fixbtn', 'Fixar');
  fixBtn.type = 'submit';
  bar.append(back, fixLabel, fix, fixBtn);
  const gframe = h('iframe', 'start-gframe');
  gframe.setAttribute('sandbox', 'allow-scripts allow-same-origin allow-forms');
  gframe.referrerPolicy = 'no-referrer';
  gframe.title = 'Resultados do Google';
  google.append(bar, gframe);

  function openGoogle(url: string): void {
    mode = 'google';
    gframe.src = url;
    swap(el, google);
    releaseBack = backCloses(closeGoogle);
    fix.focus();
  }
  function closeGoogle(): void {
    releaseBack = null;
    mode = 'home';
    gframe.src = 'about:blank';
    swap(el, home);
    input.focus();
  }
  back.onclick = () => (releaseBack ? releaseBack() : closeGoogle());
  bar.onsubmit = (e) => {
    e.preventDefault();
    if (fix.value.trim()) checkAndSave(fix.value.trim());
  };

  // ---- save: check, password, save ----
  async function checkAndSave(url: string): Promise<void> {
    say('Conferindo se o site pode aparecer aqui…');
    let c: { ok: boolean; url: string; reason?: string };
    try {
      c = await get('/api/check-site?url=' + encodeURIComponent(url));
    } catch (e) {
      return say((e as Error).message, true);
    }
    if (!c.ok) {
      if (mode === 'google') closeGoogle();
      return say(`${hostOf(url)}: ${c.reason || 'esse site não deixa ser exibido aqui'}. Escolha outro.`, true);
    }
    pendingUrl = c.url;
    try {
      const s = await get<{ loggedIn: boolean }>('/api/admin/status');
      if (s.loggedIn) return save();
    } catch {
      /* ask the password */
    }
    askPin();
  }

  function askPin(): void {
    if (releaseBack) {
      const r = releaseBack;
      releaseBack = null;
      r();
    }
    mode = 'pin';
    const wrap = h('div', 'start-pin');
    wrap.appendChild(h('div', 'start-pin-site', 'Salvar ' + hostOf(pendingUrl) + ' como a página da TV'));
    pin = pinPad('Digite a senha do admin', save);
    wrap.appendChild(pin.el);
    const cancel = h('button', 'start-back', 'Cancelar');
    cancel.type = 'button';
    cancel.onclick = () => {
      pin = null;
      mode = 'home';
      swap(el, home);
      input.focus();
    };
    wrap.appendChild(cancel);
    swap(el, wrap);
    releaseBack = backCloses(() => cancel.click());
    pin.focus();
  }

  async function save(): Promise<void> {
    try {
      await post('/api/admin/settings', { page: 'site', siteUrl: pendingUrl });
      if (releaseBack) {
        const r = releaseBack;
        releaseBack = null;
        r();
      }
      say('Salvo!');
      // the server announces the new settings and the TV swaps this screen for the site
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return askPin();
      pin = null;
      mode = 'home';
      swap(el, home);
      say((e as Error).message, true);
    }
  }

  const st = getStatus();
  if (st && st.address) hint.textContent += ' No celular: ' + st.address + '/admin';

  return {
    focus() {
      if (mode === 'pin' && pin) pin.focus();
      else if (mode === 'google') fix.focus();
      else input.focus();
    },
    destroy() {
      if (releaseBack) releaseBack();
      el.remove();
    },
    handleKey(e) {
      if (mode === 'pin') return pin ? pin.handleKey(e) : false;
      const k = keyOf(e);
      if (mode === 'google') return false; // the fields and the results page take the keys
      if (k === 'down' && index < items.length - 1) {
        e.preventDefault();
        index++;
        if (index === 0) input.blur();
        mark();
        return true;
      }
      if (k === 'up' && index >= 0) {
        e.preventDefault();
        index--;
        if (index === -1) input.focus();
        mark();
        return true;
      }
      if (k === 'ok' && index >= 0) {
        e.preventDefault();
        choose(index);
        return true;
      }
      if (index === -1 && document.activeElement !== input && k && k !== 'back') {
        input.focus();
        return true;
      }
      return index === -1; // typing in the field
    },
  };
}

// replaceChildren is too new for older TV browsers
function swap(parent: HTMLElement, child: HTMLElement): void {
  parent.textContent = '';
  parent.appendChild(child);
}

function hostOf(url: string): string {
  try {
    return new URL(/^https?:\/\//.test(url) ? url : 'https://' + url).host.replace(/^www\./, '');
  } catch {
    return url;
  }
}
