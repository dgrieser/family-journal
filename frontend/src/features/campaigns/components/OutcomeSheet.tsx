import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowRight, Ban, CalendarCheck, Check, Mail, MessageSquare, Phone, PhoneMissed, PhoneOff, Send, Voicemail, X } from 'lucide-react';
import { Alert, Button, Checkbox, Field, Input, Modal, Textarea } from '../../../ui';
import { cn } from '../../../lib/cn';
import { useAsync } from '../../../lib/useAsync';
import { extractError } from '../../../utils/apiError';
import { campaignsApi, type AppointmentInput } from '../api';
import type { Channel, Contact, EntryStatus, Outcome } from '../types';
import { CHANNELS, ENTRY_STATUSES, PHONE_OUTCOMES } from '../types';
import { addressLine, entryStatusTone, isoToLocalInput, localInputToIso, nowMs } from '../utils';
import { AppointmentFields } from './AppointmentFields';

/** What the sheet records: the entry and how it was contacted. */
export interface OutcomeTarget {
  entryId: number;
  contact: Contact;
  status: EntryStatus;
  channel: Channel;
  usedValue: string;
  durationMinutes?: number | null;
  outcome?: Outcome;
}

const outcomeIcons: Record<Outcome, typeof Phone> = {
  reached: Check,
  no_answer: PhoneMissed,
  busy: PhoneOff,
  voicemail_left: Voicemail,
  line_closed: PhoneOff,
  wrong_number: Ban,
  sent: Send,
  reply_received: MessageSquare,
  bounced: X,
};

const outcomeTone: Partial<Record<Outcome, string>> = {
  reached: 'border-emerald-300 bg-emerald-50 text-emerald-800',
  sent: 'border-emerald-300 bg-emerald-50 text-emerald-800',
  reply_received: 'border-emerald-300 bg-emerald-50 text-emerald-800',
};

const writtenOutcomes: Outcome[] = ['sent', 'reply_received', 'bounced', 'reached'];

const statusChip: Record<string, string> = {
  stone: 'border-stone-300 bg-stone-100 text-stone-800',
  amber: 'border-amber-300 bg-amber-50 text-amber-900',
  blue: 'border-blue-300 bg-blue-50 text-blue-800',
  sky: 'border-sky-300 bg-sky-50 text-sky-800',
  violet: 'border-violet-300 bg-violet-50 text-violet-800',
  green: 'border-emerald-300 bg-emerald-50 text-emerald-800',
  red: 'border-red-300 bg-red-50 text-red-800',
};

const isFinal = (s: EntryStatus) => s === 'appointment' || s === 'declined' || s === 'not_suitable';

/** Tomorrow's date (YYYY-MM-DD) from a datetime-local value of now. */
const nextDay = (localNow: string) => {
  const d = new Date(`${localNow.slice(0, 10)}T12:00:00Z`);
  d.setUTCDate(d.getUTCDate() + 1);
  return d.toISOString().slice(0, 10);
};

/**
 * "Ergebnis erfassen": outcome buttons, resulting status and next action (prefilled
 * from the server defaults), spoken with, notes; an appointment form when the new
 * status is "appointment". onSaved(next) closes the sheet; next = continue with the
 * next contact of the queue.
 */
export const OutcomeSheet = ({
  target,
  campaign,
  showNext,
  onClose,
  onSaved,
}: {
  target: OutcomeTarget;
  campaign: { id: number; status: string };
  showNext: boolean;
  onClose: () => void;
  onSaved: (next: boolean, message: string) => void;
}) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const defaults = useAsync(() => campaignsApi.attemptDefaults(target.entryId), [target.entryId]);
  const [channel, setChannel] = useState<Channel>(target.channel);
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const [status, setStatus] = useState<EntryStatus>(target.status);
  const [next, setNext] = useState('');
  const [spokenWith, setSpokenWith] = useState('');
  const [notes, setNotes] = useState('');
  const [usedValue, setUsedValue] = useState(target.usedValue);
  const [duration, setDuration] = useState<string>(target.durationMinutes ? String(target.durationMinutes) : '');
  const [waitPos, setWaitPos] = useState('');
  const [waitEstimate, setWaitEstimate] = useState('');
  const [appt, setAppt] = useState<AppointmentInput>({ date: '', time: '', duration_minutes: 60, location: addressLine(target.contact), kind: 'first_consultation', notes: '' });
  const [finish, setFinish] = useState(false);
  const [resultNote, setResultNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [savedAttemptId, setSavedAttemptId] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [initialized, setInitialized] = useState(false);

  const chooseOutcome = (o: Outcome) => {
    setOutcome(o);
    const d = defaults.data?.[o];
    if (d) {
      setStatus(d.status);
      setNext(isFinal(d.status) ? '' : isoToLocalInput(d.next_action_at));
    }
  };

  // Preselect the outcome passed in (e.g. "sent" after an email) once defaults are loaded.
  if (!initialized && defaults.data && target.outcome) {
    setInitialized(true);
    chooseOutcome(target.outcome);
  }

  const chooseStatus = (s: EntryStatus) => {
    setStatus(s);
    if (isFinal(s)) setNext('');
  };

  const shiftNext = (kind: 'hour' | 'tomorrow' | 'week' | 'none') => {
    if (kind === 'none') {
      setNext('');
      return;
    }
    const now = isoToLocalInput(new Date().toISOString());
    if (kind === 'hour') setNext(isoToLocalInput(new Date(nowMs() + 3600_000).toISOString()));
    if (kind === 'tomorrow') setNext(`${nextDay(now)}T09:00`);
    if (kind === 'week') setNext(isoToLocalInput(new Date(nowMs() + 7 * 86400_000).toISOString()));
  };

  const save = async (goNext: boolean) => {
    if (!locked && !defaults.data) return;
    if (!outcome) {
      setError(t('outcome_required'));
      return;
    }
    if (status === 'appointment' && (!appt.date || !appt.time)) {
      setError(t('appt_required'));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      // A retry after a failed follow-up step reuses the attempt that was already logged.
      let attemptId = savedAttemptId;
      if (attemptId == null) {
        const { attempt } = await campaignsApi.logAttempt(target.entryId, {
        channel,
        outcome,
        direction: outcome === 'reply_received' ? 'inbound' : 'outbound',
        used_value: usedValue,
        spoken_with: spokenWith,
        notes,
        duration_minutes: duration ? Number(duration) : null,
        // The appointment booking sets the status; a failed booking must not
        // leave the entry marked as booked.
        new_status: status === 'appointment' ? '' : status,
        next_action_at: next ? localInputToIso(next) : null,
        });
        attemptId = attempt.id;
        setSavedAttemptId(attempt.id);
      }
      let message = t('saved_attempt');
      if (status === 'waitlist' && (waitPos || waitEstimate)) {
        await campaignsApi.updateEntry(target.entryId, { waitlist_position: waitPos ? Number(waitPos) : null, waitlist_estimate: waitEstimate });
      }
      if (status === 'appointment') {
        await campaignsApi.createAppointment(target.entryId, { ...appt, attempt_id: attemptId, finish_campaign: finish, result_note: resultNote });
        message = finish ? t('saved_campaign_done') : t('saved_appointment');
      }
      onSaved(goNext && !finish, message);
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  // Once the attempt is logged, its fields are fixed; a retry only repeats the
  // unfinished step (waitlist details or appointment).
  const locked = savedAttemptId != null;
  const outcomeList = channel === 'phone' ? PHONE_OUTCOMES : writtenOutcomes;
  const phones = target.contact.phones.map((p) => p.number);
  const emails = target.contact.emails.map((e) => e.email);
  const valueOptions = channel === 'phone' || channel === 'fax' ? phones : channel === 'email' ? emails : [];

  return (
    <Modal
      open
      onClose={onClose}
      title={
        <span className="block min-w-0">
          <span className="block text-xs font-normal text-stone-500">{t('record_result')}</span>
          <span className="block truncate">{target.contact.name}</span>
        </span>
      }
      footer={
        <>
          <Button variant="secondary" size="lg" className="flex-1 sm:flex-none" loading={busy} onClick={() => save(false)}>
            {tc('save')}
          </Button>
          {showNext && campaign.status === 'active' && (
            <Button size="lg" className="flex-1 sm:flex-none" icon={<ArrowRight size={17} />} loading={busy} onClick={() => save(true)}>
              {t('save_and_next')}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-5">
        {error && <Alert tone="error">{error}</Alert>}
        {locked && <Alert tone="info">{t('attempt_saved_retry')}</Alert>}
        {/* Without the defaults an outcome would save an empty next action. */}
        {!locked && defaults.error && !defaults.data && (
          <Alert tone="error">
            <div className="flex flex-wrap items-center gap-2">
              <span>{defaults.error}</span>
              <Button variant="secondary" size="sm" loading={defaults.loading} onClick={() => void defaults.reload()}>
                {tc('retry')}
              </Button>
            </div>
          </Alert>
        )}

        <fieldset disabled={locked || !defaults.data} className="contents">
        <div className="flex gap-1.5 overflow-x-auto -mx-1 px-1 pb-1">
          {CHANNELS.map((c) => (
            <button
              key={c}
              type="button"
              aria-pressed={channel === c}
              onClick={() => {
                setChannel(c);
                setOutcome(null);
                setUsedValue(c === 'phone' ? phones[0] ?? '' : c === 'email' ? emails[0] ?? '' : '');
              }}
              className={cn('shrink-0 h-9 px-3 rounded-full border text-xs font-medium', channel === c ? 'bg-violet-600 border-violet-600 text-white' : 'bg-white border-stone-200 text-stone-600')}
            >
              {c === 'phone' ? <Phone size={12} className="inline mr-1" /> : c === 'email' ? <Mail size={12} className="inline mr-1" /> : null}
              {t(`channel_${c}`)}
            </button>
          ))}
        </div>

        <div>
          <div className="text-sm font-medium text-stone-700 mb-2">{t('outcome')}</div>
          <div className="grid grid-cols-2 gap-2">
            {outcomeList.map((o) => {
              const Icon = outcomeIcons[o];
              const active = outcome === o;
              return (
                <button
                  key={o}
                  type="button"
                  aria-pressed={active}
                  disabled={defaults.loading && !defaults.data}
                  onClick={() => chooseOutcome(o)}
                  className={cn(
                    'flex items-center gap-2 rounded-lg border px-3 py-3 min-h-[52px] text-left text-sm font-medium transition-colors',
                    active ? 'ring-2 ring-violet-500 border-violet-500 bg-violet-50 text-violet-900' : outcomeTone[o] ?? 'border-stone-200 bg-white text-stone-700',
                  )}
                >
                  <Icon size={18} className="shrink-0" />
                  <span>{t(`outcome_${o}`)}</span>
                </button>
              );
            })}
          </div>
        </div>
        </fieldset>

        {outcome && (
          <>
            <fieldset disabled={locked} className="contents">
            <div>
              <div className="text-sm font-medium text-stone-700 mb-2">{t('new_status')}</div>
              <div className="grid grid-cols-2 gap-1.5">
                {ENTRY_STATUSES.map((s) => (
                  <button
                    key={s}
                    type="button"
                    aria-pressed={status === s}
                    onClick={() => chooseStatus(s)}
                    className={cn(
                      'rounded-md border px-2.5 py-2 min-h-[40px] text-xs font-medium text-left',
                      status === s ? cn(statusChip[entryStatusTone[s]], 'ring-2 ring-offset-1 ring-violet-500') : 'border-stone-200 bg-white text-stone-600',
                    )}
                  >
                    {t(`status_${s}`)}
                  </button>
                ))}
              </div>
            </div>
            </fieldset>

            {status === 'appointment' ? (
              <div className="rounded-lg border border-emerald-200 bg-emerald-50/40 p-3 space-y-3">
                <div className="flex items-center gap-2 text-sm font-medium text-emerald-800">
                  <CalendarCheck size={16} /> {t('appointment_title')}
                </div>
                <AppointmentFields value={appt} onChange={setAppt} />
                <Checkbox label={t('finish_campaign')} checked={finish} onChange={(e) => setFinish(e.target.checked)} />
                {finish && (
                  <Field label={t('result_note')}>
                    <Input value={resultNote} onChange={(e) => setResultNote(e.target.value)} placeholder={t('result_note_placeholder')} />
                  </Field>
                )}
              </div>
            ) : (
              !isFinal(status) && (
                <fieldset disabled={locked} className="contents">
                <Field label={t('next_action')} hint={t('next_action_hint')}>
                  <Input type="datetime-local" value={next} onChange={(e) => setNext(e.target.value)} />
                  <div className="flex flex-wrap gap-1.5 mt-2">
                    {(['hour', 'tomorrow', 'week', 'none'] as const).map((k) => (
                      <button key={k} type="button" onClick={() => shiftNext(k)} className="h-8 px-3 rounded-full border border-stone-200 bg-white text-xs text-stone-600 hover:bg-stone-50">
                        {t(`next_${k}`)}
                      </button>
                    ))}
                  </div>
                </Field>
                </fieldset>
              )
            )}

            {status === 'waitlist' && (
              <div className="grid grid-cols-2 gap-3">
                <Field label={t('waitlist_position')}>
                  <Input type="number" inputMode="numeric" min={1} value={waitPos} onChange={(e) => setWaitPos(e.target.value)} />
                </Field>
                <Field label={t('waitlist_estimate')}>
                  <Input value={waitEstimate} onChange={(e) => setWaitEstimate(e.target.value)} placeholder={t('waitlist_estimate_placeholder')} />
                </Field>
              </div>
            )}

            <fieldset disabled={locked} className="contents">
            <div className="grid grid-cols-2 gap-3">
              <Field label={t('spoken_with')} className="col-span-2 sm:col-span-1">
                <Input value={spokenWith} onChange={(e) => setSpokenWith(e.target.value)} placeholder={t('spoken_with_placeholder')} />
              </Field>
              <Field label={t('used_value')} className="col-span-2 sm:col-span-1">
                {valueOptions.length > 1 ? (
                  <select className="block w-full border border-stone-200 rounded-md px-3 py-2 text-sm bg-white" value={usedValue} onChange={(e) => setUsedValue(e.target.value)}>
                    {valueOptions.map((v) => (
                      <option key={v} value={v}>
                        {v}
                      </option>
                    ))}
                  </select>
                ) : (
                  <Input value={usedValue} onChange={(e) => setUsedValue(e.target.value)} />
                )}
              </Field>
            </div>
            <Field label={tc('notes')}>
              <Textarea value={notes} rows={3} onChange={(e) => setNotes(e.target.value)} placeholder={t('notes_placeholder')} />
            </Field>
            {channel === 'phone' && (
              <Field label={t('duration_minutes')} className="max-w-[10rem]">
                <Input type="number" inputMode="numeric" min={0} value={duration} onChange={(e) => setDuration(e.target.value)} />
              </Field>
            )}
            </fieldset>
          </>
        )}
      </div>
    </Modal>
  );
};
