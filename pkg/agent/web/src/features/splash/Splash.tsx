import type { CSSProperties } from "react";
import { cx } from "../../lib/cx";
import styles from "./Splash.module.css";

export const SPLASH_MS = 2000;

const pixels = [
  { x: 96, y: 64, green: true },
  { x: 352, y: 64, green: true },
  { x: 224, y: 128, green: true },
  { x: 96, y: 192 },
  { x: 352, y: 192 },
  { x: 96, y: 256 },
  { x: 224, y: 256 },
  { x: 352, y: 256 },
  { x: 96, y: 320 },
  { x: 224, y: 320 },
  { x: 352, y: 320 },
  { x: 96, y: 384, w: 320 },
];

function LogoMark({ still }: { still?: boolean }) {
  return (
    <div className={cx(styles.markFrame, still && styles.still)}>
      <svg className={styles.mark} viewBox="0 0 512 512" aria-hidden="true">
        <rect className={styles.tile} width="512" height="512" rx="113" />
        {pixels.map((pixel, i) => (
          <rect
            key={`${pixel.x}-${pixel.y}`}
            className={pixel.green ? styles.signal : styles.ink}
            x={pixel.x}
            y={pixel.y}
            width={pixel.w ?? 64}
            height={64}
            style={{ "--i": i } as CSSProperties}
          />
        ))}
      </svg>
      {!still && <span className={styles.sweep} aria-hidden="true" />}
    </div>
  );
}

export function Splash() {
  return (
    <main className={styles.screen} data-testid="splash" role="status" aria-label="Starting infaiw">
      <div className={styles.content}>
        <LogoMark />
        <div className={styles.wordmark}>infaiw<span>_</span></div>
        <p className={styles.caption}>local agent harness</p>
        <div className={styles.progress} aria-hidden="true"><span /></div>
        <p className={styles.status}>Connecting to your local agent</p>
      </div>
    </main>
  );
}

export function ConnectionError({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <main className={styles.screen} data-testid="connection-error" role="alert">
      <div className={styles.errorCard}>
        <div className={styles.errorMark}><LogoMark still /></div>
        <p className={styles.eyebrow}>infaiw</p>
        <h1>Can&apos;t reach the agent server</h1>
        <p className={styles.lead}>The window opened, but the server did not answer.</p>
        <p className={styles.detail}>{message}</p>
        <div className={styles.hint}>
          <span>Start it in a terminal:</span>
          <code>infaiw server</code>
          <span>Or start the user service:</span>
          <code>systemctl --user start infaiw.service</code>
          <small>On macOS with Homebrew: <code>brew services start infaiw</code></small>
        </div>
        <button type="button" className={styles.retry} onClick={onRetry}>Try again</button>
      </div>
    </main>
  );
}
