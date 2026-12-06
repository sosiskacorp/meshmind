import React, { useState } from "react";
import { Check, Copy } from "lucide-react";

interface CodeBlockProps {
  code: string;
  language?: string;
}

export const CodeBlockView: React.FC<CodeBlockProps> = ({ code, language }) => {
  const [copied, setCopied] = useState(false);

  const handleCopy = () => {
    navigator.clipboard?.writeText(code).catch(() => {});
    setCopied(true);
    setTimeout(() => setCopied(false), 1600);
  };

  return (
    <div className="md-code-block">
      <div className="md-code-head">
        <span className="md-code-lang">{language || "code"}</span>
        <button
          type="button"
          className="md-copy-btn"
          onClick={handleCopy}
          title="Копировать код"
        >
          {copied ? <Check size={12} /> : <Copy size={12} />}
          <span>{copied ? "Скопировано" : "Копировать"}</span>
        </button>
      </div>
      <pre className="md-code-pre">
        <code>{code}</code>
      </pre>
    </div>
  );
};

interface InlineTokenProps {
  text: string;
}

function renderInlineTokens(text: string): React.ReactNode[] {
  const out: React.ReactNode[] = [];
  const pattern =
    /(`[^`\n]+`|\*\*[^*\n]+?\*\*|__[^_\n]+?__|\*[^*\n]+?\*|\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)|\[(\d{1,3})\](?!\())/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let key = 0;

  while ((match = pattern.exec(text)) !== null) {
    if (match.index > lastIndex) {
      out.push(<React.Fragment key={`t-${key++}`}>{text.slice(lastIndex, match.index)}</React.Fragment>);
    }
    const token = match[0];
    if (token.startsWith("`") && token.endsWith("`")) {
      out.push(
        <code className="md-inline-code" key={`c-${key++}`}>
          {token.slice(1, -1)}
        </code>
      );
    } else if (
      (token.startsWith("**") && token.endsWith("**")) ||
      (token.startsWith("__") && token.endsWith("__"))
    ) {
      out.push(<strong key={`b-${key++}`}>{renderInlineTokens(token.slice(2, -2))}</strong>);
    } else if (token.startsWith("*") && token.endsWith("*")) {
      out.push(<em key={`i-${key++}`}>{renderInlineTokens(token.slice(1, -1))}</em>);
    } else if (match[2] && match[3]) {
      out.push(
        <a
          key={`a-${key++}`}
          href={match[3]}
          target="_blank"
          rel="noopener noreferrer"
          className="md-link"
        >
          {match[2]}
        </a>
      );
    } else if (match[4]) {
      out.push(
        <span className="md-cite" key={`cit-${key++}`}>
          [{match[4]}]
        </span>
      );
    } else {
      out.push(<React.Fragment key={`f-${key++}`}>{token}</React.Fragment>);
    }
    lastIndex = pattern.lastIndex;
  }

  if (lastIndex < text.length) {
    out.push(<React.Fragment key={`t-${key++}`}>{text.slice(lastIndex)}</React.Fragment>);
  }
  return out;
}

interface ListItemNode {
  text: string;
  children: string[];
}

function isBlockStarter(trimmed: string): boolean {
  return (
    trimmed === "" ||
    trimmed.startsWith("```") ||
    /^#{1,4}\s+/.test(trimmed) ||
    /^([-*_])\1{2,}$/.test(trimmed) ||
    trimmed.startsWith(">") ||
    /^\s*[-*•]\s+/.test(trimmed) ||
    /^\s*\d+\.\s+/.test(trimmed)
  );
}

interface Props {
  text: string;
  compact?: boolean;
}

export const MarkdownView: React.FC<Props> = ({ text, compact = false }) => {
  const lines = (text || "").replace(/\r\n/g, "\n").split("\n");
  const blocks: React.ReactNode[] = [];
  let i = 0;
  let k = 0;

  while (i < lines.length) {
    const raw = lines[i];
    const trimmed = raw.trim();

    if (trimmed === "") {
      i++;
      continue;
    }

    // Fenced code block
    if (trimmed.startsWith("```")) {
      const lang = trimmed.slice(3).trim();
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith("```")) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push(<CodeBlockView key={`blk-${k++}`} code={codeLines.join("\n")} language={lang} />);
      continue;
    }

    // Heading (# .. ####)
    const headingMatch = /^(#{1,4})\s+(.+)$/.exec(trimmed);
    if (headingMatch) {
      const level = headingMatch[1].length;
      const content = renderInlineTokens(headingMatch[2]);
      const cls = `md-heading md-h${level}`;
      if (level === 1) blocks.push(<h1 key={`blk-${k++}`} className={cls}>{content}</h1>);
      else if (level === 2) blocks.push(<h2 key={`blk-${k++}`} className={cls}>{content}</h2>);
      else if (level === 3) blocks.push(<h3 key={`blk-${k++}`} className={cls}>{content}</h3>);
      else blocks.push(<h4 key={`blk-${k++}`} className={cls}>{content}</h4>);
      i++;
      continue;
    }

    // Horizontal rule
    if (/^([-*_])\1{2,}$/.test(trimmed)) {
      blocks.push(<hr key={`blk-${k++}`} className="md-hr" />);
      i++;
      continue;
    }

    // Blockquote
    if (trimmed.startsWith(">")) {
      const quoteLines: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith(">")) {
        quoteLines.push(lines[i].trim().replace(/^>\s?/, ""));
        i++;
      }
      blocks.push(
        <blockquote key={`blk-${k++}`} className="md-quote">
          {quoteLines.map((ql, idx) => (
            <React.Fragment key={idx}>
              {renderInlineTokens(ql)}
              {idx < quoteLines.length - 1 && <br />}
            </React.Fragment>
          ))}
        </blockquote>
      );
      continue;
    }

    // Ordered or Unordered List (supports nested bullet sub-items)
    const isOrdered = /^\s*\d+\.\s+/.test(raw);
    const isUnordered = /^\s*[-*•]\s+/.test(raw);
    if (isOrdered || isUnordered) {
      const items: ListItemNode[] = [];
      while (i < lines.length) {
        const cur = lines[i];
        const ordMatch = isOrdered ? /^(\s*)\d+\.\s+(.+)$/.exec(cur) : null;
        const unordMatch = /^(\s*)[-*•]\s+(.+)$/.exec(cur);

        if (isOrdered && ordMatch && ordMatch[1].length < 2) {
          items.push({ text: ordMatch[2], children: [] });
          i++;
          continue;
        }
        if (!isOrdered && unordMatch && unordMatch[1].length < 2) {
          items.push({ text: unordMatch[2], children: [] });
          i++;
          continue;
        }
        if (unordMatch && unordMatch[1].length >= 2 && items.length > 0) {
          items[items.length - 1].children.push(unordMatch[2]);
          i++;
          continue;
        }
        if (ordMatch && ordMatch[1].length >= 2 && items.length > 0) {
          items[items.length - 1].children.push(ordMatch[2]);
          i++;
          continue;
        }
        break;
      }

      const Tag = isOrdered ? "ol" : "ul";
      blocks.push(
        <Tag key={`blk-${k++}`} className={`md-list ${isOrdered ? "md-ol" : "md-ul"}`}>
          {items.map((item, idx) => (
            <li key={idx}>
              <span>{renderInlineTokens(item.text)}</span>
              {item.children.length > 0 && (
                <ul className="md-list md-ul md-sublist">
                  {item.children.map((sub, sIdx) => (
                    <li key={sIdx}>{renderInlineTokens(sub)}</li>
                  ))}
                </ul>
              )}
            </li>
          ))}
        </Tag>
      );
      continue;
    }

    // Paragraph (join contiguous non-block lines)
    const paraLines: string[] = [];
    while (i < lines.length && !isBlockStarter(lines[i])) {
      paraLines.push(lines[i]);
      i++;
    }
    if (paraLines.length === 0) {
      paraLines.push(raw);
      i++;
    }
    blocks.push(
      <p key={`blk-${k++}`} className="md-p">
        {paraLines.map((pl, idx) => (
          <React.Fragment key={idx}>
            {renderInlineTokens(pl)}
            {idx < paraLines.length - 1 && <br />}
          </React.Fragment>
        ))}
      </p>
    );
  }

  return <div className={`md-body ${compact ? "md-compact" : ""}`}>{blocks}</div>;
};
