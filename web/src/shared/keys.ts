// Remote control keys, as TV browsers report them (Samsung Tizen, LG webOS) plus a keyboard.

export type Key = 'up' | 'down' | 'left' | 'right' | 'ok' | 'back' | 'digit' | 'erase' | null;

export function keyOf(e: KeyboardEvent): Key {
  switch (e.key) {
    case 'ArrowUp':
    case 'Up':
      return 'up';
    case 'ArrowDown':
    case 'Down':
      return 'down';
    case 'ArrowLeft':
    case 'Left':
      return 'left';
    case 'ArrowRight':
    case 'Right':
      return 'right';
    case 'Enter':
    case ' ':
      return 'ok';
    case 'Escape':
    case 'Esc':
    case 'GoBack':
    case 'BrowserBack':
    case 'XF86Back':
      return 'back';
    case 'Backspace':
    case 'Delete':
      return 'erase';
  }
  // Tizen Back = 10009, webOS Back = 461
  if (e.keyCode === 10009 || e.keyCode === 461) return 'back';
  if (/^[0-9]$/.test(e.key)) return 'digit';
  return null;
}

/**
 * Makes the remote's Back key close an overlay instead of leaving the page: opening pushes a
 * history entry, Back pops it. Returns the function to call when the overlay closes by itself.
 */
export function backCloses(onBack: () => void): () => void {
  let open = true;
  const token = 'playline-' + Math.random().toString(36).slice(2);
  history.pushState({ [token]: true }, '');
  const onPop = () => {
    if (!open) return;
    open = false;
    removeEventListener('popstate', onPop);
    onBack();
  };
  addEventListener('popstate', onPop);
  return () => {
    if (!open) return;
    open = false;
    removeEventListener('popstate', onPop);
    if (history.state && history.state[token]) history.back();
  };
}
