// Calls to the Playline server. Anything that changes something sends JSON plus the X-Playline
// header: a page inside the iframe (another origin) cannot send that header, so it cannot call
// these routes.

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly body: Record<string, unknown>,
  ) {
    super(message);
  }
}

async function parse<T>(r: Response): Promise<T> {
  let body: Record<string, unknown> = {};
  try {
    body = await r.json();
  } catch {
    /* empty body */
  }
  if (!r.ok) throw new ApiError(String(body.error ?? `Erro ${r.status}`), r.status, body);
  return body as T;
}

export async function post<T = Record<string, unknown>>(path: string, data: unknown = {}): Promise<T> {
  const r = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Playline': '1' },
    body: JSON.stringify(data),
    credentials: 'same-origin',
  });
  return parse<T>(r);
}

export async function get<T = Record<string, unknown>>(path: string, signal?: AbortSignal): Promise<T> {
  const r = await fetch(path, { headers: { 'X-Playline': '1' }, credentials: 'same-origin', cache: 'no-store', signal });
  return parse<T>(r);
}

/** One line in the server log, from the TV. Never throws. With the X-Playline header, so other sites cannot write there. */
export function diag(msg: string): void {
  fetch('/api/diag', {
    method: 'POST',
    headers: { 'Content-Type': 'text/plain', 'X-Playline': '1' },
    body: msg.slice(0, 280),
    credentials: 'same-origin',
    keepalive: true,
  }).catch(() => {});
}
