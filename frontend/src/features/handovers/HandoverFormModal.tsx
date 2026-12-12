import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import api from '../../api';
import { Alert, Button, Checkbox, Field, Input, Modal, Select } from '../../ui';
import { ChildSelect } from '../../components/ChildSelect';
import { useAsync } from '../../lib/useAsync';
import { useAuthStore } from '../../store';
import { userName } from '../../types';
import { extractError } from '../../utils/apiError';
import { toLocalInput } from '../lists/dateInput';
import { useMembers } from '../lists/useMembers';
import type { ListTemplate } from '../lists/types';
import { handoverBody, type Handover } from './types';

interface Props {
  onClose: () => void;
  onSaved: (h: Handover) => void;
  /** Planned handover to edit; without it a new one is created. */
  handover?: Handover | null;
}

/** Create or edit a planned handover: child, from/to member, date and time, place, template, calendar. */
export const HandoverFormModal = ({ onClose, onSaved, handover }: Props) => {
  const { t } = useTranslation('handovers');
  const { t: tc } = useTranslation('common');
  const user = useAuthStore((s) => s.user);
  const members = useMembers();
  const templates = useAsync(() => (handover ? Promise.resolve([]) : api.get<ListTemplate[]>('/list-templates').then((r) => r.data)), [handover]);
  const [personId, setPersonId] = useState<number | null>(handover?.person_id ?? null);
  const [fromId, setFromId] = useState<number | null>(handover ? handover.from_user_id : (user?.id ?? null));
  const [toId, setToId] = useState<number | null>(handover?.to_user_id ?? null);
  const [when, setWhen] = useState(handover ? toLocalInput(handover.scheduled_at) : '');
  const [location, setLocation] = useState(handover?.location ?? '');
  const [templateId, setTemplateId] = useState<number | null>(null);
  const [calendar, setCalendar] = useState(handover ? handover.event_id != null : true);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    const fields = { person_id: personId, from_user_id: fromId, to_user_id: toId, scheduled_at: when, location, add_to_calendar: calendar };
    try {
      const res = handover
        ? await api.put<Handover>(`/handovers/${handover.id}`, { ...handoverBody(handover), ...fields })
        : await api.post<Handover>('/handovers', { ...fields, template_id: templateId });
      onSaved(res.data);
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setSaving(false);
    }
  };

  const memberSelect = (value: number | null, onChange: (v: number | null) => void) => (
    <Select value={value ?? ''} onChange={(e) => onChange(e.target.value ? Number(e.target.value) : null)}>
      <option value="">{t('nobody')}</option>
      {members.map((m) => (
        <option key={m.user_id} value={m.user_id}>
          {userName(m)}
        </option>
      ))}
    </Select>
  );

  return (
    <Modal
      open
      onClose={onClose}
      title={handover ? t('edit') : t('new')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="handover-form" loading={saving}>
            {handover ? tc('save') : tc('create')}
          </Button>
        </>
      }
    >
      <form id="handover-form" onSubmit={submit} className="space-y-4">
        {error && <Alert tone="error">{error}</Alert>}
        <Field label={tc('child')}>
          <ChildSelect value={personId} onChange={setPersonId} />
        </Field>
        <div className="grid sm:grid-cols-2 gap-4">
          <Field label={t('from')}>{memberSelect(fromId, setFromId)}</Field>
          <Field label={t('to')}>{memberSelect(toId, setToId)}</Field>
          <Field label={t('when')}>
            <Input type="datetime-local" value={when} onChange={(e) => setWhen(e.target.value)} required />
          </Field>
          <Field label={t('location')}>
            <Input value={location} onChange={(e) => setLocation(e.target.value)} maxLength={500} placeholder={t('location_placeholder')} />
          </Field>
        </div>
        {!handover && (templates.data ?? []).length > 0 && (
          <Field label={t('template')} hint={t('template_hint')}>
            <Select value={templateId ?? ''} onChange={(e) => setTemplateId(e.target.value ? Number(e.target.value) : null)}>
              <option value="">{t('no_template')}</option>
              {(templates.data ?? []).map((tp) => (
                <option key={tp.id} value={tp.id}>
                  {tp.title}
                </option>
              ))}
            </Select>
          </Field>
        )}
        <Checkbox label={t('add_to_calendar')} checked={calendar} onChange={(e) => setCalendar(e.target.checked)} />
      </form>
    </Modal>
  );
};
