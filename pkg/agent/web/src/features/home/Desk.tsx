import { Link } from "react-router";
import { cx } from "../../lib/cx";
import { ago, label, type Slip } from "../../lib/home";
import { agentIcon } from "../../lib/icons";
import { Icon } from "../../ui/Icon";
import { Status } from "../../ui/Status";
import styles from "./Desk.module.css";

function DeskSlip({ slip, place }: { slip: Slip; place: number }) {
  const { row, need, work } = slip;
  const s = row.session;
  const sidecars = row.agents.filter((a) => a.session.agent_kind === "sidecar_loop").length;
  const status = need?.status ?? work?.status ?? (slip.open ? "idle" : "closed");
  return (
    <li style={{ animationDelay: `${place * 70}ms` }}>
      <Link className={cx(styles.slip, need && styles.need)} data-testid="desk-slip" to={`/sessions/${(need ?? s).id}`}>
        <span className={styles.project}>
          <Icon name={agentIcon(s.agent_kind)} /> {slip.project}
        </span>
        <span className={styles.name}>{label(s)}</span>
        <Status status={status} className={styles.status} />
        <span className={styles.foot}>
          <span title={`${s.provider}/${s.model}`}>{s.model}</span>
          <span>
            {sidecars > 0 && (
              <>
                <Icon name="sidecar" /> {sidecars} {sidecars === 1 ? "sidecar" : "sidecars"} ·{" "}
              </>
            )}
            <time dateTime={s.updated_at}>{ago(s.updated_at, Date.now())}</time>
          </span>
        </span>
      </Link>
    </li>
  );
}

// The few sessions that matter now, as slips of paper.
export function Desk({ slips }: { slips: Slip[] }) {
  return (
    <section className={styles.desk} data-testid="desk" aria-labelledby="desk-title">
      <h2 id="desk-title">On the desk</h2>
      <ul>
        {slips.map((slip, i) => (
          <DeskSlip key={slip.row.session.id} slip={slip} place={i} />
        ))}
      </ul>
    </section>
  );
}
