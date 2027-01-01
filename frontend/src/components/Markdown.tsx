import { Check, Copy } from "lucide-react";
import { useState, type ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";

function textOf(node: ReactNode): string {
  if (typeof node === "string") return node;
  if (Array.isArray(node)) return node.map(textOf).join("");
  if (node && typeof node === "object" && "props" in node) return textOf((node.props as { children?: ReactNode }).children);
  return "";
}

function CodeBlock({ children }: { children?: ReactNode }) {
  const [copied, setCopied] = useState(false);
  const text = textOf(children).replace(/\n$/, "");

  async function copy() {
    await navigator.clipboard.writeText(text);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  }

  return (
    <div className="relative mb-4">
      <pre className="overflow-x-auto rounded-md border border-line bg-canvas p-4 pr-24 font-mono text-[13px] leading-6 text-zinc-100">
        {text.split("\n").map((line, i) => (
          <span key={i} className={/^\s*(#|\/\/|--)/.test(line) ? "text-zinc-500" : undefined}>{line + "\n"}</span>
        ))}
      </pre>
      <button type="button" onClick={copy} className="absolute top-2 right-2 inline-flex items-center gap-1.5 rounded bg-raised px-2 py-1 text-xs hover:text-white">
        {copied ? <Check size={14} aria-hidden /> : <Copy size={14} aria-hidden />}
        {copied ? "Copied" : "Copy"}
      </button>
    </div>
  );
}

/** Shows Markdown. HTML inside the text is never rendered. */
export function Markdown({ children }: { children: string }) {
  return (
    <div className="prose">
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={{ pre: CodeBlock }}>{children}</ReactMarkdown>
    </div>
  );
}
