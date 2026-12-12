import { Suspense, useCallback, useEffect, useState } from 'react';
import { useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import api from '../api';
import { shareViews } from '../features/registry';
import { Alert, Card, Spinner } from '../ui';

interface ShareResponse {
  permission: 'read' | 'check';
  target_type: string;
  data: unknown;
}

/** Public page for share links (/s/:token); renders the view registered for the target type. */
export const SharePublic = () => {
  const { token = '' } = useParams();
  const { t } = useTranslation();
  // The result belongs to one token; a revoked or expired link (any non-transient error,
  // like useAsync) hides the shown data, a transient error keeps it.
  const [result, setResult] = useState<{ token: string; data: ShareResponse | null } | null>(null);
  const [version, setVersion] = useState(0);
  const load = useCallback(() => setVersion((v) => v + 1), []);
  useEffect(() => {
    const controller = new AbortController();
    api.get<ShareResponse>(`/public/share/${token}`, { signal: controller.signal }).then(
      ({ data }) => {
        if (!controller.signal.aborted) setResult({ token, data });
      },
      (err: unknown) => {
        if (controller.signal.aborted) return;
        const status = (err as { response?: { status?: number } } | null)?.response?.status;
        const transient = status == null || status === 408 || status === 429 || status >= 500;
        setResult((r) => (transient && r?.token === token && r.data ? r : { token, data: null }));
      },
    );
    return () => controller.abort();
  }, [token, version]);
  const res = result?.token === token ? result.data : null;
  const failed = result?.token === token && result.data === null;

  const View = res ? shareViews[res.target_type] : undefined;
  return (
    <div className="min-h-screen bg-slate-50 p-4 md:p-8">
      <div className="max-w-2xl mx-auto">
        <div className="mb-6 text-center" style={{ fontFamily: 'var(--font-display)' }}>
          <span className="text-xs font-medium tracking-[0.35em] uppercase text-violet-500">Family</span>
          <div className="text-3xl font-bold text-stone-900 leading-none">Journal</div>
        </div>
        {failed && <Alert tone="error">{t('share_not_found')}</Alert>}
        {!res && !failed && <Spinner />}
        {res && View && (
          <Suspense fallback={<Spinner />}>
            <View token={token} permission={res.permission} data={res.data} reload={load} />
          </Suspense>
        )}
        {res && !View && (
          <Card>
            <pre className="text-xs whitespace-pre-wrap">{JSON.stringify(res.data, null, 2)}</pre>
          </Card>
        )}
      </div>
    </div>
  );
};
