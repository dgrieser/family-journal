import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import { ArrowLeftRight, ArrowRight, BellRing, CalendarDays, CheckCircle2, ListChecks, MapPin, Plus } from 'lucide-react';
import api from '../../api';
import { Alert, Badge, Button, Card, EmptyState, Field, Modal, PageHeader, Select, Spinner, Tabs } from '../../ui';
import { ChildSelect } from '../../components/ChildSelect';
import { useAsync } from '../../lib/useAsync';
import { formatDayShort, formatTime } from '../../lib/format';
import { useCan } from '../../store';
import { extractError } from '../../utils/apiError';
import { HandoverFormModal } from './HandoverFormModal';
import type { Handover } from './types';

const REMIND_OPTIONS = [0, 1, 2, 3, 6, 12, 24, 48];

const SettingsModal = ({ onClose }: { onClose: () => void }) => {
  const { t } = useTranslation('handovers');
  const { t: tc } = useTranslation('common');
  const settings = useAsync(() => api.get<{ remind_hours: number }>('/handovers/settings').then((r) => r.data), []);
  const [hours, setHours] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);
  const value = hours ?? settings.data?.remind_hours ?? 3;
  const save = async () => {
    try {
      await api.put('/handovers/settings', { remind_hours: value });
      onClose();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={t('settings')}
      size="sm"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button onClick={save} disabled={settings.loading}>
            {tc('save')}
          </Button>
        </>
      }
    >
      {error && <Alert tone="error">{error}</Alert>}
      <Field label={t('remind_hours')} hint={t('remind_hours_hint')}>
        <Select value={value} onChange={(e) => setHours(Number(e.target.value))}>
          {REMIND_OPTIONS.map((h) => (
            <option key={h} value={h}>
              {h === 0 ? t('remind_off') : t('remind_hours_value', { count: h })}
            </option>
          ))}
        </Select>
      </Field>
    </Modal>
  );
};

export const HandoverCard = ({ h }: { h: Handover }) => {
  const { t } = useTranslation('handovers');
  return (
    <Link to={`/handovers/${h.id}`} className="block">
      <Card className="hover:border-violet-300 transition-colors">
        <div className="flex items-start gap-3">
          <div className="flex-shrink-0 w-16 text-center rounded-md bg-violet-50 border border-violet-100 py-1.5">
            <div className="text-[11px] text-violet-600 leading-tight">{formatDayShort(h.scheduled_at)}</div>
            <div className="text-base font-semibold text-violet-800 tabular-nums">{formatTime(h.scheduled_at)}</div>
          </div>
          <div className="flex-1 min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-medium text-stone-900">{h.person_name ?? t('no_child')}</span>
              {h.status === 'done' ? (
                <Badge tone="green">
                  <CheckCircle2 size={11} /> {t('status_done')}
                </Badge>
              ) : (
                h.event_id != null && (
                  <Badge tone="sky">
                    <CalendarDays size={11} /> {t('in_calendar')}
                  </Badge>
                )
              )}
            </div>
            {(h.from_name || h.to_name) && (
              <div className="mt-1 text-sm text-stone-600 flex items-center gap-1.5 flex-wrap">
                <span>{h.from_name ?? '–'}</span>
                <ArrowRight size={13} className="text-stone-400" />
                <span>{h.to_name ?? '–'}</span>
              </div>
            )}
            <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-xs text-stone-500">
              {h.location && (
                <span className="inline-flex items-center gap-1">
                  <MapPin size={12} /> {h.location}
                </span>
              )}
              {h.total_items > 0 && (
                <span className="inline-flex items-center gap-1">
                  <ListChecks size={12} /> {h.open_items > 0 ? t('open_items', { count: h.open_items }) : t('checklist_complete')}
                </span>
              )}
            </div>
          </div>
        </div>
      </Card>
    </Link>
  );
};

export const HandoversPage = () => {
  const { t } = useTranslation('handovers');
  const can = useCan();
  const canWrite = can('handovers.write');
  const navigate = useNavigate();
  const [tab, setTab] = useState<'planned' | 'done'>('planned');
  const [personId, setPersonId] = useState<number | null>(null);
  const [creating, setCreating] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const list = useAsync(
    () => api.get<Handover[]>('/handovers', { params: { status: tab, person_id: personId ?? undefined } }).then((r) => r.data),
    [tab, personId],
  );

  return (
    <div className="max-w-3xl space-y-4">
      <PageHeader
        title={t('title')}
        icon={<ArrowLeftRight size={20} />}
        subtitle={t('subtitle')}
        actions={
          <>
            <Button variant="secondary" icon={<BellRing size={15} />} onClick={() => setSettingsOpen(true)}>
              {t('settings')}
            </Button>
            {canWrite && (
              <Button icon={<Plus size={15} />} onClick={() => setCreating(true)}>
                {t('new')}
              </Button>
            )}
          </>
        }
      />
      <div className="flex flex-col sm:flex-row sm:items-end gap-3">
        <div className="flex-1">
          <Tabs
            value={tab}
            onChange={setTab}
            items={[
              { value: 'planned' as const, label: t('tab_upcoming') },
              { value: 'done' as const, label: t('tab_past') },
            ]}
          />
        </div>
        <ChildSelect className="sm:w-48 mb-4" value={personId} onChange={setPersonId} />
      </div>
      {list.loading && !list.data ? (
        <Spinner />
      ) : list.error ? (
        <Alert tone="error">{list.error}</Alert>
      ) : (list.data ?? []).length === 0 ? (
        <EmptyState
          icon={<ArrowLeftRight size={32} />}
          title={tab === 'planned' ? t('empty_upcoming') : t('empty_past')}
          action={
            canWrite &&
            tab === 'planned' && (
              <Button icon={<Plus size={15} />} onClick={() => setCreating(true)}>
                {t('new')}
              </Button>
            )
          }
        >
          {tab === 'planned' ? t('empty_upcoming_hint') : t('empty_past_hint')}
        </EmptyState>
      ) : (
        <div className="space-y-3">
          {(list.data ?? []).map((h) => (
            <HandoverCard key={h.id} h={h} />
          ))}
        </div>
      )}
      {creating && <HandoverFormModal onClose={() => setCreating(false)} onSaved={(h) => navigate(`/handovers/${h.id}`)} />}
      {settingsOpen && <SettingsModal onClose={() => setSettingsOpen(false)} />}
    </div>
  );
};
