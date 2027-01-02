import { commands } from "../../lib/text";
import { Card } from "../../ui/Card";
import { Page } from "../../ui/Page";
import styles from "./Help.module.css";

const keys: [string, string][] = [
  ["Enter / Shift+Enter", "send / new line"],
  ["Ctrl/Cmd+K", "commands and sessions"],
  ["Alt+N / Alt+O", "home: give work / search sessions"],
  ["/", "on the home page, search sessions"],
  ["↑ ↓ or j k, Enter", "on the home page, move between sessions and open one"],
  ["Alt+L", "in a session, switch between the notebook and the line map"],
  ["↑ ↓ ← →, Enter, f", "on the line map, move between stops, open one, fit to view"],
  ["Alt+W", "close the session and release its MCP processes"],
  ["Alt+M / Alt+T / Alt+S", "switch model / cycle thinking / session stats"],
  ["Shift+Tab", "in the message box, cycle the tool policy"],
  ["Esc Esc", "cancel the running turn (inside a question form, Esc cancels the question)"],
  ["PageUp / PageDown, Ctrl+↑/↓", "scroll the transcript from the message box"],
  ["Alt+↑ / Alt+↓", "in a session, previous / next request"],
  ["j / k, Esc", "in the tool call drawer, next / previous call; close it"],
  ["Ctrl+V, Ctrl+U", "paste an image; clear images and text"],
  ["/ and #", "commands, skills and MCP prompts; MCP resources"],
  ["Tab", "from the message box, go to a pending approval or question"],
  ["y / n / r / h", "approve / deny / deny with reason / hold; ignored while a text field has focus"],
];

export function Help() {
  return (
    <Page title="Help" about="Every key and command on one page.">
      <h2>Keys</h2>
      <Card as="dl" className={styles.list}>
        {keys.map(([key, what]) => (
          <div key={key}>
            <dt>
              <kbd>{key}</kbd>
            </dt>
            <dd>{what}</dd>
          </div>
        ))}
      </Card>
      <h2>Commands</h2>
      <Card as="dl" className={styles.list}>
        {commands.map((c) => (
          <div key={c.name}>
            <dt>
              <code>{[c.name, c.args].filter(Boolean).join(" ")}</code>
            </dt>
            <dd>{c.help}</dd>
          </div>
        ))}
        <div>
          <dt>
            <code>/server:prompt [key=value …]</code>
          </dt>
          <dd>render an MCP prompt into the message box</dd>
        </div>
        <div>
          <dt>
            <code>/skill:name</code>
          </dt>
          <dd>ask the model to use a skill</dd>
        </div>
      </Card>
    </Page>
  );
}
