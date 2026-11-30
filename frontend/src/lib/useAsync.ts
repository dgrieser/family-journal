import { useCallback, useEffect, useRef, useState } from 'react';
import { extractError } from '../utils/apiError';

interface AsyncState<T> {
  data: T | null;
  loading: boolean;
  error: string | null;
}

/**
 * Loads data on mount and when deps change.
 *   const { data, loading, error, reload, setData } = useAsync(() => api.get('/x').then(r => r.data), [id]);
 * reload() resolves when the new data has arrived.
 */
export function useAsync<T>(fn: () => Promise<T>, deps: unknown[]) {
  const [state, setState] = useState<AsyncState<T>>({ data: null, loading: true, error: null });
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
        setState({ data, loading: false, error: null });
        flush();
      },
      (err: unknown) => {
        if (cancelled) return;
        setState((s) => ({ ...s, loading: false, error: extractError(err, 'Error') }));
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

  const setData = useCallback((data: T | null) => setState((s) => ({ ...s, data })), []);

  return { data: state.data, loading: state.loading, error: state.error, reload, setData };
}
