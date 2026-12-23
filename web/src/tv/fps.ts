// Economy mode: once a minute, while the background is moving, count frames for one second. Two
// measurements below 20 fps in a row and the background stops moving for good (until reload).
// This is the only place in the TV code allowed to use requestAnimationFrame (checked in CI).

export function watchFps(isAnimating: () => boolean, onLow: () => void, log: (msg: string) => void): void {
  let lows = 0;
  let reported = 0;
  const measure = () => {
    if (!isAnimating() || document.hidden || lows >= 2) return;
    let frames = 0;
    const t0 = performance.now();
    const step = (t: number) => {
      frames++;
      if (t - t0 < 1000) {
        requestAnimationFrame(step);
        return;
      }
      const fps = Math.round((frames * 1000) / (t - t0));
      if (Date.now() - reported > 10 * 60000) {
        reported = Date.now();
        log(`tela: ${fps} fps`);
      }
      lows = fps < 20 ? lows + 1 : 0;
      if (lows >= 2) {
        log(`tela: ${fps} fps, fundo parado para economizar`);
        onLow();
      }
    };
    requestAnimationFrame(step);
  };
  window.setInterval(measure, 60000);
}
