import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { ArrowLeft, CalendarCheck, CalendarX, CircleCheck, ListChecks, Pencil, Phone, PhoneCall, Search, Trash2, UserPlus } from 'lucide-react';
import { Alert, Badge, Button, Card, EmptyState, IconButton, Input, Spinner, Stat, Tabs } from '../../../ui';
import { ConfirmDialog } from '../../../components/ConfirmDialog';
import { ExportButtons } from '../../../components/ExportButtons';
import { cn } from '../../../lib/cn';
import { formatDateTime, formatTime } from '../../../lib/format';
import { useAsync } from '../../../lib/useAsync';
import { useAuthStore, useCan } from '../../../store';
import { extractError } from '../../../utils/apiError';
import { campaignsApi } from '../api';
import type { Attempt, Entry, EntryStatus, QueueGroup } from '../types';
import { ENTRY_STATUSES } from '../types';
import { nowMs, primaryPhone, telHref, whenText } from '../utils';
import { AttemptList } from '../components/AttemptList';
import { CampaignStatusBadge, EntryStatusBadge, PriorityBadge } from '../components/Badges';
import { AppointmentDialog, AttemptEditDialog, CampaignDialog, FinishDialog } from '../components/Dialogs';
import { AddContactsDialog } from '../components/AddContactsDialog';
import { EntryDialog } from '../components/EntryDialog';
import { OutcomeSheet, type OutcomeTarget } from '../components/OutcomeSheet';
import { QueueCard, type QueueCardActions } from '../components/QueueCard';

type Tab = 'next' | 'all' | 'log' | 'appointments';

/** A call or email that was started and whose result is not recorded yet. */
interface Pending {
  target: OutcomeTarget;
  startedAt: number;
}

const pendingKey = (id: number) => `fj_campaign_pending_${id}`;

const readPending = (id: number): Pending | null => {
  try {
    const raw = sessionStorage.getItem(pendingKey(id));
    if (!raw) return null;
    const p = JSON.parse(raw) as Pending;
    return nowMs() - p.startedAt < 2 * 3600_000 ? p : null;
  } catch {
    return null;
  }
};

const writePending = (id: number, p: Pending | null) => {
  try {
    if (p) sessionStorage.setItem(pendingKey(id), JSON.stringify(p));
    else sessionStorage.removeItem(pendingKey(id));
  } catch {
    /* storage unavailable: the sheet then only opens by button */
  }
};

/** Pending call -> sheet target with the call duration in minutes. */
const targetFromPending = (p: Pending): OutcomeTarget => ({
  ...p.target,
  durationMinutes: p.target.channel === 'phone' ? Math.max(1, Math.round((nowMs() - p.startedAt) / 60_000)) : null,
});

export const CampaignDetailPage = () => {
  const { id: idParam } = useParams();
  const id = Number(idParam);
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const navigate = useNavigate();
  const can = useCan();
  const canWrite = can('campaigns.write');
  const userId = useAuthStore((s) => s.user?.id);
  const memberRole = useAuthStore((s) => s.user?.member_role);
  const [params, setParams] = useSearchParams();
  const tab = (params.get('tab') as Tab) || 'next';
  const setTab = (v: Tab) => setParams(v === 'next' ? {} : { tab: v }, { replace: true });

  const detail = useAsync(() => campaignsApi.get(id), [id]);
  const queue = useAsync(() => campaignsApi.queue(id), [id]);
  const attempts = useAsync(() => (tab === 'log' ? campaignsApi.attempts(id) : Promise.resolve<Attempt[] | null>(null)), [id, tab]);

  // A call started before the browser reloaded the page (common on phones) is restored.
  const [initialPending] = useState(() => readPending(id));
  const pendingRef = useRef<Pending | null>(initialPending);
  const [target, setTarget] = useState<OutcomeTarget | null>(() => (initialPending ? targetFromPending(initialPending) : null));
  const [message, setMessage] = useState<{ tone: 'success' | 'error'; text: string } | null>(null);
  const [entryDialog, setEntryDialog] = useState<Entry | null>(null);
  const [apptEntry, setApptEntry] = useState<Entry | null>(null);
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState(false);
  const [finishing, setFinishing] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [editAttempt, setEditAttempt] = useState<Attempt | null>(null);
  const [deleteAttempt, setDeleteAttempt] = useState<Attempt | null>(null);
  const [deleteAppt, setDeleteAppt] = useState<number | null>(null);
  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState<EntryStatus | null>(null);
  const topRef = useRef<HTMLDivElement>(null);

  const reloadAll = () => Promise.all([detail.reload(), queue.reload(), attempts.reload()]);

  // Reachability changes with the clock: refresh the queue every two minutes.
  const reloadQueue = queue.reload;
  useEffect(() => {
    const timer = setInterval(() => void reloadQueue(), 120_000);
    return () => clearInterval(timer);
  }, [reloadQueue]);

  // After a call or email the user comes back to the app: open the result sheet.
  useEffect(() => {
    const onVisible = () => {
      if (document.visibilityState !== 'visible' || !pendingRef.current) return;
      setTarget((cur) => cur ?? targetFromPending(pendingRef.current as Pending));
    };
    document.addEventListener('visibilitychange', onVisible);
    window.addEventListener('focus', onVisible);
    return () => {
      document.removeEventListener('visibilitychange', onVisible);
      window.removeEventListener('focus', onVisible);
    };
  }, []);

  const startPending = (p: Pending) => {
    pendingRef.current = p;
    writePending(id, p);
  };
  const clearPending = () => {
    pendingRef.current = null;
    writePending(id, null);
  };

  const c = detail.data;
  const mailSubject = c ? t('mail_subject', { title: c.goal || c.title }) : '';
  const mailBody = c ? t('mail_body', { goal: c.goal || c.title, child: c.person_name ?? '' }) : '';

  const queueActions: QueueCardActions = {
    onCall: (item, number) => startPending({ target: { entryId: item.entry_id, contact: item.contact, status: item.status, channel: 'phone', usedValue: number }, startedAt: nowMs() }),
    onEmail: (item, email) =>
      startPending({ target: { entryId: item.entry_id, contact: item.contact, status: item.status, channel: 'email', usedValue: email, outcome: 'sent' }, startedAt: nowMs() }),
    onRecord: (item) => {
      const p = pendingRef.current;
      setTarget(p && p.target.entryId === item.entry_id ? targetFromPending(p) : { entryId: item.entry_id, contact: item.contact, status: item.status, channel: 'phone', usedValue: primaryPhone(item.contact) });
    },
    onOpen: (item) => {
      const e = c?.entries.find((x) => x.id === item.entry_id);
      if (e) setEntryDialog(e);
    },
  };

  const recordForEntry = (e: Entry) => {
    setEntryDialog(null);
    setTarget({ entryId: e.id, contact: e.contact, status: e.status, channel: 'phone', usedValue: primaryPhone(e.contact) });
  };

  const onSaved = async (next: boolean, text: string) => {
    clearPending();
    setTarget(null);
    setMessage({ tone: 'success', text });
    await reloadAll();
    if (next) {
      setTab('next');
      topRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    }
  };

  const closeSheet = () => {
    clearPending();
    setTarget(null);
  };

  const run = async (fn: () => Promise<unknown>) => {
    try {
      await fn();
      await reloadAll();
    } catch (err) {
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
    }
  };

  const filteredEntries = useMemo(() => {
    const q = search.trim().toLowerCase();
    return (c?.entries ?? []).filter(
      (e) =>
        (!statusFilter || e.status === statusFilter) &&
        (!q || [e.contact.name, e.contact.specialty, e.contact.city, e.note, ...e.contact.phones.map((p) => p.number)].some((v) => v?.toLowerCase().includes(q))),
    );
  }, [c, search, statusFilter]);

  if (detail.loading && !c) return <Spinner />;
  if (!c) return <Alert tone="error">{detail.error ?? tc('error')}</Alert>;

  const canChange = (a: Attempt) => canWrite && (memberRole === 'owner' || memberRole === 'parent' || a.created_by_user_id === userId);
  const queueItems = queue.data ?? [];
  const actionable = queueItems.filter((q) => q.group !== 'future');
  const focusId = actionable[0]?.entry_id;
  const existingContactIds = c.entries.map((e) => e.contact_id);
  const canDelete = canWrite && (memberRole === 'owner' || memberRole === 'parent' || c.created_by_user_id === userId);

  return (
    <div className="max-w-3xl" ref={topRef}>
      <div className="mb-4">
        <Link to="/campaigns" className="inline-flex items-center gap-1 text-sm text-stone-500 hover:text-stone-800 mb-2">
          <ArrowLeft size={14} /> {t('title')}
        </Link>
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <h1 className="text-xl font-semibold text-stone-900 break-words">{c.title}</h1>
            <div className="mt-1 flex flex-wrap items-center gap-2 text-sm text-stone-500">
              <CampaignStatusBadge status={c.status} />
              {c.person_name && <span>{c.person_name}</span>}
            </div>
          </div>
          {canWrite && (
            <div className="flex shrink-0">
              <IconButton label={tc('edit')} className="p-2" onClick={() => setEditing(true)}>
                <Pencil size={17} />
              </IconButton>
              {canDelete && (
                <IconButton label={tc('delete')} className="p-2" onClick={() => setConfirmDelete(true)}>
                  <Trash2 size={17} />
                </IconButton>
              )}
            </div>
          )}
        </div>
        {c.goal && <p className="mt-2 text-sm text-stone-700 whitespace-pre-line">{c.goal}</p>}
        {c.result_note && (c.status === 'done' || c.status === 'cancelled') && (
          <Alert tone="success" className="mt-3">
            {c.result_note}
          </Alert>
        )}
      </div>

      {message && (
        <Alert tone={message.tone} onDismiss={() => setMessage(null)} className="mb-3">
          {message.text}
        </Alert>
      )}

      <div className="grid grid-cols-4 gap-2 mb-3">
        <Stat label={t('stat_contacts')} value={c.entries_total} />
        <Stat label={t('stat_due')} value={c.due_now} tone={c.due_now ? 'red' : undefined} />
        <Stat label={t('stat_attempts')} value={c.attempts} />
        <Stat label={t('stat_appointments')} value={c.appointment_count} tone={c.appointment_count ? 'green' : undefined} />
      </div>

      <div className="flex flex-wrap gap-2 mb-4">
        {canWrite && (
          <Button icon={<UserPlus size={15} />} onClick={() => setAdding(true)}>
            {t('add_contacts')}
          </Button>
        )}
        {canWrite && c.status !== 'done' && c.appointment_count > 0 && (
          <Button variant="success" icon={<CircleCheck size={15} />} onClick={() => setFinishing(true)}>
            {t('finish_campaign')}
          </Button>
        )}
        <ExportButtons pdfPath={`/campaigns/${c.id}/export.pdf`} csvPath={`/campaigns/${c.id}/export.csv`} />
      </div>

      <Tabs
        value={tab}
        onChange={setTab}
        items={[
          { value: 'next', label: t('tab_next'), count: actionable.length },
          { value: 'all', label: t('tab_all'), count: c.entries_total },
          { value: 'log', label: t('tab_log'), count: c.attempts },
          { value: 'appointments', label: t('tab_appointments'), count: c.appointment_count },
        ]}
      />

      {tab === 'next' &&
        (queue.loading && !queue.data ? (
          <Spinner />
        ) : c.entries_total === 0 ? (
          <EmptyState
            icon={<PhoneCall size={32} />}
            title={t('queue_no_contacts')}
            action={
              canWrite ? (
                <Button icon={<UserPlus size={15} />} onClick={() => setAdding(true)}>
                  {t('add_contacts')}
                </Button>
              ) : undefined
            }
          >
            {t('queue_no_contacts_hint')}
          </EmptyState>
        ) : queueItems.length === 0 ? (
          <EmptyState icon={<ListChecks size={32} />} title={t('queue_empty')}>
            {t('queue_empty_hint')}
          </EmptyState>
        ) : (
          <div className="space-y-3">
            {queueItems.map((item, i) => {
              const showHeader = i === 0 || queueItems[i - 1].group !== item.group;
              return (
                <div key={item.entry_id}>
                  {showHeader && <GroupHeader group={item.group} />}
                  <QueueCard item={item} focus={item.entry_id === focusId} canWrite={canWrite} mailSubject={mailSubject} mailBody={mailBody} actions={queueActions} />
                </div>
              );
            })}
          </div>
        ))}

      {tab === 'all' && (
        <div className="space-y-3">
          <div className="relative">
            <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2 text-stone-400" />
            <Input className="pl-9" value={search} onChange={(e) => setSearch(e.target.value)} placeholder={t('entries_search')} />
          </div>
          <div className="flex gap-1.5 overflow-x-auto -mx-1 px-1 pb-1">
            <FilterChip active={!statusFilter} onClick={() => setStatusFilter(null)}>
              {tc('all')} {c.entries_total}
            </FilterChip>
            {ENTRY_STATUSES.filter((s) => c.counts[s]).map((s) => (
              <FilterChip key={s} active={statusFilter === s} onClick={() => setStatusFilter(statusFilter === s ? null : s)}>
                {t(`status_${s}`)} {c.counts[s]}
              </FilterChip>
            ))}
          </div>
          {filteredEntries.length === 0 ? (
            <EmptyState
              icon={<Search size={28} />}
              title={c.entries_total ? t('entries_none_found') : t('queue_no_contacts')}
              action={
                canWrite && !c.entries_total ? (
                  <Button icon={<UserPlus size={15} />} onClick={() => setAdding(true)}>
                    {t('add_contacts')}
                  </Button>
                ) : undefined
              }
            />
          ) : (
            <ul className="space-y-2">
              {filteredEntries.map((e) => (
                <EntryRow key={e.id} entry={e} onOpen={() => setEntryDialog(e)} onCall={(number) => startPending({ target: { entryId: e.id, contact: e.contact, status: e.status, channel: 'phone', usedValue: number }, startedAt: nowMs() })} />
              ))}
            </ul>
          )}
        </div>
      )}

      {tab === 'log' &&
        (attempts.loading && !attempts.data ? (
          <Spinner />
        ) : (attempts.data ?? []).length === 0 ? (
          <EmptyState icon={<ListChecks size={32} />} title={t('log_empty')}>
            {t('log_empty_hint')}
          </EmptyState>
        ) : (
          <AttemptList
            attempts={[...(attempts.data ?? [])].reverse()}
            showContact
            canChange={canChange}
            onEdit={setEditAttempt}
            onDelete={setDeleteAttempt}
            onContact={(a) => {
              const e = c.entries.find((x) => x.id === a.entry_id);
              if (e) setEntryDialog(e);
            }}
          />
        ))}

      {tab === 'appointments' &&
        (c.appointments.length === 0 ? (
          <EmptyState icon={<CalendarCheck size={32} />} title={t('appointments_empty')}>
            {t('appointments_empty_hint')}
          </EmptyState>
        ) : (
          <ul className="space-y-2">
            {c.appointments.map((a) => (
              <li key={a.id}>
                <Card className={cn('flex items-start gap-3', a.event_deleted && 'opacity-70')}>
                  <span className={cn('h-10 w-10 rounded-full flex items-center justify-center shrink-0', a.event_deleted ? 'bg-stone-100 text-stone-400' : 'bg-emerald-50 text-emerald-600')}>
                    {a.event_deleted ? <CalendarX size={18} /> : <CalendarCheck size={18} />}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="font-medium text-stone-900">
                      {formatDateTime(a.starts_at)}–{formatTime(a.ends_at)}
                    </div>
                    <div className="text-sm text-stone-700 break-words">
                      {a.contact_name} · {t(`appt_kind_${a.kind}`)}
                    </div>
                    {a.location && <div className="text-xs text-stone-500 break-words">{a.location}</div>}
                    {a.notes && <div className="text-xs text-stone-500 whitespace-pre-line">{a.notes}</div>}
                    {a.event_deleted && (
                      <Badge tone="amber" className="mt-1">
                        {t('appt_deleted_in_calendar')}
                      </Badge>
                    )}
                  </div>
                  {canWrite && (
                    <IconButton label={t('appointment_delete')} className="p-2" onClick={() => setDeleteAppt(a.id)}>
                      <Trash2 size={15} />
                    </IconButton>
                  )}
                </Card>
              </li>
            ))}
          </ul>
        ))}

      {target && <OutcomeSheet key={target.entryId} target={target} campaign={c} showNext={tab === 'next'} onClose={closeSheet} onSaved={onSaved} />}
      {entryDialog && <EntryDialog entry={entryDialog} onClose={() => setEntryDialog(null)} onChanged={() => void reloadAll()} onRecord={recordForEntry} onAppointment={(e) => { setEntryDialog(null); setApptEntry(e); }} />}
      {apptEntry && (
        <AppointmentDialog
          entryId={apptEntry.id}
          contact={apptEntry.contact}
          onClose={() => setApptEntry(null)}
          onSaved={(finished) => {
            setApptEntry(null);
            setMessage({ tone: 'success', text: finished ? t('saved_campaign_done') : t('saved_appointment') });
            void reloadAll();
          }}
        />
      )}
      <AddContactsDialog
        open={adding}
        onClose={() => setAdding(false)}
        campaignId={c.id}
        existingContactIds={existingContactIds}
        onAdded={(text) => {
          setMessage({ tone: 'success', text });
          void reloadAll();
        }}
      />
      {editing && (
        <CampaignDialog
          campaign={c}
          onClose={() => setEditing(false)}
          onSaved={() => {
            setEditing(false);
            void reloadAll();
          }}
        />
      )}
      {finishing && (
        <FinishDialog
          campaign={c}
          onClose={() => setFinishing(false)}
          onSaved={() => {
            setFinishing(false);
            setMessage({ tone: 'success', text: t('saved_campaign_done') });
            void reloadAll();
          }}
        />
      )}
      {editAttempt && (
        <AttemptEditDialog
          attempt={editAttempt}
          onClose={() => setEditAttempt(null)}
          onSaved={() => {
            setEditAttempt(null);
            void reloadAll();
          }}
        />
      )}
      <ConfirmDialog
        open={!!deleteAttempt}
        title={t('attempt_delete_confirm')}
        body={t('attempt_delete_body')}
        onCancel={() => setDeleteAttempt(null)}
        onConfirm={() => {
          const a = deleteAttempt;
          setDeleteAttempt(null);
          if (a) void run(() => campaignsApi.removeAttempt(a.id));
        }}
      />
      <ConfirmDialog
        open={deleteAppt != null}
        title={t('appointment_delete_confirm')}
        body={t('appointment_delete_body')}
        onCancel={() => setDeleteAppt(null)}
        onConfirm={() => {
          const a = deleteAppt;
          setDeleteAppt(null);
          if (a != null) void run(() => campaignsApi.removeAppointment(a));
        }}
      />
      <ConfirmDialog
        open={confirmDelete}
        title={t('campaign_delete_confirm')}
        body={t('campaign_delete_body')}
        onCancel={() => setConfirmDelete(false)}
        onConfirm={async () => {
          setConfirmDelete(false);
          try {
            await campaignsApi.remove(c.id);
            navigate('/campaigns');
          } catch (err) {
            setMessage({ tone: 'error', text: extractError(err, tc('error')) });
          }
        }}
      />
    </div>
  );
};

const groupStyles: Record<QueueGroup, string> = {
  due: 'text-red-700',
  reachable: 'text-emerald-700',
  unknown: 'text-stone-600',
  open: 'text-stone-600',
  no_answer: 'text-amber-700',
  future: 'text-stone-400',
};

const GroupHeader = ({ group }: { group: QueueGroup }) => {
  const { t } = useTranslation('campaigns');
  return <h2 className={cn('text-xs font-semibold uppercase tracking-wide mt-4 mb-2 first:mt-0', groupStyles[group])}>{t(`group_${group}`)}</h2>;
};

const FilterChip = ({ active, onClick, children }: { active: boolean; onClick: () => void; children: ReactNode }) => (
  <button
    type="button"
    aria-pressed={active}
    onClick={onClick}
    className={cn('shrink-0 h-9 px-3 rounded-full border text-xs font-medium whitespace-nowrap', active ? 'bg-violet-600 border-violet-600 text-white' : 'bg-white border-stone-200 text-stone-600')}
  >
    {children}
  </button>
);

const EntryRow = ({ entry, onOpen, onCall }: { entry: Entry; onOpen: () => void; onCall: (number: string) => void }) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const phone = primaryPhone(entry.contact);
  return (
    <li className={cn('rounded-lg border bg-white flex items-stretch', entry.status === 'appointment' ? 'border-emerald-200' : 'border-stone-200')}>
      <button type="button" onClick={onOpen} className="flex-1 min-w-0 text-left p-3">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <div className="font-medium text-stone-900 break-words">{entry.contact.name}</div>
            <div className="text-xs text-stone-500 break-words">{[entry.contact.specialty, entry.contact.city].filter(Boolean).join(' · ')}</div>
          </div>
          <div className="flex flex-col items-end gap-1 shrink-0">
            <EntryStatusBadge status={entry.status} />
            <PriorityBadge priority={entry.priority} />
          </div>
        </div>
        <div className="mt-1.5 flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-stone-500">
          <span>{t('attempts_count', { count: entry.attempts })}</span>
          {entry.last_attempt && <span>{t('last_attempt_short', { when: whenText(entry.last_attempt.occurred_at, tc('today')), outcome: t(`outcome_${entry.last_attempt.outcome}`) })}</span>}
          {entry.next_action_at && <span className="text-blue-700">{t('next_action_at', { when: whenText(entry.next_action_at, tc('today')) })}</span>}
          {entry.status === 'waitlist' && (entry.waitlist_position || entry.waitlist_estimate) && (
            <span className="text-violet-700">{t('waitlist_info', { position: entry.waitlist_position ?? '–', estimate: entry.waitlist_estimate || '–' })}</span>
          )}
        </div>
        {entry.note && <div className="mt-1 text-xs text-amber-800 line-clamp-2">{entry.note}</div>}
      </button>
      {phone && (
        <a href={telHref(phone)} onClick={() => onCall(phone)} aria-label={`${t('call')} ${phone}`} className="flex items-center justify-center w-14 border-l border-stone-100 text-emerald-600 hover:bg-emerald-50 rounded-r-lg">
          <Phone size={20} />
        </a>
      )}
    </li>
  );
};

