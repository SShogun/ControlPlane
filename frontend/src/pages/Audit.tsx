import { Fragment, useState } from "react";
import { Button, Empty, ErrorNote, PageHeader, Waiting } from "../components/ui";
import type { AuditEvent } from "../lib/api";
import { eventNames, fullTime } from "../lib/format";
import { useDebounced, useLoad, useTitle } from "../lib/hooks";

const pageSize = 50;
const entityTypes = ["notebook", "notebook_revision", "moderation_flag", "team", "user"];

export function Audit() {
  const [query, setQuery] = useState("");
  const [eventType, setEventType] = useState("");
  const [entityType, setEntityType] = useState("");
  const [offset, setOffset] = useState(0);
  const params = new URLSearchParams({ q: useDebounced(query.trim()), event_type: eventType, entity_type: entityType, limit: String(pageSize), offset: String(offset) });
  const { data, error } = useLoad<{ events: AuditEvent[]; total: number }>(`/admin/audit?${params}`);
  useTitle("Audit log");

  /** Every new filter starts at the first page again. */
  const filterBy = (set: (value: string) => void) => (event: { target: { value: string } }) => {
    set(event.target.value);
    setOffset(0);
  };

  return (
    <>
      <PageHeader title="Audit log" intro="Every change and sign-in, newest first." />
      <div className="mb-5 flex flex-wrap gap-2">
        <input type="search" aria-label="Search the log" placeholder="Search people and details" value={query} onChange={filterBy(setQuery)} className="input sm:w-72" />
        <select aria-label="Event" value={eventType} onChange={filterBy(setEventType)} className="input sm:w-auto">
          <option value="">Any event</option>
          {Object.keys(eventNames).map((name) => <option key={name} value={name}>{name}</option>)}
        </select>
        <select aria-label="Changed item" value={entityType} onChange={filterBy(setEntityType)} className="input sm:w-auto">
          <option value="">Any item</option>
          {entityTypes.map((name) => <option key={name} value={name}>{name}</option>)}
        </select>
      </div>
      {data && <ErrorNote error={error} />}
      {!data && <Waiting error={error} />}
      {data?.total === 0 && <Empty title="No events match" />}
      {data && data.total > 0 && (
        <>
          <Events events={data.events} />
          <div className="mt-4 flex flex-wrap items-center justify-between gap-3">
            <p className="tabular-nums">{offset + 1} to {offset + data.events.length} of {data.total} events</p>
            <div className="flex gap-2">
              <Button disabled={offset === 0} onClick={() => setOffset(offset - pageSize)}>Newer</Button>
              <Button disabled={offset + data.events.length >= data.total} onClick={() => setOffset(offset + pageSize)}>Older</Button>
            </div>
          </div>
        </>
      )}
    </>
  );
}

function Events({ events }: { events: AuditEvent[] }) {
  const [openId, setOpenId] = useState<number>();
  return (
    <div className="overflow-x-auto rounded-lg border border-line">
      <table className="w-full min-w-[46rem] text-left font-mono text-xs">
        <thead className="bg-card font-sans text-sm text-zinc-400">
          <tr>{["Time", "Person", "Event", "Item", "Details"].map((name) => <th key={name} scope="col" className="px-4 py-2.5 font-medium">{name}</th>)}</tr>
        </thead>
        <tbody>
          {events.map((event) => (
            <Fragment key={event.id}>
              <tr className="border-t border-line hover:bg-card">
                <td className="px-4 py-2.5 whitespace-nowrap text-zinc-400">{fullTime(event.createdAt)}</td>
                <td className="px-4 py-2.5">{event.actorEmail || "system"}</td>
                <td className="px-4 py-2.5 text-zinc-100">{event.eventType}</td>
                <td className="px-4 py-2.5 whitespace-nowrap">{event.entityType} {event.entityId}</td>
                <td className="px-4 py-2.5">
                  <button type="button" aria-expanded={openId === event.id} onClick={() => setOpenId(openId === event.id ? undefined : event.id)} className="link">
                    {openId === event.id ? "Hide" : "Show"}
                  </button>
                </td>
              </tr>
              {openId === event.id && (
                <tr className="bg-card">
                  <td colSpan={5} className="px-4 pb-4"><pre className="overflow-x-auto rounded border border-line bg-canvas p-3 leading-5 whitespace-pre-wrap">{pretty(event.details)}</pre></td>
                </tr>
              )}
            </Fragment>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function pretty(details: string): string {
  try {
    return JSON.stringify(JSON.parse(details), null, 2);
  } catch {
    return details || "No details";
  }
}
