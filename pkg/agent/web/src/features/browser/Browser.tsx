import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router";
import { api } from "../../lib/api";
import type { BrowserStatus } from "../../lib/types";
import { Button } from "../../ui/Button";
import { Actions, Empty, Rows, RowText } from "../../ui/Layout";
import { Notice } from "../../ui/Notice";
import { Page } from "../../ui/Page";

export function Browser() {
  const [status, setStatus] = useState<BrowserStatus>();
  const [error, setError] = useState("");
  const refresh = useCallback(() => {
    api.browserStatus().then(
      (next) => {
        setStatus(next);
        setError("");
      },
      (e: Error) => setError(e.message),
    );
  }, []);
  useEffect(refresh, [refresh]);

  return (
    <Page title="Browser" about="The browsers sessions can drive, and the tabs they hold.">
      <Actions>
        <Button onClick={refresh} autoFocus>
          Refresh
        </Button>
      </Actions>
      {error && <Notice error>{error}</Notice>}
      <h2>Connected extensions</h2>
      {status && !status.clients?.length && (
        <Empty>
          None. Load the infai extension in a Chromium profile; <code>infaiw browser status</code> shows where it is on this machine.
        </Empty>
      )}
      <Rows>
        {status?.clients?.map((c) => (
          <li key={c.id}>
            <RowText>
              <b>{c.id}</b>
              <small>
                extension {c.extension_version} · {c.tabs} tabs
                {c.connected_at && ` · since ${new Date(c.connected_at).toLocaleString()}`}
              </small>
            </RowText>
          </li>
        ))}
      </Rows>
      <h2>Session tabs</h2>
      {status && !status.sessions?.length && <Empty>No session is driving a tab.</Empty>}
      <Rows>
        {status?.sessions?.map((s) => (
          <li key={`${s.session_id}:${s.client}:${s.tab_id}`}>
            <RowText>
              <Link to={`/sessions/${s.session_id}`}>{s.session_name || s.session_id.slice(-8)}</Link> on {s.client}, tab {s.tab_id}
              <small>
                {s.title} · {s.url}
              </small>
              <small>
                {s.last_action} · {new Date(s.last_used).toLocaleString()}
              </small>
            </RowText>
          </li>
        ))}
      </Rows>
    </Page>
  );
}
