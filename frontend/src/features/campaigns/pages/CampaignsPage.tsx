import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import { BookUser, CalendarCheck, ChevronRight, PhoneCall, Plus } from 'lucide-react';
import { Alert, Badge, Button, EmptyState, PageHeader, Spinner, Tabs } from '../../../ui';
import { useAsync } from '../../../lib/useAsync';
import { formatDate } from '../../../lib/format';
import { useCan } from '../../../store';
import { campaignsApi } from '../api';
import type { CampaignSummary, EntryStatus } from '../types';
import { ENTRY_STATUSES } from '../types';
import { entryStatusTone, whenText } from '../utils';
import { CampaignStatusBadge } from '../components/Badges';
import { CampaignDialog } from '../components/Dialogs';

const barColor: Record<string, string> = {
  stone: 'bg-stone-300',
  amber: 'bg-amber-400',
  blue: 'bg-blue-400',
  sky: 'bg-sky-400',
  violet: 'bg-violet-400',
  green: 'bg-emerald-500',
  red: 'bg-red-400',
};

/** Stacked bar of entry statuses. */
const StatusBar = ({ counts, total }: { counts: Record<EntryStatus, number>; total: number }) => {
  const { t } = useTranslation('campaigns');
  if (total === 0) return null;
  return (
    <div className="flex h-2 rounded-full overflow-hidden bg-stone-100" role="img" aria-label={ENTRY_STATUSES.filter((s) => counts[s]).map((s) => `${t(`status_${s}`)}: ${counts[s]}`).join(', ')}>
      {ENTRY_STATUSES.filter((s) => counts[s]).map((s) => (
        <div key={s} className={barColor[entryStatusTone[s]]} style={{ width: `${(counts[s] / total) * 100}%` }} />
      ))}
    </div>
  );
};

const CampaignCard = ({ c }: { c: CampaignSummary }) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  return (
    <Link to={`/campaigns/${c.id}`} className="block rounded-lg border border-stone-200 bg-white p-4 hover:border-violet-300 transition-colors">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="font-semibold text-stone-900 break-words">{c.title}</div>
          <div className="text-xs text-stone-500 mt-0.5">
            {[c.person_name, t('started_on', { date: formatDate(c.started_at) })].filter(Boolean).join(' · ')}
          </div>
        </div>
        <div className="flex items-center gap-1 shrink-0">
          <CampaignStatusBadge status={c.status} />
          <ChevronRight size={16} className="text-stone-300" />
        </div>
      </div>
      <div className="mt-3">
        <StatusBar counts={c.counts} total={c.entries_total} />
      </div>
      <div className="mt-2 flex flex-wrap gap-1.5">
        {ENTRY_STATUSES.filter((s) => c.counts[s]).map((s) => (
          <Badge key={s} tone={entryStatusTone[s]}>
            {t(`status_${s}`)} {c.counts[s]}
          </Badge>
        ))}
        {c.entries_total === 0 && <span className="text-xs text-stone-500">{t('no_contacts_yet')}</span>}
      </div>
      <div className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-stone-600">
        {c.due_now > 0 && <span className="font-medium text-red-700">{t('due_now_count', { count: c.due_now })}</span>}
        {c.next_due_at && c.due_now === 0 && <span>{t('next_due', { when: whenText(c.next_due_at, tc('today')) })}</span>}
        <span className="inline-flex items-center gap-1">
          <CalendarCheck size={13} /> {t('appointments_count', { count: c.appointment_count })}
        </span>
        <span>{t('attempts_count', { count: c.attempts })}</span>
      </div>
    </Link>
  );
};

export const CampaignsPage = () => {
  const { t } = useTranslation('campaigns');
  const can = useCan();
  const navigate = useNavigate();
  const [filter, setFilter] = useState<'active' | 'archived'>('active');
  const [creating, setCreating] = useState(false);
  const list = useAsync(() => campaignsApi.list(filter), [filter]);
  const canWrite = can('campaigns.write');

  return (
    <div className="max-w-3xl">
      <PageHeader
        title={t('title')}
        icon={<PhoneCall size={20} />}
        subtitle={t('subtitle')}
        actions={
          <>
            <Button variant="secondary" icon={<BookUser size={15} />} onClick={() => navigate('/contacts')}>
              {t('nav_contacts')}
            </Button>
            {canWrite && (
              <Button icon={<Plus size={15} />} onClick={() => setCreating(true)}>
                {t('campaign_new')}
              </Button>
            )}
          </>
        }
      />
      <Tabs
        value={filter}
        onChange={setFilter}
        items={[
          { value: 'active', label: t('filter_active') },
          { value: 'archived', label: t('filter_archived') },
        ]}
      />
      {list.error && <Alert tone="error">{list.error}</Alert>}
      {list.loading && !list.data ? (
        <Spinner />
      ) : (list.data ?? []).length === 0 ? (
        <EmptyState
          icon={<PhoneCall size={32} />}
          title={filter === 'active' ? t('empty_title') : t('empty_archived')}
          action={
            filter === 'active' && canWrite ? (
              <Button icon={<Plus size={15} />} onClick={() => setCreating(true)}>
                {t('campaign_new')}
              </Button>
            ) : undefined
          }
        >
          {filter === 'active' ? t('empty_hint') : undefined}
        </EmptyState>
      ) : (
        <div className="space-y-3">
          {(list.data ?? []).map((c) => (
            <CampaignCard key={c.id} c={c} />
          ))}
        </div>
      )}
      {creating && <CampaignDialog campaign={null} onClose={() => setCreating(false)} onSaved={(c) => navigate(`/campaigns/${c.id}`)} />}
    </div>
  );
};
