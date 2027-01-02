import styles from "./ExternalLink.module.css";

// Only a web address becomes a link: these come from providers and MCP servers.
export function ExternalLink({ url, autoFocus }: { url: string; autoFocus?: boolean }) {
  if (!/^https?:\/\//i.test(url)) return <code>{url}</code>;
  return (
    <a href={url} target="_blank" rel="noopener noreferrer" autoFocus={autoFocus} className={styles.external}>
      {url}
    </a>
  );
}
