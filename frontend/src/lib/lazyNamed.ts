import { lazy, type ComponentType } from 'react';

type PropsOf<C> = C extends ComponentType<infer P> ? P : never;

/**
 * React.lazy for a named export: the module loads in its own chunk the first
 * time the component renders. Render it below a Suspense boundary.
 */
export const lazyNamed = <M, K extends keyof M>(load: () => Promise<M>, name: K) =>
  lazy(() => load().then((m) => ({ default: m[name] as ComponentType<PropsOf<M[K]>> })));
