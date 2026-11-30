import { useEffect, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Home } from 'lucide-react';
import api from '../api';
import { useAuthStore } from '../store';
import { Alert, Button, Card, Spinner } from '../ui';
import { extractError } from '../utils/apiError';
import { APP_ROUTES } from '../constants/routes';

interface InviteInfo {
  family_name: string;
  role: string;
  email: string;
  expires_at: string;
}

/** Landing page of an invitation link: join directly when logged in, else register or log in. */
export const InviteAccept = () => {
  const { token = '' } = useParams();
  const { t } = useTranslation('family');
  const navigate = useNavigate();
  const { user, initialized, refresh } = useAuthStore();
  const [info, setInfo] = useState<InviteInfo | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api
      .get<InviteInfo>(`/invites/${token}`)
      .then((r) => setInfo(r.data))
      .catch((err) => setError(extractError(err, t('invite_invalid'))));
  }, [token, t]);

  const accept = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post(`/invites/${token}/accept`);
      await refresh();
      navigate(APP_ROUTES.ROOT);
    } catch (err) {
      setError(extractError(err, t('invite_invalid')));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center bg-slate-50 p-4">
      <Card className="w-full max-w-md">
        <div className="flex items-center gap-2 mb-4 text-stone-900">
          <Home size={20} className="text-violet-600" />
          <h1 className="text-lg font-semibold">{t('invite_title')}</h1>
        </div>
        {!info && !error && <Spinner />}
        {error && <Alert tone="error">{error}</Alert>}
        {info && (
          <div className="space-y-4">
            <p className="text-sm text-stone-600">{t('invite_body', { family: info.family_name, role: t(`role_${info.role}`) })}</p>
            {!initialized ? (
              <Spinner />
            ) : user ? (
              <>
                <p className="text-xs text-stone-500">{t('invite_logged_in_as', { email: user.email })}</p>
                <Button className="w-full" loading={busy} onClick={accept}>
                  {t('invite_accept')}
                </Button>
              </>
            ) : (
              <div className="flex flex-col gap-2">
                <Link to={`${APP_ROUTES.AUTH_REGISTER}?invite=${encodeURIComponent(token)}`}>
                  <Button className="w-full">{t('invite_register')}</Button>
                </Link>
                <Link to={`${APP_ROUTES.AUTH_LOGIN}?next=${encodeURIComponent(`/invite/${token}`)}`}>
                  <Button variant="secondary" className="w-full">
                    {t('invite_login')}
                  </Button>
                </Link>
              </div>
            )}
          </div>
        )}
      </Card>
    </div>
  );
};
