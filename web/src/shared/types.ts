// Shapes of what the Go server sends (internal/httpapi, internal/state, internal/settings).

export type RGB = [number, number, number];

export interface Track {
  uri: string;
  name: string;
  artists: string;
  album: string;
  cover: string;
  durationMs: number;
  colors?: RGB[];
}

export interface Playback {
  connected: boolean;
  active: boolean;
  playing: boolean;
  status: 'idle' | 'playing' | 'buffering' | 'paused' | 'stopped' | string;
  track: Track | null;
  next?: Track | null; // the song after this one, from the Soloist's queue
  positionMs: number;
  positionAt: number;
  speed: number;
  volume: number;
  now: number;
}

export type Position = 'bottom' | 'top' | 'left' | 'right';
export type Mode = 'full' | 'inline' | 'hidden';
export type Page = '' | 'site' | 'html';

export interface Settings {
  page: Page;
  siteUrl: string;
  interactive: boolean;
  stretch: boolean;
  position: Position;
  mode: Mode;
  size: number;
  lyrics: boolean;
  upNext: boolean;
  jam: boolean;
  jamLink: string;
  idleReleaseMin: number;
  effectiveSize: number;
  sizeMin: number;
  sizeMax: number;
  hasHTML: boolean;
  stretchPort: number;
}

export interface Status {
  version: string;
  deviceName: string;
  address: string;
  running: boolean;
  problem: string;
  notes: string[];
  daysLeft: number;
  renewError?: string;
}

export interface LyricLine {
  t: number;
  text: string;
}

export interface Suggestion {
  kind: 'site' | 'search';
  text: string;
  url?: string;
  label?: string;
}
