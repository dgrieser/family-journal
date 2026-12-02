import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Copy, Home, Mail, Save, Sparkles, Trash2, UserPlus } from 'lucide-react';
import api from '../api';
import { useAuthStore, useCan, useFeatures } from '../store';
import type { Family, FamilyInvite, FamilyMember, MemberRole } from '../types';
import { userName } from '../types';
import { Alert, Badge, Button, Card, Checkbox, Field, Input, PageHeader, SectionTitle, Select, Spinner } from '../ui';
import { useAsync } from '../lib/useAsync';
import { formatDate } from '../lib/format';
import { extractError } from '../utils/apiError';
import { ConfirmDialog } from '../components/ConfirmDialog';

const ROLES: MemberRole[] = ['owner', 'parent', 'caregiver', 'viewer'];

const SUBDIVISIONS: Record<string, string[]> = {
  DE: ['DE-BW', 'DE-BY', 'DE-BE', 'DE-BB', 'DE-HB', 'DE-HH', 'DE-HE', 'DE-MV', 'DE-NI', 'DE-NW', 'DE-RP', 'DE-SL', 'DE-SN', 'DE-ST', 'DE-SH', 'DE-TH'],
  AT: ['AT-1', 'AT-2', 'AT-3', 'AT-4', 'AT-5', 'AT-6', 'AT-7', 'AT-8', 'AT-9'],
  CH: ['CH-AG', 'CH-AI', 'CH-AR', 'CH-BE', 'CH-BL', 'CH-BS', 'CH-FR', 'CH-GE', 'CH-GL', 'CH-GR', 'CH-JU', 'CH-LU', 'CH-NE', 'CH-NW', 'CH-OW', 'CH-SG', 'CH-SH', 'CH-SO', 'CH-SZ', 'CH-TG', 'CH-TI', 'CH-UR', 'CH-VD', 'CH-VS', 'CH-ZG', 'CH-ZH'],
};

const roleTone = (r: MemberRole) => (r === 'owner' ? 'violet' : r === 'parent' ? 'blue' : r === 'caregiver' ? 'green' : 'stone');

/** Remounts the settings when the family changes, so drafts and invite links of the
 * previous family are dropped. */
export const FamilyPage = () => {
  const familyId = useAuthStore((s) => s.user?.family?.id);
  return <FamilySettings key={familyId} />;
};

const FamilySettings = () => {
  const { t } = useTranslation('family');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const { user, refresh } = useAuthStore();
  const features = useFeatures((s) => s.features);
  const loadFeatures = useFeatures((s) => s.load);
  const data = useAsync(() => api.get<{ family: Family; members: FamilyMember[] }>('/family').then((r) => r.data), []);
  const invites = useAsync(() => (can('family.invite') ? api.get<FamilyInvite[]>('/family/invites').then((r) => r.data) : Promise.resolve([])), [user?.member_role]);
  const [form, setForm] = useState<Partial<Family> | null>(null);
  const [message, setMessage] = useState<{ tone: 'success' | 'error'; text: string } | null>(null);
  const [invite, setInvite] = useState({ email: '', role: 'parent' as MemberRole, relationship: '' });
  const [inviteLink, setInviteLink] = useState<string | null>(null);
  const [removeId, setRemoveId] = useState<number | null>(null);

  const family = data.data?.family;
  const current = form ?? family ?? null;
  const manage = can('family.manage');

  const saveFamily = async (e: FormEvent) => {
    e.preventDefault();
    if (!current) return;
    try {
      await api.put('/family', {
        name: current.name,
        timezone: current.timezone,
        currency: current.currency,
        country: current.country,
        subdivision: current.subdivision ?? '',
        llm_enabled: current.llm_enabled,
      });
      setForm(null);
      setMessage({ tone: 'success', text: tc('saved') });
      await Promise.all([data.reload(), refresh(), loadFeatures()]);
    } catch (err) {
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
    }
  };

  const sendInvite = async (e: FormEvent) => {
    e.preventDefault();
    try {
      const res = await api.post<{ link: string }>('/family/invites', { ...invite, relationship: invite.relationship || null });
      setInviteLink(res.data.link);
      setInvite({ email: '', role: 'parent', relationship: '' });
      void invites.reload();
    } catch (err) {
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
    }
  };

  const changeRole = async (m: FamilyMember, role: MemberRole) => {
    try {
      await api.patch(`/family/members/${m.id}`, { role, relationship: m.relationship });
      await Promise.all([data.reload(), refresh(), invites.reload()]);
    } catch (err) {
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
    }
  };

  const removeMember = async () => {
    if (removeId == null) return;
    try {
      await api.delete(`/family/members/${removeId}`);
      setRemoveId(null);
      // Leaving moves the user into a new family: refresh role, capabilities and flags too.
      await Promise.all([data.reload(), refresh(), loadFeatures()]);
    } catch (err) {
      setRemoveId(null);
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
    }
  };

  if (data.loading && !data.data) return <Spinner />;
  if (!current) return <Alert tone="error">{data.error}</Alert>;

  const set = (patch: Partial<Family>) => setForm({ ...current, ...patch });
  const subdivisions = SUBDIVISIONS[current.country || 'DE'] ?? [];

  return (
    <div className="max-w-4xl space-y-6">
      <PageHeader title={t('title')} icon={<Home size={20} />} subtitle={t('subtitle')} />
      {message && (
        <Alert tone={message.tone} onDismiss={() => setMessage(null)}>
          {message.text}
        </Alert>
      )}

      <Card>
        <SectionTitle>{t('settings')}</SectionTitle>
        <form onSubmit={saveFamily} className="grid sm:grid-cols-2 gap-4">
          <Field label={t('name')} className="sm:col-span-2">
            <Input value={current.name ?? ''} disabled={!manage} onChange={(e) => set({ name: e.target.value })} required />
          </Field>
          <Field label={t('timezone')}>
            <Input value={current.timezone ?? ''} disabled={!manage} onChange={(e) => set({ timezone: e.target.value })} placeholder="Europe/Berlin" />
          </Field>
          <Field label={t('currency')}>
            <Input value={current.currency ?? ''} disabled={!manage} maxLength={3} onChange={(e) => set({ currency: e.target.value.toUpperCase() })} />
          </Field>
          <Field label={t('country')}>
            <Select value={current.country ?? 'DE'} disabled={!manage} onChange={(e) => set({ country: e.target.value, subdivision: null })}>
              {['DE', 'AT', 'CH', 'NL', 'BE', 'LU', 'FR', 'IT', 'PL', 'CZ', 'DK'].map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('subdivision')} hint={t('subdivision_hint')}>
            {subdivisions.length > 0 ? (
              <Select value={current.subdivision ?? ''} disabled={!manage} onChange={(e) => set({ subdivision: e.target.value || null })}>
                <option value="">–</option>
                {subdivisions.map((s) => (
                  <option key={s} value={s}>
                    {t(`sub_${s}`, { defaultValue: s })}
                  </option>
                ))}
              </Select>
            ) : (
              <Input value={current.subdivision ?? ''} disabled={!manage} onChange={(e) => set({ subdivision: e.target.value })} />
            )}
          </Field>
          <div className="sm:col-span-2 rounded-md border border-stone-200 bg-stone-50 p-3">
            <Checkbox
              label={
                <span className="inline-flex items-center gap-1.5">
                  <Sparkles size={14} className="text-violet-500" /> {t('llm_enabled')}
                </span>
              }
              checked={!!current.llm_enabled}
              disabled={!manage || !features?.llm}
              onChange={(e) => set({ llm_enabled: e.target.checked })}
            />
            <p className="text-xs text-stone-500 mt-1.5 ml-6">{features?.llm ? t('llm_hint') : t('llm_not_configured')}</p>
          </div>
          {manage && (
            <div className="sm:col-span-2">
              <Button type="submit" icon={<Save size={15} />} disabled={!form}>
                {tc('save')}
              </Button>
            </div>
          )}
        </form>
      </Card>

      <Card>
        <SectionTitle>{t('members')}</SectionTitle>
        <ul className="divide-y divide-stone-100">
          {(data.data?.members ?? []).map((m) => (
            <li key={m.id} className="py-3 flex flex-col sm:flex-row sm:items-center gap-2 sm:gap-4">
              <div className="flex-1 min-w-0">
                <div className="text-sm font-medium text-stone-900 truncate">
                  {userName(m)} {m.user_id === user?.id && <span className="text-stone-400 font-normal">({t('you')})</span>}
                </div>
                <div className="text-xs text-stone-500 truncate">
                  {m.email}
                  {m.relationship && <> · {m.relationship}</>}
                </div>
              </div>
              {manage ? (
                <Select className="sm:w-44" value={m.role} onChange={(e) => changeRole(m, e.target.value as MemberRole)}>
                  {ROLES.map((r) => (
                    <option key={r} value={r}>
                      {t(`role_${r}`)}
                    </option>
                  ))}
                </Select>
              ) : (
                <Badge tone={roleTone(m.role)}>{t(`role_${m.role}`)}</Badge>
              )}
              {(manage || m.user_id === user?.id) && (
                <Button variant="ghost" size="sm" icon={<Trash2 size={13} />} onClick={() => setRemoveId(m.id)}>
                  {m.user_id === user?.id ? t('leave') : t('remove')}
                </Button>
              )}
            </li>
          ))}
        </ul>
        <p className="text-xs text-stone-500 mt-3">{t('roles_help')}</p>
      </Card>

      {can('family.invite') && (
        <Card>
          <SectionTitle>{t('invite')}</SectionTitle>
          <form onSubmit={sendInvite} className="grid sm:grid-cols-[1fr_170px_170px_auto] gap-3 items-end">
            <Field label={t('email')}>
              <Input type="email" required value={invite.email} onChange={(e) => setInvite({ ...invite, email: e.target.value })} />
            </Field>
            <Field label={t('role')}>
              <Select value={invite.role} onChange={(e) => setInvite({ ...invite, role: e.target.value as MemberRole })}>
                {ROLES.filter((r) => r !== 'owner' || user?.member_role === 'owner').map((r) => (
                  <option key={r} value={r}>
                    {t(`role_${r}`)}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('relationship')}>
              <Input value={invite.relationship} placeholder={t('relationship_placeholder')} onChange={(e) => setInvite({ ...invite, relationship: e.target.value })} />
            </Field>
            <Button type="submit" icon={<UserPlus size={15} />}>
              {t('send_invite')}
            </Button>
          </form>
          {inviteLink && (
            <div className="mt-3 space-y-2">
              <Alert tone="success">{features?.smtp ? t('invite_sent') : t('invite_created_no_mail')}</Alert>
              <div className="flex gap-2">
                <Input readOnly value={inviteLink} onFocus={(e) => e.currentTarget.select()} />
                <Button variant="secondary" icon={<Copy size={15} />} onClick={() => navigator.clipboard?.writeText(inviteLink)}>
                  {tc('share_link_copy')}
                </Button>
              </div>
            </div>
          )}
          {(invites.data ?? []).length > 0 && (
            <ul className="mt-4 divide-y divide-stone-100 border-t border-stone-100">
              {(invites.data ?? []).map((inv) => (
                <li key={inv.id} className="py-2 flex items-center gap-3 text-sm">
                  <Mail size={14} className="text-stone-400" />
                  <span className="flex-1 truncate">{inv.email}</span>
                  <Badge tone={roleTone(inv.role)}>{t(`role_${inv.role}`)}</Badge>
                  <span className="text-xs text-stone-500 hidden sm:inline">
                    {t('expires')} {formatDate(inv.expires_at)}
                  </span>
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<Trash2 size={13} />}
                    onClick={async () => {
                      await api.delete(`/family/invites/${inv.id}`);
                      void invites.reload();
                    }}
                  >
                    {tc('delete')}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </Card>
      )}
      <ConfirmDialog open={removeId != null} onCancel={() => setRemoveId(null)} onConfirm={removeMember} title={t('remove_confirm')} body={t('remove_confirm_body')} confirmLabel={t('remove')} />
    </div>
  );
};
