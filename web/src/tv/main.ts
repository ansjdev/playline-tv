// The TV page: the chosen page with the music bar. It stays light: the server does the heavy work
// (lyrics, colors, QR codes), updates arrive by SSE, the screen refreshes 4 times a second and the
// background moves on the GPU only.
import './tv.css';
import { diag, post } from '../shared/api';
import { keyOf } from '../shared/keys';
import type { Playback, RGB, Settings, Status } from '../shared/types';
import { ColorPicker } from './colors';
import { connect } from './events';
import { watchFps } from './fps';
import { applyLayout, showsLyrics } from './layout';
import { LivePlayer } from './live-player';
import { Lyrics } from './lyrics';
import { Mp3Player } from './mp3-player';
import { PageView } from './page';
import { Timeline, upNextOf } from './timeline';
import { BarView } from './view';

const $ = (id: string) => document.getElementById(id)!;
const body = document.body;
const root = document.documentElement;
const audio = $('audio') as HTMLAudioElement;

let status: Status | null = null;
let settings: Settings | null = null;
let live: Playback | null = null;
let skew = 0;
let bootVersion = '';
let started = false;
let lastDelay = 7000; // ms the TV is behind the Soloist, as last measured
let eco = false;

const view = new BarView();
const timeline = new Timeline();
const picker = new ColorPicker();
const lyrics = new Lyrics();
const colorsByUri = new Map<string, RGB[]>();
const page = new PageView($('page'), () => status);

let livePlayer: LivePlayer | null = null;
let mp3: Mp3Player | null = null;

// ---------- layout ----------
function applySettings(s: Settings): void {
  settings = s;
  applyLayout(s, body, root);
  page.apply(s);
  view.jamQR(s, status ? status.address : '');
  if (started && !panelOpen && document.activeElement === document.body) page.focus();
}

// ---------- sound ----------
const report = (m: string) => diag(m);
const player = () => livePlayer || mp3;

async function startAudio(): Promise<void> {
  if (LivePlayer.supported()) {
    const lp = new LivePlayer(report);
    try {
      await lp.start(audio);
      livePlayer = lp;
      report('som: tocando em pedaços');
      syncPause();
      return;
    } catch (e) {
      report('som: pedaços indisponível (' + (e as Error).message + '), usando o fluxo contínuo');
      lp.stop();
    }
  } else report('som: esta TV não toca em pedaços, usando o fluxo contínuo');
  mp3 = new Mp3Player(report);
  mp3.start(audio);
  syncPause();
}

/** Paused on the phone: the TV pauses NOW; resumed: it plays the reserve at once. */
function syncPause(): void {
  const p = player();
  if (!p || !live) return;
  if (live.connected && live.status === 'paused') p.pause();
  else p.resume();
}

/** Local time of the sound coming out of the TV now. */
function audibleTime(): number {
  if (!started) return Date.now();
  if (livePlayer) {
    const w = livePlayer.audibleWall();
    if (w != null) {
      lastDelay = Date.now() - (w + skew);
      return w + skew;
    }
    return Date.now() - lastDelay;
  }
  if (mp3) return Date.now() - (mp3.ahead() + 0.5) * 1000;
  return Date.now();
}

// ---------- server events ----------
connect({
  status(s) {
    if (!bootVersion) bootVersion = s.version;
    else if (s.version !== bootVersion) location.reload(); // Playline was updated
    status = s;
    view.howto(s);
    if (settings) view.jamQR(settings, s.address);
  },
  settings: applySettings,
  playback(p) {
    skew = Date.now() - p.now;
    live = p;
    if (p.track) {
      if (p.track.colors) colorsByUri.set(p.track.uri, p.track.colors);
      if (settings && showsLyrics(settings)) lyrics.get(p.track.uri); // fetch ahead: the TV is ~6 s behind
    }
    if (colorsByUri.size > 60) colorsByUri.delete(colorsByUri.keys().next().value as string);
    timeline.note(p, skew);
    if (started) audio.volume = Math.max(0, Math.min(1, (p.volume ?? 100) / 100));
    syncPause();
    frame();
  },
});

// ---------- screen, 4 times a second ----------
function frame(): void {
  if (!live) return;
  const now = Date.now();
  const au = timeline.at(audibleTime(), live, skew, now);
  const connected = live.connected;
  const t = connected ? au.track : null;
  const userPaused = connected && live.status === 'paused';
  const p = player();
  const buffering = !!(connected && !userPaused && au.playing && started && p && p.buffering());
  const playing = connected && !userPaused && au.playing && !buffering;

  view.connected(connected, live.active);
  view.track(t, connected);
  view.upNext(settings && settings.upNext ? upNextOf(t, live) : null);
  view.playing(playing);
  view.statusText(
    status && !status.running ? 'Iniciando o player…' : !connected ? '' : buffering ? 'Carregando o som…' : playing ? 'Tocando na ' + (status ? status.deviceName : 'TV') : 'Pausado',
  );
  view.progress(au.pos, t ? t.durationMs : 0);
  const c = picker.update(now, connected && !!t, t ? colorsByUri.get(t.uri) || t.colors : null);
  if (c) view.colors(c);
  if (settings && showsLyrics(settings) && connected && au.seg) {
    view.lyrics(au.seg.uri, lyrics.get(au.seg.uri), au.pos);
  } else view.lyrics('', null, 0);
}
window.setInterval(frame, 250);

watchFps(
  () => !eco && view.bar.classList.contains('playing') && !!settings && settings.mode !== 'hidden',
  () => {
    eco = true;
    body.classList.add('eco');
  },
  report,
);

// ---------- start, keys, settings panel ----------
const gate = $('gate');
const btnStart = $('btnStart') as HTMLButtonElement;
const btnSettings = $('btnSettings') as HTMLButtonElement;
const btnDisconnect = $('btnDisconnect') as HTMLButtonElement;
let panelOpen = false;
let hideSettings = 0;

btnStart.onclick = () => {
  if (started) return;
  started = true;
  diag('apertou Começar (' + navigator.userAgent + ')');
  gate.classList.add('hide');
  if (live) audio.volume = Math.max(0, Math.min(1, (live.volume ?? 100) / 100));
  startAudio();
  page.focus();
};
btnStart.focus();

btnDisconnect.onclick = () => {
  post('/api/disconnect').catch((e) => diag('desconectar falhou: ' + e.message));
};

function showSettingsButton(): void {
  btnSettings.hidden = false;
  if (document.activeElement !== btnDisconnect) btnSettings.focus();
  clearTimeout(hideSettings);
  hideSettings = window.setTimeout(() => {
    btnSettings.hidden = true;
    if (document.activeElement === btnSettings || document.activeElement === btnDisconnect) (document.activeElement as HTMLElement).blur();
  }, 5000);
}

async function openPanel(): Promise<void> {
  if (panelOpen) return;
  panelOpen = true;
  btnSettings.hidden = true;
  const m = await import('../admin/panel');
  m.openPanel({
    overlay: true,
    onClose: () => {
      panelOpen = false;
      page.focus();
    },
  });
}
btnSettings.onclick = openPanel;

addEventListener('keydown', (e) => {
  if (!started || panelOpen) return;
  if (page.handleKey(e)) return; // the start screen has the remote
  if (page.kind !== 'start' && page.interactive) return; // interactive page: keys go to the site
  const k = keyOf(e);
  if (!k || k === 'back' || k === 'digit' || k === 'erase') return;
  e.preventDefault();
  const visible = !btnSettings.hidden;
  if (!visible) return showSettingsButton();
  if (k === 'ok') {
    (document.activeElement as HTMLElement | null)?.click();
    if (panelOpen) return; // "Ajustes" opened the panel: keep the button hidden
  } else if (k === 'left' && live && live.connected && settings && settings.mode === 'full') btnDisconnect.focus();
  else if (k === 'right') btnSettings.focus();
  showSettingsButton();
});
