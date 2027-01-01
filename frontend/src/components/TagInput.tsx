import { X } from "lucide-react";
import { useState, type KeyboardEvent } from "react";

interface Props {
  id: string;
  tags: string[];
  onChange: (tags: string[]) => void;
  "aria-invalid": boolean;
  "aria-describedby"?: string;
}

export function TagInput({ id, tags, onChange, ...aria }: Props) {
  const [text, setText] = useState("");

  function add() {
    const tag = text.trim().toLowerCase().replace(/^#/, "");
    if (tag && !tags.includes(tag)) onChange([...tags, tag]);
    setText("");
  }

  function onKeyDown(event: KeyboardEvent) {
    if (event.key === "Enter" || event.key === ",") {
      event.preventDefault();
      add();
    }
    if (event.key === "Backspace" && text === "") onChange(tags.slice(0, -1));
  }

  return (
    <div className="input flex flex-wrap items-center gap-1.5 focus-within:outline-2 focus-within:outline-accent">
      {tags.map((tag) => (
        <span key={tag} className="inline-flex items-center gap-1 rounded bg-raised py-0.5 pr-1 pl-2">
          {tag}
          <button type="button" aria-label={`Remove ${tag}`} onClick={() => onChange(tags.filter((other) => other !== tag))} className="rounded p-0.5 text-zinc-400 hover:text-zinc-100">
            <X size={14} aria-hidden />
          </button>
        </span>
      ))}
      <input id={id} {...aria} value={text} maxLength={40} onChange={(event) => setText(event.target.value)} onKeyDown={onKeyDown} onBlur={add} className="min-w-24 flex-1 bg-transparent outline-none" />
    </div>
  );
}
