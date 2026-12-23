// Fallback for TVs without MediaSource: one continuous MP3 stream, like an internet radio, with a
// ~3 s cushion.
const CUSHION = 3;
const MAX_BEHIND = 15;

export class Mp3Player {
  private audio!: HTMLAudioElement;
  private refilling = 0;
  private lastT = -1;
  private lastMove = Date.now();
  private retry = 0;
  private timer = 0;
  private userPaused = false;
  private on = false;

  constructor(private report: (msg: string) => void) {}

  ahead(): number {
    const b = this.audio.buffered;
    return b.length ? b.end(b.length - 1) - this.audio.currentTime : 0;
  }

  start(audio: HTMLAudioElement): void {
    this.audio = audio;
    this.on = true;
    audio.addEventListener('ended', () => this.reconnect());
    audio.addEventListener('error', () => this.reconnect());
    audio.addEventListener('waiting', () => {
      if (!this.on || this.userPaused || this.refilling) return;
      this.refilling = Date.now();
      audio.pause();
      this.report(`som: engasgou (folga ${this.ahead().toFixed(1)} s)`);
    });
    this.connect();
    this.timer = window.setInterval(() => this.tick(), 500);
  }

  private connect(): void {
    this.refilling = 0;
    this.lastT = -1;
    this.lastMove = Date.now();
    this.audio.src = '/stream.mp3?t=' + Date.now();
    if (!this.userPaused) this.audio.play().catch((e) => this.report('som: play() recusado: ' + e.name + ' ' + e.message));
  }

  private reconnect(): void {
    clearTimeout(this.retry);
    if (this.on) this.retry = window.setTimeout(() => this.connect(), 2000);
  }

  private tick(): void {
    if (!this.on || this.userPaused) return;
    const a = this.ahead();
    const audio = this.audio;
    if (this.refilling) {
      if (a >= CUSHION - 1 || Date.now() - this.refilling > 6000) {
        this.refilling = 0;
        audio.play().catch(() => {});
      }
      return;
    }
    if (a > MAX_BEHIND) audio.currentTime = audio.buffered.end(audio.buffered.length - 1) - CUSHION;
    if (audio.paused) audio.play().catch((e) => this.report('som: play() recusado: ' + e.name));
    if (audio.currentTime !== this.lastT) {
      this.lastT = audio.currentTime;
      this.lastMove = Date.now();
    } else if (Date.now() - this.lastMove > 8000) {
      this.report('som: travou, reconectando');
      this.lastMove = Date.now();
      this.connect();
    }
  }

  pause(): void {
    this.userPaused = true;
    this.audio.pause();
  }

  resume(): void {
    if (!this.userPaused) return;
    this.userPaused = false;
    this.lastMove = Date.now();
    this.audio.play().catch(() => {});
  }

  buffering(): boolean {
    return this.on && !this.userPaused && (this.refilling > 0 || this.audio.paused);
  }

  stop(): void {
    this.on = false;
    clearInterval(this.timer);
    this.audio.pause();
  }
}
