import { Link, NavLink } from "react-router";
import styles from "./TopBar.module.css";

const links = [
  ["/", "Sessions"],
  ["/providers", "Providers"],
  ["/mcp", "MCP"],
  ["/policies", "Policies"],
  ["/persona", "Persona"],
  ["/browser", "Browser"],
  ["/help", "Help"],
];

export function TopBar() {
  return (
    <nav className={styles.top} aria-label="Pages">
      <Link className={styles.logo} to="/" aria-label="infaiw home">
        <b>▸</b>infaiw<i>_</i>
      </Link>
      {links.map(([to, text]) => (
        <NavLink key={to} to={to} end={to === "/"}>
          {text}
        </NavLink>
      ))}
    </nav>
  );
}
