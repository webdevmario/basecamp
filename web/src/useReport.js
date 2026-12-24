import { useCallback, useEffect, useState } from "react";

/**
 * Loads a report from `basecamp serve`: { data, error, loading, reload }. When a check fails, the last
 * good report stays and `error` says why. `every` (ms) checks again on a timer, `missing` is the message
 * for a report that doesn't exist yet, and `auto: false` waits for the page to call `reload`.
 */
export function useReport(url, { every, missing, auto = true } = {}) {
  const [state, setState] = useState({ data: null, error: null, loading: true });
  const reload = useCallback(async () => {
    setState((s) => ({ ...s, loading: true }));
    try {
      const r = await fetch(url, { cache: "no-store" });
      if (!r.ok) throw new Error(r.status === 404 && missing ? missing : `basecamp API answered ${r.status}`);
      const data = await r.json();
      setState({ data, error: null, loading: false });
    } catch (err) {
      setState((s) => ({ ...s, error: err.message, loading: false }));
    }
  }, [url, missing]);
  useEffect(() => {
    if (!auto) return;
    void reload();
    if (!every) return;
    const id = setInterval(() => void reload(), every);
    return () => clearInterval(id);
  }, [auto, every, reload]);
  return { ...state, reload };
}
