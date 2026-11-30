import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Button, Field, Input, Modal, Select } from '../../../ui';
import type { WeekMode } from '../types';

export interface TimetableSettings {
  name: string;
  valid_from: string | null;
  valid_to: string | null;
  week_mode: WeekMode;
  ab_reference_monday: string | null;
}

/** Name, validity and A/B rhythm of a timetable. */
export const TimetableForm = ({ initial, title, error, busy, onClose, onSave }: { initial: TimetableSettings; title: string; error?: string | null; busy?: boolean; onClose: () => void; onSave: (s: TimetableSettings) => void }) => {
  const { t: tc } = useTranslation('common');
  const [s, setS] = useState(initial);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    onSave(s);
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={title}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="timetable-form" loading={busy}>
            {tc('save')}
          </Button>
        </>
      }
    >
      <form id="timetable-form" onSubmit={submit} className="space-y-3">
        {error && <Alert tone="error">{error}</Alert>}
        <SettingsFields s={s} setS={setS} />
      </form>
    </Modal>
  );
};

/** Fields shared by the settings dialog and the import preview. */
export const SettingsFields = ({ s, setS }: { s: TimetableSettings; setS: (s: TimetableSettings) => void }) => {
  const { t } = useTranslation('timetable');
  return (
    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <Field label={`${t('name')} *`} className="sm:col-span-2">
        <Input required value={s.name} placeholder={t('name_placeholder')} onChange={(e) => setS({ ...s, name: e.target.value })} />
      </Field>
      <Field label={t('valid_from')}>
        <Input type="date" value={s.valid_from ?? ''} onChange={(e) => setS({ ...s, valid_from: e.target.value || null })} />
      </Field>
      <Field label={t('valid_to')}>
        <Input type="date" value={s.valid_to ?? ''} onChange={(e) => setS({ ...s, valid_to: e.target.value || null })} />
      </Field>
      <Field label={t('week_mode')}>
        <Select value={s.week_mode} onChange={(e) => setS({ ...s, week_mode: e.target.value as WeekMode })}>
          <option value="none">{t('week_mode_none')}</option>
          <option value="ab">{t('week_mode_ab')}</option>
        </Select>
      </Field>
      {s.week_mode === 'ab' && (
        <Field label={t('ab_reference')} hint={t('ab_reference_hint')}>
          <Input type="date" value={s.ab_reference_monday ?? ''} onChange={(e) => setS({ ...s, ab_reference_monday: e.target.value || null })} />
        </Field>
      )}
    </div>
  );
};
