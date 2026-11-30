import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { ArrowLeft, Baby, CalendarDays, FileDown, FolderOpen, Plus, ShieldAlert } from 'lucide-react';
import api from '../../api';
import { Alert, Button, Card, Field, Input, PageHeader, SectionTitle, Select, Spinner, Tabs, Textarea } from '../../ui';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { useAsync } from '../../lib/useAsync';
import { downloadFile } from '../../lib/download';
import { todayISO } from '../../lib/format';
import { useCan } from '../../store';
import { extractError } from '../../utils/apiError';
import { ageOf, childrenApi, formatPlainDate } from './api';
import type { ChildProfile, ChildRecord, RecordType } from './types';
import { RecordForm } from './components/RecordForm';
import { RecordList } from './components/RecordList';

type Tab = 'profile' | 'health' | 'sizes' | 'contacts' | 'links';

const isCurrent = (r: ChildRecord, today: string) => (!r.valid_to || r.valid_to >= today) && (!r.valid_from || r.valid_from <= today);

/** Child page with tabs; caregivers (emergency access) see the emergency view only. */
export const ChildDetailPage = () => {
  const { id } = useParams();
  const childId = Number(id);
  const { t, i18n } = useTranslation('children');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const canWrite = can('child.write');
  const profile = useAsync(() => childrenApi.profile(childId), [childId]);
  const records = useAsync(() => childrenApi.records(childId), [childId]);
  const [tab, setTab] = useState<Tab>('profile');
  const [form, setForm] = useState<{ type: RecordType; record?: ChildRecord } | null>(null);
  const [deleting, setDeleting] = useState<ChildRecord | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const [pdfBusy, setPdfBusy] = useState(false);

  const byType = useMemo(() => {
    const m: Partial<Record<RecordType, ChildRecord[]>> = {};
    for (const r of records.data ?? []) (m[r.type] ??= []).push(r);
    return m;
  }, [records.data]);
  const list = (type: RecordType) => byType[type] ?? [];

  if (profile.loading && !profile.data) return <Spinner />;
  if (profile.error || !profile.data) return <Alert tone="error">{profile.error ?? tc('error')}</Alert>;

  const view = profile.data;
  const age = ageOf(view.profile.birth_date);
  const today = todayISO();

  const downloadSheet = async () => {
    setPdfBusy(true);
    try {
      await downloadFile(`/children/${childId}/emergency.pdf`, undefined, 'notfallblatt.pdf');
    } catch (err) {
      setMessage(extractError(err, tc('error')));
    } finally {
      setPdfBusy(false);
    }
  };

  const confirmDelete = async () => {
    if (!deleting) return;
    try {
      await childrenApi.deleteRecord(deleting.id);
      setDeleting(null);
      await records.reload();
    } catch (err) {
      setDeleting(null);
      setMessage(extractError(err, tc('error')));
    }
  };

  const listProps = (type: RecordType, title: string, items = list(type)) => ({
    title,
    type,
    records: items,
    canWrite,
    emptyText: t('none_yet'),
    onAdd: (tp: RecordType) => setForm({ type: tp }),
    onEdit: (r: ChildRecord) => setForm({ type: r.type, record: r }),
    onDelete: (r: ChildRecord) => setDeleting(r),
  });

  const medications = list('medication');
  const header = (
    <PageHeader
      title={view.child.name}
      icon={<Baby size={20} />}
      subtitle={[age !== null ? t('age_years', { count: age }) : null, view.profile.birth_date ? formatPlainDate(view.profile.birth_date, i18n.language) : null].filter(Boolean).join(' · ')}
      actions={
        <>
          <Link to="/children">
            <Button variant="ghost" icon={<ArrowLeft size={15} />}>
              {tc('back')}
            </Button>
          </Link>
          <Button variant="secondary" icon={<FileDown size={15} />} loading={pdfBusy} onClick={downloadSheet}>
            {t('emergency_pdf')}
          </Button>
        </>
      }
    />
  );

  return (
    <div>
      {header}
      {message && (
        <Alert tone="error" onDismiss={() => setMessage(null)} className="mb-3">
          {message}
        </Alert>
      )}
      {records.error && <Alert tone="error">{records.error}</Alert>}
      {view.restricted ? (
        <div className="space-y-3">
          <Alert tone="info">
            <ShieldAlert size={14} className="inline mr-1" />
            {t('restricted_hint')}
          </Alert>
          <InsuranceCard profile={view.profile} />
          <RecordList {...listProps('allergy', t('section.allergies'))} />
          <RecordList {...listProps('medication', t('section.medications_current'))} />
          <RecordList {...listProps('emergency_contact', t('section.emergency_contacts'))} />
          <RecordList {...listProps('doctor', t('section.doctors'))} />
        </div>
      ) : (
        <>
          <Tabs
            value={tab}
            onChange={setTab}
            items={[
              { value: 'profile', label: t('tab.profile') },
              { value: 'health', label: t('tab.health') },
              { value: 'sizes', label: t('tab.sizes'), count: list('size').length },
              { value: 'contacts', label: t('tab.contacts') },
              { value: 'links', label: t('tab.links') },
            ]}
          />
          {tab === 'profile' && <ProfileTab childId={childId} profile={view.profile} canWrite={canWrite} onSaved={() => void profile.reload()} />}
          {tab === 'health' && (
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
              <RecordList {...listProps('diagnosis', t('section.diagnoses'))} />
              <RecordList {...listProps('allergy', t('section.allergies'))} />
              <RecordList {...listProps('medication', t('section.medications_current'), medications.filter((r) => isCurrent(r, today)))} />
              <RecordList {...listProps('medication', t('section.medications_past'), medications.filter((r) => !isCurrent(r, today)))} />
              <RecordList {...listProps('vaccination', t('section.vaccinations'))} />
              <RecordList {...listProps('therapy', t('section.therapies'))} />
            </div>
          )}
          {tab === 'sizes' && <SizesTab childId={childId} records={list('size')} canWrite={canWrite} onChanged={() => void records.reload()} onEdit={(r) => setForm({ type: 'size', record: r })} onDelete={setDeleting} />}
          {tab === 'contacts' && (
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
              <RecordList {...listProps('doctor', t('section.doctors'))} />
              <RecordList {...listProps('emergency_contact', t('section.emergency_contacts'))} />
            </div>
          )}
          {tab === 'links' && <LinksTab childId={childId} />}
        </>
      )}
      {form && (
        <RecordForm
          childId={childId}
          type={form.type}
          record={form.record}
          onClose={() => setForm(null)}
          onSaved={() => {
            setForm(null);
            void records.reload();
          }}
        />
      )}
      <ConfirmDialog open={!!deleting} onCancel={() => setDeleting(null)} onConfirm={confirmDelete} />
    </div>
  );
};

const InsuranceCard = ({ profile }: { profile: ChildProfile }) => {
  const { t } = useTranslation('children');
  return (
    <Card>
      <SectionTitle>{t('section.insurance')}</SectionTitle>
      <dl className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-sm">
        <div>
          <dt className="text-stone-500">{t('field.insurance_provider')}</dt>
          <dd className="text-stone-800">{profile.insurance_provider || '–'}</dd>
        </div>
        <div>
          <dt className="text-stone-500">{t('field.insurance_number')}</dt>
          <dd className="text-stone-800 break-all">{profile.insurance_number || '–'}</dd>
        </div>
      </dl>
    </Card>
  );
};

const emptyProfile: ChildProfile = {
  birth_date: null,
  care_level: null,
  care_level_since: null,
  insurance_provider: null,
  insurance_number: null,
  school_or_kita: null,
  class_name: null,
  notes: null,
};

const ProfileTab = ({ childId, profile, canWrite, onSaved }: { childId: number; profile: ChildProfile; canWrite: boolean; onSaved: () => void }) => {
  const { t } = useTranslation('children');
  const { t: tc } = useTranslation('common');
  const [form, setForm] = useState<ChildProfile>({ ...emptyProfile, ...profile });
  const [saving, setSaving] = useState(false);
  const [status, setStatus] = useState<{ tone: 'success' | 'error'; text: string } | null>(null);
  const set = <K extends keyof ChildProfile>(k: K, v: ChildProfile[K]) => setForm((f) => ({ ...f, [k]: v }));
  const text = (k: keyof ChildProfile) => (form[k] === null || form[k] === undefined ? '' : String(form[k]));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      await childrenApi.saveProfile(childId, form);
      setStatus({ tone: 'success', text: tc('saved') });
      onSaved();
    } catch (err) {
      setStatus({ tone: 'error', text: extractError(err, tc('error')) });
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card>
      <form onSubmit={submit} className="space-y-4">
        {status && (
          <Alert tone={status.tone} onDismiss={() => setStatus(null)}>
            {status.text}
          </Alert>
        )}
        <fieldset disabled={!canWrite} className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <Field label={t('field.birth_date')}>
            <Input type="date" value={text('birth_date')} onChange={(e) => set('birth_date', e.target.value || null)} />
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field label={t('field.care_level')}>
              <Select value={text('care_level')} onChange={(e) => set('care_level', e.target.value ? Number(e.target.value) : null)}>
                <option value="">{t('care_level_none')}</option>
                {[1, 2, 3, 4, 5].map((n) => (
                  <option key={n} value={n}>
                    {t('care_level_short', { level: n })}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('field.care_level_since')}>
              <Input type="date" value={text('care_level_since')} disabled={!form.care_level} onChange={(e) => set('care_level_since', e.target.value || null)} />
            </Field>
          </div>
          <Field label={t('field.insurance_provider')}>
            <Input value={text('insurance_provider')} onChange={(e) => set('insurance_provider', e.target.value)} />
          </Field>
          <Field label={t('field.insurance_number')}>
            <Input value={text('insurance_number')} onChange={(e) => set('insurance_number', e.target.value)} />
          </Field>
          <Field label={t('field.school_or_kita')}>
            <Input value={text('school_or_kita')} onChange={(e) => set('school_or_kita', e.target.value)} />
          </Field>
          <Field label={t('field.class_name')}>
            <Input value={text('class_name')} onChange={(e) => set('class_name', e.target.value)} />
          </Field>
          <Field label={tc('notes')} className="sm:col-span-2">
            <Textarea value={text('notes')} onChange={(e) => set('notes', e.target.value)} />
          </Field>
        </fieldset>
        {canWrite && (
          <div className="flex justify-end">
            <Button type="submit" loading={saving}>
              {tc('save')}
            </Button>
          </div>
        )}
      </form>
    </Card>
  );
};

const SizesTab = ({
  childId,
  records,
  canWrite,
  onChanged,
  onEdit,
  onDelete,
}: {
  childId: number;
  records: ChildRecord[];
  canWrite: boolean;
  onChanged: () => void;
  onEdit: (r: ChildRecord) => void;
  onDelete: (r: ChildRecord) => void;
}) => {
  const { t, i18n } = useTranslation('children');
  const { t: tc } = useTranslation('common');
  const [row, setRow] = useState({ date: todayISO(), height_cm: '', weight_kg: '', clothing: '', shoe: '' });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const sorted = [...records].sort((a, b) => String(b.data.date).localeCompare(String(a.data.date)));

  const add = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    const data: Record<string, string | number> = { date: row.date };
    if (row.height_cm) data.height_cm = Number(row.height_cm.replace(',', '.'));
    if (row.weight_kg) data.weight_kg = Number(row.weight_kg.replace(',', '.'));
    if (row.clothing) data.clothing = row.clothing;
    if (row.shoe) data.shoe = row.shoe;
    try {
      await childrenApi.createRecord(childId, { type: 'size', data });
      setRow({ date: todayISO(), height_cm: '', weight_kg: '', clothing: '', shoe: '' });
      onChanged();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-3">
      {canWrite && (
        <Card>
          <form onSubmit={add} className="space-y-3">
            {error && <Alert tone="error">{error}</Alert>}
            <div className="grid grid-cols-2 sm:grid-cols-5 gap-2">
              <Field label={t('field.date')} className="col-span-2 sm:col-span-1">
                <Input type="date" required value={row.date} onChange={(e) => setRow({ ...row, date: e.target.value })} />
              </Field>
              <Field label={t('field.height_cm')}>
                <Input inputMode="decimal" value={row.height_cm} onChange={(e) => setRow({ ...row, height_cm: e.target.value })} />
              </Field>
              <Field label={t('field.weight_kg')}>
                <Input inputMode="decimal" value={row.weight_kg} onChange={(e) => setRow({ ...row, weight_kg: e.target.value })} />
              </Field>
              <Field label={t('field.clothing')}>
                <Input value={row.clothing} onChange={(e) => setRow({ ...row, clothing: e.target.value })} />
              </Field>
              <Field label={t('field.shoe')}>
                <Input value={row.shoe} onChange={(e) => setRow({ ...row, shoe: e.target.value })} />
              </Field>
            </div>
            <div className="flex justify-end">
              <Button type="submit" icon={<Plus size={15} />} loading={busy}>
                {tc('add')}
              </Button>
            </div>
          </form>
        </Card>
      )}
      <Card padded={false}>
        {sorted.length === 0 ? (
          <p className="p-4 text-sm text-stone-500">{t('none_yet')}</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead className="bg-stone-50 text-left text-xs text-stone-500">
                <tr>
                  <th className="px-3 py-2 font-medium">{t('field.date')}</th>
                  <th className="px-3 py-2 font-medium">{t('field.height_cm')}</th>
                  <th className="px-3 py-2 font-medium">{t('field.weight_kg')}</th>
                  <th className="px-3 py-2 font-medium">{t('field.clothing')}</th>
                  <th className="px-3 py-2 font-medium">{t('field.shoe')}</th>
                  {canWrite && <th className="px-3 py-2" />}
                </tr>
              </thead>
              <tbody className="divide-y divide-stone-100">
                {sorted.map((r) => (
                  <tr key={r.id}>
                    <td className="px-3 py-2 whitespace-nowrap">{formatPlainDate(String(r.data.date ?? ''), i18n.language)}</td>
                    <td className="px-3 py-2 tabular-nums">{r.data.height_cm ?? '–'}</td>
                    <td className="px-3 py-2 tabular-nums">{r.data.weight_kg ?? '–'}</td>
                    <td className="px-3 py-2">{r.data.clothing ?? '–'}</td>
                    <td className="px-3 py-2">{r.data.shoe ?? '–'}</td>
                    {canWrite && (
                      <td className="px-1 py-1 text-right whitespace-nowrap">
                        <Button size="sm" variant="ghost" onClick={() => onEdit(r)}>
                          {tc('edit')}
                        </Button>
                        <Button size="sm" variant="ghost" onClick={() => onDelete(r)}>
                          {tc('delete')}
                        </Button>
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
};

/** Links to the child's document folder and timetable. */
const LinksTab = ({ childId }: { childId: number }) => {
  const { t } = useTranslation('children');
  const canDocs = useCan()('documents.read');
  const [folderId, setFolderId] = useState<number | null>(null);
  useEffect(() => {
    if (!canDocs) return;
    let cancelled = false;
    api.get<{ id: number; person_id: number | null; system_key: string | null }[]>('/document-folders').then(
      (res) => {
        const f = res.data.find((x) => x.person_id === childId && x.system_key?.startsWith('child:'));
        if (!cancelled && f) setFolderId(f.id);
      },
      () => undefined,
    );
    return () => {
      cancelled = true;
    };
  }, [childId, canDocs]);
  return (
    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
      {canDocs && (
        <Link to={folderId ? `/documents/${folderId}` : '/documents'} className="block">
          <Card className="flex items-center gap-3 hover:border-violet-300">
            <FolderOpen className="text-violet-500" size={22} />
            <div>
              <p className="text-sm font-medium text-stone-800">{t('link_documents')}</p>
              <p className="text-xs text-stone-500">{t('link_documents_hint')}</p>
            </div>
          </Card>
        </Link>
      )}
      <Link to={`/timetable?child=${childId}`} className="block">
        <Card className="flex items-center gap-3 hover:border-violet-300">
          <CalendarDays className="text-violet-500" size={22} />
          <div>
            <p className="text-sm font-medium text-stone-800">{t('link_timetable')}</p>
            <p className="text-xs text-stone-500">{t('link_timetable_hint')}</p>
          </div>
        </Card>
      </Link>
    </div>
  );
};
