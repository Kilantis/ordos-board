import Markdown from "react-markdown";
import "./markdown.css";

function safeURL(value: string): string {
  try {
    const url = new URL(value);
    return ["https:", "http:"].includes(url.protocol) ? url.href : "";
  } catch {
    return "";
  }
}

export function MarkdownText({ children }: { children: string }) {
  return (
    <div className="message-markdown">
      <Markdown
        skipHtml
        urlTransform={safeURL}
        components={{
          a: ({ href, children }) =>
            href ? (
              <a href={href} target="_blank" rel="noopener noreferrer">
                {children}
              </a>
            ) : (
              <span>{children}</span>
            ),
          img: ({ src, alt }) =>
            typeof src === "string" && src ? (
              <a href={src} target="_blank" rel="noopener noreferrer">
                {alt || "Image"}
              </a>
            ) : (
              <span>{alt || "Image"}</span>
            ),
        }}
      >
        {children}
      </Markdown>
    </div>
  );
}
