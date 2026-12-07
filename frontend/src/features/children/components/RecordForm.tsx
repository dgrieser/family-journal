import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Button, Checkbox, Field, Input, Modal, Select } from '../../../ui';
import { extractError } from '../../../utils/apiError';
import { todayISO } from '../../../lib/format';
import { childrenApi, primaryPhone } from '../api';
import type { ChildRecord, RecordData, RecordType } from '../types';
import { ContactPicker } from './ContactPicker';

type FieldKind = 'text' | 'date' | 'number' | 'severity';
interface FieldDef {
  key: string;
  kind?: FieldKind;
  required?: boolean;
}

/** Fields of each record type (keys match the backend payloads). */
const FIELDS: Record<RecordType, FieldDef[]> = {
  diagnosis: [{ key: 'name', required: true }, { key: 'icd10' }, { key: 'diagnosed_on', kind: 'date' }, { key: 'by' }],
  medication: [{ key: 'name', required: true }, { key: 'dose' }, { key: 'schedule' }, { key: 'since', kind: 'date' }, { key: 'until', kind: 'date' }, { key: 'prescribed_by' }],
  allergy: [{ key: 'name', required: true }, { key: 'severity', kind: 'severity' }, { key: 'reaction' }],
  vaccination: [{ key: 'name', required: true }, { key: 'date', kind: 'date' }, { key: 'batch' }],
  size: [{ key: 'date', kind: 'date', required: true }, { key: 'height_cm', kind: 'number' }, { key: 'weight_kg', kind: 'number' }, { key: 'clothing' }, { key: 'shoe' }],
  emergency_contact: [{ key: 'name', required: true }, { key: 'relation' }, { key: 'phone' }],
  doctor: [{ key: 'name', required: true }, { key: 'specialty' }, { key: 'phone' }],
  therapy: [{ key: 'name', required: true }, { key: 'provider' }, { key: 'frequency' }, { key: 'since', kind: 'date' }, { key: 'until', kind: 'date' }],
};

const withContact: RecordType[] = ['emergency_contact', 'doctor', 'therapy'];
const withPost: RecordType[] = ['medication', 'diagnosis'];

interface Props {
  childId: number;
  type: RecordType;
  record?: ChildRecord | null;
  onClose: () => void;
  onSaved: () => void;
}

/** Create or edit one record of the child vault. */
export const RecordForm = ({ childId, type, record, onClose, onSaved }: Props) => {
  const { t } = useTranslation('children');
  const { t: tc } = useTranslation('common');
  const [data, setData] = useState<RecordData>(() => record?.data ?? (type === 'size' ? { date: todayISO() } : {}));
  const [contactId, setContactId] = useState<number | null>(record?.contact_id ?? null);
  const [createPost, setCreatePost] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const set = (key: string, value: string) => setData((d) => ({ ...d, [key]: value }));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    const payload: RecordData = {};
    for (const f of FIELDS[type]) {
      const v = data[f.key];
      if (v === undefined || v === null || v === '') continue;
      payload[f.key] = f.kind === 'number' ? Number(String(v).replace(',', '.')) : v;
    }
    try {
      const body = { type, data: payload, contact_id: contactId, create_post: createPost };
      if (record) await childrenApi.updateRecord(record.id, body);
      else await childrenApi.createRecord(childId, body);
      onSaved();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      title={t(record ? 'record_edit' : 'record_add', { type: t(`type.${type}`) })}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="child-record-form" loading={saving}>
            {tc('save')}
          </Button>
        </>
      }
    >
      <form id="child-record-form" onSubmit={submit} className="space-y-3">
        {error && <Alert tone="error">{error}</Alert>}
        {withContact.includes(type) && (
          <>
            <ContactPicker
              onPick={(c) => {
                setContactId(c.id);
                setData((d) => ({
                  ...d,
                  name: type === 'therapy' ? d.name : c.name,
                  provider: type === 'therapy' ? c.name : d.provider,
                  // Keep typed values only when the same contact is picked again; a
                  // different contact never inherits the previous contact's details.
                  phone: primaryPhone(c) || (c.id === contactId ? d.phone : ''),
                  specialty: c.specialty || (c.id === contactId ? d.specialty : ''),
                }));
              }}
            />
            {contactId && (
              <div className="flex items-center justify-between text-xs text-stone-500">
                <span>{t('contact_linked')}</span>
                <button type="button" className="underline min-h-[32px]" onClick={() => setContactId(null)}>
                  {t('contact_unlink')}
                </button>
              </div>
            )}
          </>
        )}
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          {FIELDS[type].map((f) => (
            <Field key={f.key} label={`${t(`field.${f.key}`)}${f.required ? ' *' : ''}`} className={f.key === 'name' ? 'sm:col-span-2' : undefined}>
              {f.kind === 'severity' ? (
                <Select value={String(data[f.key] ?? '')} onChange={(e) => set(f.key, e.target.value)}>
                  <option value="">–</option>
                  {['mild', 'moderate', 'severe'].map((s) => (
                    <option key={s} value={s}>
                      {t(`severity.${s}`)}
                    </option>
                  ))}
                </Select>
              ) : (
                <Input
                  type={f.kind === 'date' ? 'date' : 'text'}
                  inputMode={f.kind === 'number' ? 'decimal' : undefined}
                  required={f.required}
                  value={String(data[f.key] ?? '')}
                  onChange={(e) => set(f.key, e.target.value)}
                />
              )}
            </Field>
          ))}
        </div>
        {!record && withPost.includes(type) && <Checkbox label={t('create_post')} checked={createPost} onChange={(e) => setCreatePost(e.target.checked)} />}
      </form>
    </Modal>
  );
};
