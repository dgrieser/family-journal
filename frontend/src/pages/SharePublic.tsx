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
  const [res, setRes] = useState<ShareResponse | null>(null);
  const [failed, setFailed] = useState(false);

  const load = useCallback(() => {
    api
      .get<ShareResponse>(`/public/share/${token}`)
      .then((r) => setRes(r.data))
      .catch(() => setFailed(true));
  }, [token]);

  useEffect(() => load(), [load]);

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
