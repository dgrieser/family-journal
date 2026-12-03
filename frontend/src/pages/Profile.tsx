import { useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Bell, Download, KeyRound, Save, User } from 'lucide-react';
import api from '../api';
import { useAuthStore, useFeatures } from '../store';
import { API_ROUTES } from '../constants/routes';
import { Alert, Button, Card, Field, Input, PageHeader, SectionTitle, Select } from '../ui';
import { useAsync } from '../lib/useAsync';
import { downloadFile } from '../lib/download';
import { extractError } from '../utils/apiError';

interface Pref {
  kind: string;
  in_app: boolean;
  email: boolean;
}

export const Profile = () => {
  const { t, i18n } = useTranslation();
  const { user, refresh } = useAuthStore();
  const features = useFeatures((s) => s.features);
  const [email, setEmail] = useState(user?.email || '');
  const [displayName, setDisplayName] = useState(user?.display_name || '');
  const [locale, setLocale] = useState(user?.locale || i18n.language);
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [message, setMessage] = useState<{ tone: 'success' | 'error'; text: string } | null>(null);
  const [exporting, setExporting] = useState(false);
  const prefs = useAsync(() => api.get<Pref[]>('/notification-prefs').then((r) => r.data), []);

  const show = (tone: 'success' | 'error', text: string) => setMessage({ tone, text });

  const saveAccount = async (e: FormEvent) => {
    e.preventDefault();
    try {
      await api.put(API_ROUTES.AUTH_PROFILE, { email, display_name: displayName, locale });
      if (locale !== i18n.language) await i18n.changeLanguage(locale);
      await refresh();
      show('success', t('success'));
    } catch (err) {
      show('error', extractError(err, t('error')));
    }
  };

  const savePassword = async (e: FormEvent) => {
    e.preventDefault();
    try {
      await api.put(API_ROUTES.AUTH_PROFILE, { currentPassword, newPassword });
      setCurrentPassword('');
      setNewPassword('');
      show('success', t('success'));
    } catch (err) {
      show('error', extractError(err, t('error')));
    }
  };

  // Per kind: the last saved and the last chosen state, and a queue of pending saves.
  const prefWrites = useRef(new Map<string, { saved: Pref; desired: Pref; tail: Promise<void> }>());
  const togglePref = (kind: string, field: 'in_app' | 'email', value: boolean) => {
    const current = (prefs.data ?? []).find((p) => p.kind === kind);
    if (!current) return;
    const write = prefWrites.current.get(kind) ?? { saved: current, desired: current, tail: Promise.resolve() };
    const changed = { ...write.desired, [field]: value };
    write.desired = changed;
    prefWrites.current.set(kind, write);
    const showDesired = () => prefs.setData((rows) => (rows ?? []).map((p) => (p.kind === kind ? write.desired : p)));
    showDesired();
    // Only the changed kind is sent, so saves of different kinds never overwrite each
    // other; saves of the same kind run one after another, so the last choice wins.
    write.tail = write.tail.then(async () => {
      try {
        await api.put<Pref[]>('/notification-prefs', [changed]);
        write.saved = changed;
      } catch (err) {
        show('error', extractError(err, t('error')));
        if (write.desired === changed) {
          write.desired = write.saved;
          showDesired();
        }
      }
    });
  };

  const exportData = async () => {
    setExporting(true);
    try {
      await downloadFile('/auth/export', undefined, 'family-journal-export.zip');
    } catch (err) {
      show('error', extractError(err, t('error')));
    } finally {
      setExporting(false);
    }
  };

  return (
    <div className="max-w-3xl space-y-6">
      <PageHeader title={t('profile')} icon={<User size={20} />} />
      {message && (
        <Alert tone={message.tone} onDismiss={() => setMessage(null)}>
          {message.text}
        </Alert>
      )}

      <Card>
        <SectionTitle>{t('account')}</SectionTitle>
        <form onSubmit={saveAccount} className="grid sm:grid-cols-2 gap-4">
          <Field label={t('display_name')} hint={t('display_name_hint')}>
            <Input value={displayName} maxLength={120} onChange={(e) => setDisplayName(e.target.value)} />
          </Field>
          <Field label={t('email')}>
            <Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
          </Field>
          <Field label={t('language')}>
            <Select value={locale} onChange={(e) => setLocale(e.target.value)}>
              <option value="de">Deutsch</option>
              <option value="en">English</option>
            </Select>
          </Field>
          <div className="sm:col-span-2">
            <Button type="submit" icon={<Save size={15} />}>
              {t('save')}
            </Button>
          </div>
        </form>
      </Card>

      <Card>
        <SectionTitle>{t('password_section')}</SectionTitle>
        <form onSubmit={savePassword} className="grid sm:grid-cols-2 gap-4">
          <Field label={t('current_password')}>
            <Input type="password" autoComplete="current-password" value={currentPassword} onChange={(e) => setCurrentPassword(e.target.value)} required />
          </Field>
          <Field label={t('new_password')}>
            <Input type="password" autoComplete="new-password" minLength={6} value={newPassword} onChange={(e) => setNewPassword(e.target.value)} required />
          </Field>
          <div className="sm:col-span-2">
            <Button type="submit" variant="secondary" icon={<KeyRound size={15} />}>
              {t('update')}
            </Button>
          </div>
        </form>
      </Card>

      <Card>
        <SectionTitle>
          <span className="inline-flex items-center gap-1.5">
            <Bell size={14} /> {t('notification_settings')}
          </span>
        </SectionTitle>
        {!features?.smtp && <p className="text-xs text-stone-500 mb-3">{t('email_not_configured')}</p>}
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead>
              <tr className="text-left text-xs text-stone-500">
                <th className="py-1.5 font-medium" />
                <th className="py-1.5 font-medium w-24 text-center">{t('in_app')}</th>
                <th className="py-1.5 font-medium w-24 text-center">{t('by_email')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-stone-100">
              {(prefs.data ?? []).map((p) => (
                <tr key={p.kind}>
                  <td className="py-2 text-stone-700">{t(`kind_${p.kind}`, { defaultValue: p.kind })}</td>
                  <td className="py-2 text-center">
                    <input type="checkbox" className="h-4 w-4 accent-violet-600" checked={p.in_app} onChange={(e) => togglePref(p.kind, 'in_app', e.target.checked)} />
                  </td>
                  <td className="py-2 text-center">
                    <input type="checkbox" className="h-4 w-4 accent-violet-600" disabled={!features?.smtp} checked={p.email} onChange={(e) => togglePref(p.kind, 'email', e.target.checked)} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>

      <Card>
        <SectionTitle>{t('data_export')}</SectionTitle>
        <p className="text-sm text-stone-500 mb-3">{t('data_export_hint')}</p>
        <Button variant="secondary" icon={<Download size={15} />} loading={exporting} onClick={exportData}>
          {t('data_export_button')}
        </Button>
      </Card>
    </div>
  );
};
