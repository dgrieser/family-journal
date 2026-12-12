import { useCallback, useEffect, useRef, useState } from 'react';
import { extractError } from '../utils/apiError';

interface AsyncState<T> {
  data: T | null;
  loading: boolean;
  error: string | null;
  /** Dependencies the data belongs to; data of other dependencies is never returned. */
  key: string;
}

/**
 * Loads data on mount and when deps change.
 *   const { data, loading, error, reload, setData } = useAsync(() => api.get('/x').then(r => r.data), [id]);
 * reload() resolves when the new data has arrived.
 */
export function useAsync<T>(fn: () => Promise<T>, deps: unknown[]) {
  const key = JSON.stringify(deps);
  const [state, setState] = useState<AsyncState<T>>({ data: null, loading: true, error: null, key });
  const [version, setVersion] = useState(0);
  const waiting = useRef<(() => void)[]>([]);

  useEffect(() => {
    let cancelled = false;
    const flush = () => {
      const list = waiting.current;
      waiting.current = [];
      list.forEach((resolve) => resolve());
    };
    fn().then(
      (data) => {
        if (cancelled) return;
        setState({ data, loading: false, error: null, key });
        flush();
      },
      (err: unknown) => {
        if (cancelled) return;
        // Keep the shown data only on transient errors (network, timeout, rate limit,
        // server); a 4xx such as lost access hides it.
        const status = (err as { response?: { status?: number } } | null)?.response?.status;
        const transient = status == null || status === 408 || status === 429 || status >= 500;
        setState((s) => ({ data: transient && s.key === key ? s.data : null, loading: false, error: extractError(err, 'Error'), key }));
        flush();
      },
    );
    return () => {
      cancelled = true;
    };
    // fn changes on every render; deps decide when to reload.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, version]);

  const reload = useCallback(
    () =>
      new Promise<void>((resolve) => {
        waiting.current.push(resolve);
        setState((s) => ({ ...s, loading: true }));
        setVersion((v) => v + 1);
      }),
    [],
  );

  // Accepts a value or an updater (for changes that apply later, e.g. after a save).
  const setData = useCallback(
    (data: T | null | ((prev: T | null) => T | null)) =>
      setState((s) => ({ ...s, data: typeof data === 'function' ? (data as (prev: T | null) => T | null)(s.data) : data })),
    [],
  );

  // After a dependency change, stale data of the previous request is hidden until the new data arrives.
  const current = state.key === key;
  return { data: current ? state.data : null, loading: state.loading || !current, error: current ? state.error : null, reload, setData };
}
