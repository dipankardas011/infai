import { useEffect, useState } from "react";
import { Link } from "react-router";
import { api } from "../../lib/api";
import { cx } from "../../lib/cx";
import { policySummary } from "../../lib/policy";
import type { Policies } from "../../lib/types";
import { Icon } from "../../ui/Icon";
import { Select } from "../../ui/Select";
import type { SessionActions } from "./useSessionActions";
import type { SessionPage } from "./useSessionPage";
import styles from "./PolicyStrip.module.css";

// Over the message box: which tool policy holds, and what that means.
export function PolicyStrip({ page, actions }: { page: SessionPage; actions: SessionActions }) {
  const { policy, policies } = page.timeline;
  const [known, setKnown] = useState<Policies["policies"]>([]);
  // Without the definitions the name is still shown.
  useEffect(() => {
    api.policies().then(
      (set) => setKnown(set.policies ?? []),
      () => {},
    );
  }, [policy]);
  if (!policy) return null;
  const decisions = known.find((p) => p.name === policy)?.decisions;
  const summary = decisions && policySummary(decisions);
  return (
    <div className={cx(styles.strip, summary && styles[summary.tone])} data-testid="policy-strip">
      <Icon name="shield" />
      <label>
        <span className={styles.label}>HITL policy</span>
        <Select
          bare
          className={styles.name}
          value={policy}
          onChange={(e) => void actions.choosePolicy(e.target.value)}
          disabled={!page.live || page.meta?.agent_kind === "experience_loop"}
          title="Shift+Tab in the message box"
        >
          {!policies.includes(policy) && <option>{policy}</option>}
          {policies.map((name) => (
            <option key={name}>{name}</option>
          ))}
        </Select>
      </label>
      {summary && <span className={styles.summary}>{summary.text}</span>}
      <Link to="/policies">rules</Link>
    </div>
  );
}
