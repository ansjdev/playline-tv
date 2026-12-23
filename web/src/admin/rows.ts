// The settings rows of /admin, as data: what each choice is called and which values it cycles
// through. Kept apart from the DOM so it can be tested.
import type { Settings } from '../shared/types';

export interface Choice<T> {
  value: T;
  label: string;
}

export const POSITIONS: Choice<Settings['position']>[] = [
  { value: 'bottom', label: 'Embaixo' },
  { value: 'top', label: 'Em cima' },
  { value: 'left', label: 'Esquerda' },
  { value: 'right', label: 'Direita' },
];

export const MODES: Choice<Settings['mode']>[] = [
  { value: 'full', label: 'Completo' },
  { value: 'inline', label: 'Uma linha' },
  { value: 'hidden', label: 'Sem barra' },
];

export const ON_OFF: Choice<boolean>[] = [
  { value: true, label: 'Ligada' },
  { value: false, label: 'Desligada' },
];

export const YES_NO: Choice<boolean>[] = [
  { value: true, label: 'Sim' },
  { value: false, label: 'Não' },
];

export const IDLE: Choice<number>[] = [
  { value: 15, label: '15 min' },
  { value: 30, label: '30 min' },
  { value: 60, label: '60 min' },
  { value: 0, label: 'Nunca' },
];

export function host(url: string): string {
  try {
    return new URL(url).host.replace(/^www\./, '');
  } catch {
    return url;
  }
}

/** Page choices that make sense right now (no "site" without a link, no "html" without a file). */
export function pageChoices(s: Settings): Choice<Settings['page']>[] {
  const out: Choice<Settings['page']>[] = [];
  if (s.siteUrl) out.push({ value: 'site', label: 'Site: ' + host(s.siteUrl) });
  if (s.hasHTML) out.push({ value: 'html', label: 'HTML do container' });
  if (!out.length) out.push({ value: '', label: 'Tela inicial' });
  return out;
}

export function sizeChoices(s: Settings): Choice<number>[] {
  const out: Choice<number>[] = [];
  for (let v = s.sizeMin; v <= s.sizeMax + 1e-9; v += 0.5) {
    const n = Math.round(v * 2) / 2;
    out.push({ value: n, label: n.toLocaleString('pt-BR') + (n === s.sizeMin ? ' (mínimo)' : '') });
  }
  return out;
}

/** Next value in a list, wrapping around; step is +1 or -1. */
export function cycle<T>(list: Choice<T>[], current: T, step: number): T {
  const i = list.findIndex((c) => c.value === current);
  const next = i < 0 ? 0 : (i + step + list.length) % list.length;
  return list[next].value;
}

/** Clamped move for ordered values (size): no wrapping from max to min. */
export function step<T>(list: Choice<T>[], current: T, d: number): T {
  const i = list.findIndex((c) => c.value === current);
  const next = Math.max(0, Math.min(list.length - 1, (i < 0 ? 0 : i) + d));
  return list[next].value;
}

export function label<T>(list: Choice<T>[], v: T): string {
  const c = list.find((x) => x.value === v);
  return c ? c.label : String(v);
}
