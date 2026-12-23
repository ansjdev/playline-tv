// Live updates from the server (Server-Sent Events): a snapshot on connect, then only changes.
// While the stream is down the page reads /api/state every 10 s, and a stream that stays silent
// for 40 s (the server pings every 15 s) is reopened.
import { get } from '../shared/api';
import type { Playback, Settings, Status } from '../shared/types';

export interface Handlers {
  status(s: Status): void;
  settings(s: Settings): void;
  playback(p: Playback): void;
}

export function connect(h: Handlers): void {
  let es: EventSource | null = null;
  let last = Date.now();
  let poll = 0;

  const pollOnce = async () => {
    try {
      const j = await get<{ status: Status; settings: Settings; playback: Playback }>('/api/state');
      h.status(j.status);
      h.settings(j.settings);
      h.playback(j.playback);
    } catch {
      /* server away: keep trying */
    }
  };

  const on = <T>(name: string, fn: (v: T) => void) =>
    es!.addEventListener(name, (e) => {
      last = Date.now();
      try {
        fn(JSON.parse((e as MessageEvent).data));
      } catch {
        /* bad event: ignore */
      }
    });

  const open = () => {
    if (es) es.close();
    es = new EventSource('/api/events');
    last = Date.now();
    on<Status>('status', h.status);
    on<Settings>('settings', h.settings);
    on<Playback>('playback', h.playback);
    on<unknown>('ping', () => {});
    es.onopen = () => {
      last = Date.now();
      clearInterval(poll);
      poll = 0;
    };
    es.onerror = () => {
      if (!poll) poll = window.setInterval(pollOnce, 10000);
    };
  };

  open();
  window.setInterval(() => {
    if (Date.now() - last > 40000) open();
  }, 10000);
}
