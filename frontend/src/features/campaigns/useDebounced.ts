import { useEffect, useState } from 'react';

/** Returns value after it stayed unchanged for ms milliseconds. */
export const useDebounced = <T>(value: T, ms: number) => {
  const [v, setV] = useState(value);
  useEffect(() => {
    const id = setTimeout(() => setV(value), ms);
    return () => clearTimeout(id);
  }, [value, ms]);
  return v;
};
