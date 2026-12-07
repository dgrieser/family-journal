import { useRef, useState, type FormEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Bell, Download, Lock, Paperclip, Plus, Repeat as RepeatIcon, Send, Trash2, Users, X } from 'lucide-react';
import { useAuthStore } from '../../store';
import type { FamilyMember, Person } from '../../types';
import { userName } from '../../types';
import { Alert, Badge, Button, Checkbox, Field, IconButton, Input, Modal, Select, Textarea } from '../../ui';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { cn } from '../../lib/cn';
import { downloadFile } from '../../lib/download';
import { formatBytes, formatDateTime } from '../../lib/format';
import { useAsync } from '../../lib/useAsync';
import { extractError } from '../../utils/apiError';
import { calendarApi } from './api';
import { CATEGORIES, CATEGORY_COLORS, PALETTE, REMINDER_PRESETS, categoryLabel, reminderLabel } from './constants';
import { buildRRule, parseRRule, shiftWeekday, weekdayCode, WEEKDAYS, type Freq, type Repeat, type RepeatEnd } from './rrule';
import { ScopeDialog } from './ScopeDialog';
import { ConfirmationAnswer } from './ConfirmationAnswer';
import { addDays, addMinutes, minutesBetween, wallDate, wallTime } from './time';
import type { EditScope, EventInput, Occurrence } from './types';

/** What the dialog opens with: an existing occurrence, or a new event at start/end. */
export interface Draft {
  occurrence?: Occurrence;
  /** New events: naive wall time "YYYY-MM-DDTHH:mm" or date "YYYY-MM-DD" (all-day, end exclusive). */
  start?: string;
  end?: string;
  allDay?: boolean;
}

interface FormState {
  title: string;
  description: string;
  location: string;
  allDay: boolean;
  startDate: string;
  startTime: string;
  /** Inclusive for all-day events. */
  endDate: string;
  endTime: string;
  category: string;
  color: string;
  visibility: 'family' | 'private';
  personIds: number[];
  userIds: number[];
  reminders: number[];
  repeat: Repeat;
}

const initForm = (draft: Draft): FormState => {
  const o = draft.occurrence;
  if (o) {
    const startDate = wallDate(o.start);
    let endDate = o.all_day ? addDays(wallDate(o.end), -1) : wallDate(o.end);
    if (endDate < startDate) endDate = startDate;
    return {
      title: o.title,
      description: o.description ?? '',
      location: o.location ?? '',
      allDay: o.all_day,
      startDate,
      startTime: o.all_day ? '09:00' : wallTime(o.start),
      endDate,
      endTime: o.all_day ? '10:00' : wallTime(o.end),
      category: o.category ?? '',
      color: o.color ?? '',
      visibility: o.visibility,
      personIds: o.participants.filter((p) => p.person_id !== null).map((p) => p.person_id as number),
      userIds: o.participants.filter((p) => p.user_id !== null).map((p) => p.user_id as number),
      reminders: [...o.reminders],
      repeat: parseRRule(o.rrule, startDate),
    };
  }
  const start = draft.start ?? '';
  const allDay = !!draft.allDay;
  const startDate = start.slice(0, 10);
  const end = draft.end ?? (allDay ? addDays(startDate, 1) : addMinutes(start, 60));
  return {
    title: '',
    description: '',
    location: '',
    allDay,
    startDate,
    startTime: allDay ? '09:00' : start.slice(11, 16),
    endDate: allDay ? addDays(end.slice(0, 10), -1) : end.slice(0, 10),
    endTime: allDay ? '10:00' : end.slice(11, 16),
    category: '',
    color: '',
    visibility: 'family',
    personIds: [],
    userIds: [],
    reminders: [],
    repeat: parseRRule(null, startDate),
  };
};

const toInput = (f: FormState): EventInput => ({
  title: f.title.trim(),
  description: f.description.trim() || null,
  location: f.location.trim() || null,
  all_day: f.allDay,
  start: f.allDay ? f.startDate : `${f.startDate}T${f.startTime}`,
  end: f.allDay ? addDays(f.endDate, 1) : `${f.endDate}T${f.endTime}`,
  rrule: buildRRule(f.repeat),
  category: f.category || null,
  color: f.color || null,
  visibility: f.visibility,
  person_ids: f.personIds,
  user_ids: f.userIds,
  reminders: [...f.reminders].sort((a, b) => a - b),
});

const Section = ({ icon, title, children }: { icon: ReactNode; title: ReactNode; children: ReactNode }) => (
  <section className="border-t border-stone-100 pt-4 mt-4">
    <h4 className="flex items-center gap-2 text-sm font-semibold text-stone-700 mb-3">
      <span className="text-stone-400">{icon}</span>
      {title}
    </h4>
    {children}
  </section>
);

const Chip = ({ active, onClick, children, disabled }: { active: boolean; onClick: () => void; children: ReactNode; disabled?: boolean }) => (
  <button
    type="button"
    aria-pressed={active}
    disabled={disabled}
    onClick={onClick}
    className={cn(
      'min-h-[36px] rounded-full border px-3 py-1.5 text-sm transition-colors disabled:opacity-60',
      active ? 'border-violet-500 bg-violet-50 text-violet-700 font-medium' : 'border-stone-200 bg-white text-stone-600 hover:bg-stone-50',
    )}
  >
    {children}
  </button>
);

const toggle = <T,>(list: T[], v: T) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);

export const EventDialog = ({
  draft,
  members,
  persons,
  onClose,
  onSaved,
}: {
  draft: Draft;
  members: FamilyMember[];
  persons: Person[];
  onClose: () => void;
  onSaved: () => void;
}) => {
  const { t } = useTranslation('calendar');
  const { t: tc } = useTranslation('common');
  const me = useAuthStore((s) => s.user?.id);
  const occ = draft.occurrence;
  const [form, setForm] = useState<FormState>(() => initForm(draft));
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [scopeFor, setScopeFor] = useState<'edit' | 'delete' | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [pendingFiles, setPendingFiles] = useState<File[]>([]);
  // Set once a new event was created, so a retry after a failed upload never creates it twice.
  const [createdId, setCreatedId] = useState<number | null>(null);
  const [requestIds, setRequestIds] = useState<number[]>([]);
  const fileInput = useRef<HTMLInputElement>(null);
  const detail = useAsync(() => (occ ? calendarApi.get(occ.id) : Promise.resolve(null)), [occ?.id]);

  const editable = !occ || occ.can_edit;
  const originalRule = occ?.rrule ?? '';
  const ruleChanged = buildRRule(form.repeat) !== originalRule;
  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => setForm((f) => ({ ...f, [key]: value }));
  // Weekdays picked in this dialog stay; otherwise a weekly rule on just the start's
  // weekday follows a new start date: in the form for a new event, on save (series
  // scopes only, like dragging in CalendarPage) for an existing series, so "this
  // occurrence" stays available.
  const weekdaysChosen = useRef(false);
  const initialStartDate = useRef(form.startDate);
  const setRepeat = (patch: Partial<Repeat>) => {
    if (patch.byday !== undefined) weekdaysChosen.current = true;
    setForm((f) => ({ ...f, repeat: { ...f.repeat, ...patch, custom: null, original: null } }));
  };

  const changeStartDate = (v: string) => {
    if (!v) return;
    setForm((f) => {
      const days = Math.round((new Date(`${v}T00:00:00Z`).getTime() - new Date(`${f.startDate}T00:00:00Z`).getTime()) / 86400000);
      const follow = !occ && !weekdaysChosen.current && f.repeat.byday.length === 1 && f.repeat.byday[0] === weekdayCode(f.startDate);
      const repeat = follow ? { ...f.repeat, byday: [weekdayCode(v)] } : f.repeat;
      return { ...f, startDate: v, endDate: addDays(f.endDate, days), repeat };
    });
  };
  const changeStartTime = (v: string) => {
    if (!v) return;
    setForm((f) => {
      const duration = minutesBetween(`${f.startDate}T${f.startTime}`, `${f.endDate}T${f.endTime}`);
      const end = addMinutes(`${f.startDate}T${v}`, Math.max(duration, 0));
      return { ...f, startTime: v, endDate: end.slice(0, 10), endTime: end.slice(11, 16) };
    });
  };

  const validate = (): string | null => {
    if (!form.title.trim()) return t('error_title');
    const input = toInput(form);
    // During a clock change the wall times of an existing timed event can run backwards;
    // the API checks the actual instants after resolving any edited wall times.
    if ((!occ || occ.all_day || form.allDay || form.startDate !== form.endDate) && input.end < input.start) return t('error_end');
    if (form.repeat.freq !== 'none' && form.repeat.end === 'until' && form.repeat.until && form.repeat.until < form.startDate) return t('error_until');
    return null;
  };

  const persist = async (scope?: EditScope) => {
    setSaving(true);
    setError(null);
    try {
      const input = toInput(form);
      // Unchanged times are sent as the stored instants, so an ambiguous wall time
      // (clock change) never moves the event by an hour.
      if (occ && !occ.all_day && !form.allDay) {
        if (form.startDate === wallDate(occ.start) && form.startTime === wallTime(occ.start)) input.start = occ.start;
        if (form.endDate === wallDate(occ.end) && form.endTime === wallTime(occ.end)) input.end = occ.end;
      }
      if (occ && scope !== 'this' && input.rrule && !weekdaysChosen.current) {
        input.rrule = shiftWeekday(input.rrule, initialStartDate.current, form.startDate);
      }
      if (occ) {
        // A modified occurrence may carry its own title, description and location. For
        // the series, only fields edited in this dialog replace the series values.
        if (occ.modified && (scope === 'all' || scope === 'following')) {
          const master = await calendarApi.get(occ.id);
          if (form.title === occ.title) input.title = master.title;
          if (form.description === (occ.description ?? '')) input.description = master.description;
          if (form.location === (occ.location ?? '')) input.location = master.location;
        }
        await calendarApi.update(occ.id, { ...input, scope, occurrence_start: occ.occurrence_start });
      } else {
        let id = createdId;
        if (id == null) {
          id = (await calendarApi.create(input)).id;
          setCreatedId(id);
        } else {
          await calendarApi.update(id, input);
        }
        let remaining = [...pendingFiles];
        for (const file of pendingFiles) {
          await calendarApi.uploadAttachment(id, file);
          remaining = remaining.filter((f) => f !== file);
          setPendingFiles(remaining);
        }
      }
      onSaved();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setSaving(false);
    }
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const msg = validate();
    if (msg) {
      setError(msg);
      return;
    }
    if (occ?.series) setScopeFor('edit');
    else void persist();
  };

  const remove = async (scope?: EditScope) => {
    if (!occ) return;
    setSaving(true);
    try {
      await calendarApi.remove(occ.id, scope, occ.occurrence_start);
      onSaved();
    } catch (err) {
      setError(extractError(err, tc('error')));
      setSaving(false);
    }
  };

  const uploadNow = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    if (!occ) {
      setPendingFiles((p) => [...p, ...Array.from(files)]);
      return;
    }
    try {
      for (const file of Array.from(files)) await calendarApi.uploadAttachment(occ.id, file);
      await detail.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  const removeAttachment = async (fileId: number) => {
    if (!occ) return;
    try {
      await calendarApi.deleteAttachment(occ.id, fileId);
      await detail.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  const requestConfirmation = async () => {
    if (!occ || requestIds.length === 0) return;
    try {
      await calendarApi.requestConfirmations(occ.id, requestIds);
      setRequestIds([]);
      await detail.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  const withdraw = async (userId: number) => {
    if (!occ) return;
    try {
      await calendarApi.withdraw(occ.id, userId);
      await detail.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  const confirmations = detail.data?.confirmations ?? occ?.confirmations ?? [];
  const myPending = confirmations.find((c) => c.user_id === me && c.status === 'pending');
  const askable = members.filter((m) => m.user_id !== me && !confirmations.some((c) => c.user_id === m.user_id && c.status === 'pending'));
  const sortedPersons = [...persons].sort((a, b) => Number(b.is_child) - Number(a.is_child) || a.name.localeCompare(b.name));
  const categoryOptions = form.category && !(CATEGORIES as readonly string[]).includes(form.category) ? [...CATEGORIES, form.category] : [...CATEGORIES];
  const title = !occ ? t('new_event') : editable ? t('edit_event') : occ.title;

  return (
    <>
      <Modal
        open
        onClose={onClose}
        size="lg"
        title={title}
        footer={
          <>
            {occ && editable && (
              <Button variant="ghost" className="mr-auto text-red-600" icon={<Trash2 size={15} />} disabled={saving} onClick={() => (occ.series ? setScopeFor('delete') : setConfirmDelete(true))}>
                {tc('delete')}
              </Button>
            )}
            <Button variant="secondary" onClick={onClose}>
              {editable ? tc('cancel') : tc('close')}
            </Button>
            {editable && (
              <Button type="submit" form="event-form" loading={saving}>
                {tc('save')}
              </Button>
            )}
          </>
        }
      >
        {error && (
          <Alert tone="error" className="mb-4" onDismiss={() => setError(null)}>
            {error}
          </Alert>
        )}
        {occ && (
          <div className="flex flex-wrap gap-1.5 mb-3">
            {occ.series && (
              <Badge tone="violet">
                <RepeatIcon size={12} />
                {t('series')}
              </Badge>
            )}
            {occ.modified && <Badge tone="amber">{t('modified_occurrence')}</Badge>}
            {occ.visibility === 'private' && (
              <Badge tone="stone">
                <Lock size={12} />
                {t('visibility_private')}
              </Badge>
            )}
            {occ.source !== 'manual' && <Badge tone="sky">{t(`source_${occ.source}`)}</Badge>}
            {occ.read_only && <Badge tone="stone">{t('read_only')}</Badge>}
          </div>
        )}

        {myPending && occ && (
          <Alert tone="warning" className="mb-4">
            <p className="mb-2 font-medium">{t('confirm_requested_from_you')}</p>
            <ConfirmationAnswer eventId={occ.id} onDone={() => void detail.reload().then(onSaved)} onError={setError} />
          </Alert>
        )}

        <form id="event-form" onSubmit={submit}>
          <fieldset disabled={!editable || saving} className="flex flex-col gap-4 min-w-0">
            <Field label={tc('title')}>
              <Input value={form.title} maxLength={255} autoFocus={!occ} onChange={(e) => set('title', e.target.value)} placeholder={t('title_placeholder')} />
            </Field>
            <Checkbox label={t('all_day')} checked={form.allDay} onChange={(e) => set('allDay', e.target.checked)} />
            <div className="grid grid-cols-2 gap-3">
              <Field label={form.allDay ? t('first_day') : t('start')}>
                <Input type="date" value={form.startDate} onChange={(e) => changeStartDate(e.target.value)} />
              </Field>
              {!form.allDay && (
                <Field label={tc('time')}>
                  <Input type="time" value={form.startTime} onChange={(e) => changeStartTime(e.target.value)} />
                </Field>
              )}
              <Field label={form.allDay ? t('last_day') : t('end')}>
                <Input type="date" value={form.endDate} min={form.startDate} onChange={(e) => e.target.value && set('endDate', e.target.value)} />
              </Field>
              {!form.allDay && (
                <Field label={tc('time')}>
                  <Input type="time" value={form.endTime} onChange={(e) => e.target.value && set('endTime', e.target.value)} />
                </Field>
              )}
            </div>
            <Field label={t('location')}>
              <Input value={form.location} maxLength={500} onChange={(e) => set('location', e.target.value)} />
            </Field>
            <Field label={tc('description')}>
              <Textarea value={form.description} onChange={(e) => set('description', e.target.value)} />
            </Field>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <Field label={tc('category')}>
                <Select value={form.category} onChange={(e) => set('category', e.target.value)}>
                  <option value="">{t('no_category')}</option>
                  {categoryOptions.map((c) => (
                    <option key={c} value={c}>
                      {categoryLabel(t, c)}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('visibility')} hint={form.visibility === 'private' ? t('visibility_private_hint') : undefined}>
                <Select value={form.visibility} onChange={(e) => set('visibility', e.target.value as 'family' | 'private')}>
                  <option value="family">{t('visibility_family')}</option>
                  <option value="private">{t('visibility_private')}</option>
                </Select>
              </Field>
            </div>
            <div>
              <span className="block text-sm font-medium text-stone-700 mb-1.5">{t('color')}</span>
              <div className="flex flex-wrap gap-2" role="radiogroup" aria-label={t('color')}>
                <button
                  type="button"
                  role="radio"
                  aria-checked={form.color === ''}
                  aria-label={t('color_auto')}
                  title={t('color_auto')}
                  onClick={() => set('color', '')}
                  className={cn('h-9 w-9 rounded-full border-2 text-[10px] font-medium text-stone-500 bg-white', form.color === '' ? 'border-stone-800' : 'border-stone-200')}
                  style={form.category && CATEGORY_COLORS[form.category] ? { background: CATEGORY_COLORS[form.category], color: '#fff' } : undefined}
                >
                  A
                </button>
                {PALETTE.map((c) => (
                  <button
                    key={c}
                    type="button"
                    role="radio"
                    aria-checked={form.color === c}
                    aria-label={c}
                    onClick={() => set('color', c)}
                    className={cn('h-9 w-9 rounded-full border-2', form.color === c ? 'border-stone-800 ring-2 ring-white ring-inset' : 'border-transparent')}
                    style={{ background: c }}
                  />
                ))}
              </div>
            </div>

            <Section icon={<Users size={15} />} title={t('participants')}>
              {sortedPersons.length > 0 && (
                <div className="mb-3">
                  <span className="block text-xs text-stone-500 mb-1.5">{t('participants_persons')}</span>
                  <div className="flex flex-wrap gap-2">
                    {sortedPersons.map((p) => (
                      <Chip key={p.id} active={form.personIds.includes(p.id)} onClick={() => set('personIds', toggle(form.personIds, p.id))}>
                        {p.name}
                      </Chip>
                    ))}
                  </div>
                </div>
              )}
              <span className="block text-xs text-stone-500 mb-1.5">{t('participants_members')}</span>
              <div className="flex flex-wrap gap-2">
                {members.map((m) => (
                  <Chip key={m.user_id} active={form.userIds.includes(m.user_id)} onClick={() => set('userIds', toggle(form.userIds, m.user_id))}>
                    {userName(m)}
                  </Chip>
                ))}
              </div>
            </Section>

            <Section icon={<RepeatIcon size={15} />} title={t('repeat')}>
              {form.repeat.custom ? (
                <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                  <p className="text-sm text-stone-600">
                    {t('repeat_custom')} <code className="text-xs break-all">{form.repeat.custom}</code>
                  </p>
                  <Button variant="secondary" size="sm" onClick={() => setRepeat({ freq: 'none' })}>
                    {t('repeat_replace')}
                  </Button>
                </div>
              ) : (
                <div className="flex flex-col gap-3">
                  <div className="grid grid-cols-2 gap-3">
                    <Field label={t('repeat_freq')}>
                      <Select value={form.repeat.freq} onChange={(e) => setRepeat({ freq: e.target.value as Freq })}>
                        {(['none', 'DAILY', 'WEEKLY', 'MONTHLY', 'YEARLY'] as Freq[]).map((f) => (
                          <option key={f} value={f}>
                            {t(`freq_${f}`)}
                          </option>
                        ))}
                      </Select>
                    </Field>
                    {form.repeat.freq !== 'none' && (
                      <Field label={t(`interval_${form.repeat.freq}`)}>
                        <Input type="number" min={1} max={1000} inputMode="numeric" value={form.repeat.interval} onChange={(e) => setRepeat({ interval: Math.max(1, Number(e.target.value) || 1) })} />
                      </Field>
                    )}
                  </div>
                  {form.repeat.freq === 'WEEKLY' && (
                    <div className="flex flex-wrap gap-1.5" aria-label={t('weekdays')}>
                      {WEEKDAYS.map((d) => (
                        <Chip key={d} active={form.repeat.byday.includes(d)} onClick={() => setRepeat({ byday: toggle(form.repeat.byday, d) })}>
                          {t(`weekday_${d}`)}
                        </Chip>
                      ))}
                    </div>
                  )}
                  {form.repeat.freq !== 'none' && (
                    <div className="grid grid-cols-2 gap-3">
                      <Field label={t('repeat_end')}>
                        <Select value={form.repeat.end} onChange={(e) => setRepeat({ end: e.target.value as RepeatEnd })}>
                          <option value="never">{t('repeat_end_never')}</option>
                          <option value="until">{t('repeat_end_until')}</option>
                          <option value="count">{t('repeat_end_count')}</option>
                        </Select>
                      </Field>
                      {form.repeat.end === 'until' && (
                        <Field label={t('repeat_until')}>
                          <Input type="date" min={form.startDate} value={form.repeat.until} onChange={(e) => setRepeat({ until: e.target.value })} />
                        </Field>
                      )}
                      {form.repeat.end === 'count' && (
                        <Field label={t('repeat_count')}>
                          <Input type="number" min={1} max={5000} inputMode="numeric" value={form.repeat.count} onChange={(e) => setRepeat({ count: Math.max(1, Number(e.target.value) || 1) })} />
                        </Field>
                      )}
                    </div>
                  )}
                </div>
              )}
            </Section>
          </fieldset>

          <Section icon={<Bell size={15} />} title={t('reminders')}>
            <p className="text-xs text-stone-500 mb-2">{t('reminders_hint')}</p>
            <div className="flex flex-wrap gap-2 mb-2">
              {form.reminders.map((m) => (
                <Badge key={m} tone="violet" className="py-1">
                  {reminderLabel(t, m)}
                  {editable && (
                    <button type="button" className="ml-1 p-0.5" aria-label={tc('delete')} onClick={() => set('reminders', form.reminders.filter((x) => x !== m))}>
                      <X size={12} />
                    </button>
                  )}
                </Badge>
              ))}
              {form.reminders.length === 0 && <span className="text-sm text-stone-400">{t('no_reminders')}</span>}
            </div>
            {editable && form.reminders.length < 5 && (
              <Select
                className="sm:max-w-xs"
                value=""
                aria-label={t('reminder_add')}
                onChange={(e) => e.target.value !== '' && set('reminders', [...form.reminders, Number(e.target.value)])}
              >
                <option value="">{t('reminder_add')}</option>
                {REMINDER_PRESETS.filter((m) => !form.reminders.includes(m)).map((m) => (
                  <option key={m} value={m}>
                    {reminderLabel(t, m)}
                  </option>
                ))}
              </Select>
            )}
          </Section>
        </form>

        <Section icon={<Paperclip size={15} />} title={t('attachments')}>
          <ul className="flex flex-col gap-1.5 mb-2">
            {(detail.data?.attachments ?? []).map((f) => (
              <li key={f.id} className="flex items-center gap-2 text-sm">
                <button type="button" className="flex-1 min-w-0 text-left truncate text-violet-700 hover:underline min-h-[36px]" onClick={() => void downloadFile(`/events/${occ?.id}/attachments/${f.id}`, undefined, f.name)}>
                  <Download size={13} className="inline mr-1.5" />
                  {f.name}
                </button>
                <span className="text-xs text-stone-400">{formatBytes(f.size)}</span>
                {editable && (
                  <IconButton label={tc('delete')} onClick={() => void removeAttachment(f.id)}>
                    <Trash2 size={15} />
                  </IconButton>
                )}
              </li>
            ))}
            {pendingFiles.map((f, i) => (
              <li key={`${f.name}-${i}`} className="flex items-center gap-2 text-sm text-stone-600">
                <span className="flex-1 truncate">{f.name}</span>
                <IconButton label={tc('delete')} onClick={() => setPendingFiles((p) => p.filter((_, j) => j !== i))}>
                  <X size={15} />
                </IconButton>
              </li>
            ))}
          </ul>
          {(detail.data?.attachments ?? []).length === 0 && pendingFiles.length === 0 && <p className="text-sm text-stone-400 mb-2">{t('no_attachments')}</p>}
          {editable && (
            <>
              <input ref={fileInput} type="file" multiple className="hidden" onChange={(e) => void uploadNow(e.target.files).then(() => (e.target.value = ''))} />
              <Button variant="secondary" size="sm" icon={<Plus size={14} />} onClick={() => fileInput.current?.click()}>
                {t('attachment_add')}
              </Button>
            </>
          )}
        </Section>

        {occ && occ.visibility === 'family' && (confirmations.length > 0 || editable) && (
          <Section icon={<Send size={15} />} title={t('confirmations')}>
            {confirmations.length > 0 && (
              <ul className="flex flex-col gap-2 mb-3">
                {confirmations.map((c) => (
                  <li key={c.user_id} className="flex items-start gap-2 text-sm">
                    <div className="flex-1 min-w-0">
                      <span className="font-medium text-stone-800">{c.name}</span>{' '}
                      <Badge tone={c.status === 'accepted' ? 'green' : c.status === 'declined' ? 'red' : 'amber'}>{t(`status_${c.status}`)}</Badge>
                      {c.comment && <p className="text-stone-600 mt-0.5 break-words">{c.comment}</p>}
                      {c.decided_at && <p className="text-xs text-stone-400">{formatDateTime(c.decided_at)}</p>}
                    </div>
                    {editable && (
                      <IconButton label={t('confirm_withdraw')} onClick={() => void withdraw(c.user_id)}>
                        <X size={15} />
                      </IconButton>
                    )}
                  </li>
                ))}
              </ul>
            )}
            {editable && askable.length > 0 && (
              <div className="flex flex-col gap-2">
                <span className="text-xs text-stone-500">{t('confirm_request_hint')}</span>
                <div className="flex flex-wrap gap-2">
                  {askable.map((m) => (
                    <Chip key={m.user_id} active={requestIds.includes(m.user_id)} onClick={() => setRequestIds(toggle(requestIds, m.user_id))}>
                      {userName(m)}
                    </Chip>
                  ))}
                </div>
                <div>
                  <Button variant="secondary" size="sm" icon={<Send size={14} />} disabled={requestIds.length === 0} onClick={() => void requestConfirmation()}>
                    {t('confirm_request')}
                  </Button>
                </div>
              </div>
            )}
          </Section>
        )}
      </Modal>

      <ScopeDialog
        open={scopeFor !== null}
        mode={scopeFor ?? 'edit'}
        allowThis={scopeFor === 'delete' || !ruleChanged}
        onCancel={() => setScopeFor(null)}
        onChoose={(scope) => {
          const mode = scopeFor;
          setScopeFor(null);
          if (mode === 'delete') void remove(scope);
          else void persist(scope);
        }}
      />
      <ConfirmDialog
        open={confirmDelete}
        onCancel={() => setConfirmDelete(false)}
        onConfirm={() => {
          setConfirmDelete(false);
          void remove();
        }}
      />
    </>
  );
};
