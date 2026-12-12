import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { CalendarCheck, Save } from 'lucide-react';
import { Alert, Button, Checkbox, Field, Input, Modal, Select, Textarea } from '../../../ui';
import { ChildSelect } from '../../../components/ChildSelect';
import { extractError } from '../../../utils/apiError';
import { campaignsApi, type AppointmentInput, type CampaignInput } from '../api';
import type { Attempt, Campaign, Channel, Contact, Outcome } from '../types';
import { CAMPAIGN_STATUSES, CHANNELS, PHONE_OUTCOMES, WRITTEN_OUTCOMES } from '../types';
import { addressLine, isoToLocalInput, localInputToIso } from '../utils';
import { AppointmentFields } from './AppointmentFields';

/** Create or edit a campaign. */
export const CampaignDialog = ({ campaign, onClose, onSaved }: { campaign: Campaign | null; onClose: () => void; onSaved: (c: Campaign) => void }) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const [form, setForm] = useState<CampaignInput>(() => ({
    title: campaign?.title ?? '',
    goal: campaign?.goal ?? '',
    person_id: campaign?.person_id ?? null,
    status: campaign?.status ?? 'active',
    followup_days_email: campaign?.followup_days_email ?? 5,
    result_note: campaign?.result_note ?? '',
  }));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const set = (patch: Partial<CampaignInput>) => setForm({ ...form, ...patch });

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      onSaved(campaign ? await campaignsApi.update(campaign.id, form) : await campaignsApi.create(form));
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open onClose={onClose} title={campaign ? t('campaign_edit') : t('campaign_new')}>
      <form onSubmit={submit} className="space-y-4">
        {error && <Alert tone="error">{error}</Alert>}
        <Field label={t('campaign_title')}>
          <Input value={form.title} onChange={(e) => set({ title: e.target.value })} required autoFocus placeholder={t('campaign_title_placeholder')} />
        </Field>
        <Field label={t('campaign_goal')} hint={t('campaign_goal_hint')}>
          <Textarea value={form.goal} rows={3} onChange={(e) => set({ goal: e.target.value })} placeholder={t('campaign_goal_placeholder')} />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label={tc('child')}>
            <ChildSelect value={form.person_id} onChange={(id) => set({ person_id: id })} />
          </Field>
          <Field label={t('followup_days')} hint={t('followup_days_hint')}>
            <Input type="number" inputMode="numeric" min={1} max={90} value={form.followup_days_email} onChange={(e) => set({ followup_days_email: Number(e.target.value) })} />
          </Field>
        </div>
        {campaign && (
          <>
            <Field label={tc('status')}>
              <Select value={form.status} onChange={(e) => set({ status: e.target.value as CampaignInput['status'] })}>
                {CAMPAIGN_STATUSES.map((s) => (
                  <option key={s} value={s}>
                    {t(`campaign_status_${s}`)}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('result_note')}>
              <Textarea value={form.result_note} rows={2} onChange={(e) => set({ result_note: e.target.value })} />
            </Field>
          </>
        )}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" icon={<Save size={15} />} loading={busy}>
            {campaign ? tc('save') : tc('create')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};

/** Finish a campaign: status done with a result note. */
export const FinishDialog = ({ campaign, onClose, onSaved }: { campaign: Campaign; onClose: () => void; onSaved: () => void }) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const [note, setNote] = useState(campaign.result_note);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async () => {
    setBusy(true);
    try {
      await campaignsApi.update(campaign.id, {
        title: campaign.title,
        goal: campaign.goal,
        person_id: campaign.person_id,
        status: 'done',
        followup_days_email: campaign.followup_days_email,
        result_note: note,
      });
      onSaved();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={t('finish_campaign')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button variant="success" loading={busy} onClick={submit}>
            {t('finish_campaign')}
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {error && <Alert tone="error">{error}</Alert>}
        <p className="text-sm text-stone-600">{t('finish_hint')}</p>
        <Field label={t('result_note')}>
          <Textarea value={note} rows={3} onChange={(e) => setNote(e.target.value)} placeholder={t('result_note_placeholder')} />
        </Field>
      </div>
    </Modal>
  );
};

/** Record an appointment for an entry (creates a calendar event). */
export const AppointmentDialog = ({ entryId, contact, onClose, onSaved }: { entryId: number; contact: Contact; onClose: () => void; onSaved: (finished: boolean) => void }) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const [appt, setAppt] = useState<AppointmentInput>({ date: '', time: '', duration_minutes: 60, location: addressLine(contact), kind: 'first_consultation', notes: '' });
  const [finish, setFinish] = useState(false);
  const [resultNote, setResultNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await campaignsApi.createAppointment(entryId, { ...appt, finish_campaign: finish, result_note: resultNote });
      onSaved(finish);
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal open onClose={onClose} title={t('appointment_for', { name: contact.name })}>
      <form onSubmit={submit} className="space-y-4">
        {error && <Alert tone="error">{error}</Alert>}
        <AppointmentFields value={appt} onChange={setAppt} />
        <p className="text-xs text-stone-500">{t('appointment_calendar_hint')}</p>
        <Checkbox label={t('finish_campaign')} checked={finish} onChange={(e) => setFinish(e.target.checked)} />
        {finish && (
          <Field label={t('result_note')}>
            <Input value={resultNote} onChange={(e) => setResultNote(e.target.value)} placeholder={t('result_note_placeholder')} />
          </Field>
        )}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" variant="success" icon={<CalendarCheck size={15} />} loading={busy}>
            {t('appointment_save')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};

/** Edit the protocol fields of an attempt. */
export const AttemptEditDialog = ({ attempt, onClose, onSaved }: { attempt: Attempt; onClose: () => void; onSaved: () => void }) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const [form, setForm] = useState({
    occurred_at: isoToLocalInput(attempt.occurred_at),
    channel: attempt.channel,
    direction: attempt.direction,
    used_value: attempt.used_value,
    outcome: attempt.outcome,
    spoken_with: attempt.spoken_with,
    duration: attempt.duration_minutes != null ? String(attempt.duration_minutes) : '',
    notes: attempt.notes,
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const set = (patch: Partial<typeof form>) => setForm({ ...form, ...patch });
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await campaignsApi.updateAttempt(attempt.id, {
        occurred_at: localInputToIso(form.occurred_at) ?? undefined,
        channel: form.channel,
        direction: form.direction,
        used_value: form.used_value,
        outcome: form.outcome,
        spoken_with: form.spoken_with,
        duration_minutes: form.duration ? Number(form.duration) : null,
        notes: form.notes,
      });
      onSaved();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal open onClose={onClose} title={t('attempt_edit')}>
      <form onSubmit={submit} className="space-y-4">
        {error && <Alert tone="error">{error}</Alert>}
        <p className="text-xs text-stone-500">{t('attempt_edit_hint')}</p>
        <div className="grid grid-cols-2 gap-3">
          <Field label={t('occurred_at')} className="col-span-2">
            <Input type="datetime-local" value={form.occurred_at} onChange={(e) => set({ occurred_at: e.target.value })} required />
          </Field>
          <Field label={t('channel')}>
            <Select value={form.channel} onChange={(e) => set({ channel: e.target.value as Channel })}>
              {CHANNELS.map((c) => (
                <option key={c} value={c}>
                  {t(`channel_${c}`)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('direction')}>
            <Select value={form.direction} onChange={(e) => set({ direction: e.target.value as Attempt['direction'] })}>
              <option value="outbound">{t('direction_outbound')}</option>
              <option value="inbound">{t('direction_inbound')}</option>
            </Select>
          </Field>
          <Field label={t('outcome')}>
            <Select value={form.outcome} onChange={(e) => set({ outcome: e.target.value as Outcome })}>
              {[...PHONE_OUTCOMES, ...WRITTEN_OUTCOMES].map((o) => (
                <option key={o} value={o}>
                  {t(`outcome_${o}`)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('duration_minutes')}>
            <Input type="number" min={0} inputMode="numeric" value={form.duration} onChange={(e) => set({ duration: e.target.value })} />
          </Field>
          <Field label={t('used_value')} className="col-span-2 sm:col-span-1">
            <Input value={form.used_value} onChange={(e) => set({ used_value: e.target.value })} />
          </Field>
          <Field label={t('spoken_with')} className="col-span-2 sm:col-span-1">
            <Input value={form.spoken_with} onChange={(e) => set({ spoken_with: e.target.value })} />
          </Field>
          <Field label={tc('notes')} className="col-span-2">
            <Textarea value={form.notes} rows={3} onChange={(e) => set({ notes: e.target.value })} />
          </Field>
        </div>
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" icon={<Save size={15} />} loading={busy}>
            {tc('save')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};
