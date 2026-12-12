import { useTranslation } from 'react-i18next';
import { Field, Input, Select, Textarea } from '../../../ui';
import type { AppointmentInput } from '../api';
import { APPOINTMENT_KINDS, type AppointmentKind } from '../types';

/** Date, time, duration, type, location and notes of an appointment. */
export const AppointmentFields = ({ value, onChange }: { value: AppointmentInput; onChange: (v: AppointmentInput) => void }) => {
  const { t } = useTranslation('campaigns');
  const set = (patch: Partial<AppointmentInput>) => onChange({ ...value, ...patch });
  return (
    <div className="grid grid-cols-2 gap-3">
      <Field label={t('appt_date')}>
        <Input type="date" value={value.date} onChange={(e) => set({ date: e.target.value })} required />
      </Field>
      <Field label={t('appt_time')}>
        <Input type="time" value={value.time} onChange={(e) => set({ time: e.target.value })} required />
      </Field>
      <Field label={t('appt_duration')}>
        <Select value={value.duration_minutes} onChange={(e) => set({ duration_minutes: Number(e.target.value) })}>
          {[15, 30, 45, 60, 90, 120, 180, 240].map((m) => (
            <option key={m} value={m}>
              {t('minutes', { count: m })}
            </option>
          ))}
        </Select>
      </Field>
      <Field label={t('appt_kind')}>
        <Select value={value.kind} onChange={(e) => set({ kind: e.target.value as AppointmentKind })}>
          {APPOINTMENT_KINDS.map((k) => (
            <option key={k} value={k}>
              {t(`appt_kind_${k}`)}
            </option>
          ))}
        </Select>
      </Field>
      <Field label={t('appt_location')} className="col-span-2">
        <Input value={value.location} onChange={(e) => set({ location: e.target.value })} />
      </Field>
      <Field label={t('appt_notes')} className="col-span-2">
        <Textarea value={value.notes} rows={2} onChange={(e) => set({ notes: e.target.value })} placeholder={t('appt_notes_placeholder')} />
      </Field>
    </div>
  );
};
