import { Syntax } from "../../ui/Syntax";
import { memo } from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import styles from "./Markdown.module.css";

// react-markdown builds React elements and shows raw HTML as text, so model
// output never becomes markup. Images are links: loading one would send data to
// whatever host the model named.
const components: Components = {
  code: ({ className, children }) => {
    const language = /language-(\S+)/.exec(className ?? "")?.[1];
    return <code>{language && typeof children === "string" ? <Syntax language={language} text={children} /> : children}</code>;
  },
  a: ({ node: _, ...props }) => <a {...props} target="_blank" rel="noopener noreferrer" />,
  img: ({ src, alt }) => (
    <a href={typeof src === "string" ? src : undefined} target="_blank" rel="noopener noreferrer">
      [image: {alt || "untitled"}]
    </a>
  ),
};

export const Markdown = memo(({ text }: { text: string }) => (
  <div className={styles.markdown}>
    <ReactMarkdown remarkPlugins={[remarkGfm]} components={components}>
      {text}
    </ReactMarkdown>
  </div>
));
