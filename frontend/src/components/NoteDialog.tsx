import { useState, type FormEvent } from "react";
import { useAction } from "../lib/hooks";
import { Button, Dialog, ErrorNote, Field } from "./ui";

interface Props {
  title: string;
  label: string;
  /** The name of the field in the API, so its message lands next to the text box. */
  field: string;
  required?: boolean;
  confirm: string;
  onConfirm: (note: string) => Promise<unknown>;
  onClose: () => void;
}

/** Asks for a short text before doing something. It stays open when that fails. */
export function NoteDialog({ title, label, field, required, confirm, onConfirm, onClose }: Props) {
  const [note, setNote] = useState("");
  const { run, busy, error } = useAction();

  function submit(event: FormEvent) {
    event.preventDefault();
    void run(async () => {
      await onConfirm(note);
      onClose();
    });
  }

  const message = error?.fields[field];
  return (
    <Dialog title={title} onClose={onClose}>
      <form onSubmit={submit} className="grid gap-4">
        <Field label={required ? label : `${label} (optional)`} error={message}>
          {(props) => <textarea {...props} autoFocus rows={4} maxLength={2000} value={note} onChange={(event) => setNote(event.target.value)} className="input" />}
        </Field>
        {!message && <ErrorNote error={error} />}
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" kind="primary" disabled={busy}>{confirm}</Button>
        </div>
      </form>
    </Dialog>
  );
}
