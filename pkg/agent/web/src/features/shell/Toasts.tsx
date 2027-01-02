import { Link } from "react-router";
import { cx } from "../../lib/cx";
import { Button } from "../../ui/Button";
import { Notice } from "../../ui/Notice";
import styles from "./Toasts.module.css";

export function ErrorToast({ text }: { text: string }) {
  return (
    <Notice error className={styles.toast}>
      {text}
    </Notice>
  );
}

export function PersonaToast({ onSkip }: { onSkip: () => void }) {
  return (
    <Notice className={cx(styles.toast, styles.persona)}>
      infaiw does not know you yet. <Link to="/persona">Write your persona</Link>{" "}
      <Button size="sm" onClick={onSkip}>
        skip for now
      </Button>
    </Notice>
  );
}
