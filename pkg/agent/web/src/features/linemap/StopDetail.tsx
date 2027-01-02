import { Link, useNavigate } from "react-router";
import { cx } from "../../lib/cx";
import type { Stop } from "../../lib/map";
import { statusLook } from "../../lib/status";
import { Button } from "../../ui/Button";
import { Icon } from "../../ui/Icon";
import { Actions } from "../../ui/Layout";
import { kindName } from "./Stations";
import styles from "./StopDetail.module.css";

// target is what the notebook can show for this stop; blocked says why it cannot branch.
export function StopDetail({
  id,
  stop,
  target,
  blocked,
  onClose,
  onBranch,
}: {
  id: string;
  stop: Stop;
  target?: Stop;
  blocked: string;
  onClose: () => void;
  onBranch: (stop: Stop) => void;
}) {
  const navigate = useNavigate();
  return (
  <aside className={styles.detail} data-testid="map-detail" aria-label="Selected stop">
  <header>
    <span>
      {kindName[stop.kind]}
      {stop.n ? ` §${stop.n}` : ""}
      {!stop.onMain && " · other branch"}
    </span>
    <Button size="sm" onClick={onClose} aria-label="Close details">
      <Icon name="cross" />
    </Button>
  </header>
  <div className={styles.text} tabIndex={0}>
    {stop.kind === "run" && <b>{stop.title}</b>}
    <p>{stop.text || "No text was recorded here."}</p>
    {stop.gate && (
      <p className={cx(styles.gate, stop.gate === "fail" && styles.fail)}>acceptance script {stop.gate === "pass" ? "passed" : "failed"}</p>
    )}
    {stop.gateText && <pre>{stop.gateText}</pre>}
    {stop.child && (
      <p>
        <Link to={`/sessions/${stop.child.id}`}>Open {stop.child.name}</Link> · {statusLook(stop.child.status).word.toLowerCase()}
      </p>
    )}
  </div>
  <Actions>
    <Button variant="primary" disabled={!target} onClick={() => navigate(`/sessions/${id}`, { state: { read: { fromEnd: target!.fromEnd, text: target!.text } } })}>
      Read in notebook
    </Button>
    <Button disabled={!!blocked} onClick={() => onBranch(stop)}>
      Branch from here
    </Button>
  </Actions>
  {!target && <small>{stop.onMain ? "Not on the notebook's page (before a compaction, or before the first request)." : "The notebook shows only the current line."}</small>}
  {blocked && <small>{blocked}</small>}
</aside>
  );
}
