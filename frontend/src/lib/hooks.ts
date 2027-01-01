import { useCallback, useEffect, useState } from "react";
import { ApiError, api } from "./api";

function asApiError(error: unknown): ApiError {
  return error instanceof ApiError ? error : new ApiError(0, "internal", "Something went wrong. Reload the page and try again.");
}

/** Loads a path and keeps the last answer on screen while a newer one is on its way. */
export function useLoad<T>(path: string) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState<ApiError>();
  const [version, setVersion] = useState(0);

  useEffect(() => {
    let current = true;
    api.get<T>(path).then(
      (answer) => {
        if (!current) return;
        setData(answer);
        setError(undefined);
      },
      (reason) => {
        if (current) setError(asApiError(reason));
      },
    );
    return () => {
      current = false;
    };
  }, [path, version]);

  const reload = useCallback(() => setVersion((n) => n + 1), []);
  return { data, error, reload };
}

/** Runs one change at a time and keeps its error for the form that started it. */
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError>();

  async function run(work: () => Promise<unknown>) {
    setBusy(true);
    setError(undefined);
    try {
      await work();
    } catch (reason) {
      setError(asApiError(reason));
    } finally {
      setBusy(false);
    }
  }
  return { run, busy, error };
}

export function useDebounced<T>(value: T, delay = 250): T {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), delay);
    return () => clearTimeout(timer);
  }, [value, delay]);
  return settled;
}

export function useTitle(title: string) {
  useEffect(() => {
    document.title = `${title} | ControlPlane`;
  }, [title]);
}
