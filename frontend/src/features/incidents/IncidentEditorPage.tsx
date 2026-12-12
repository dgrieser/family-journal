import { useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { ArrowLeft, Download, Paperclip, Save, Sparkles, Trash2, Upload } from 'lucide-react';
import api from '../../api';
import { useCan, useFeatures } from '../../store';
import { Alert, Button, Card, Field, IconButton, Input, PageHeader, SectionTitle, Select, Spinner, Textarea } from '../../ui';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { useAsync } from '../../lib/useAsync';
import { downloadFile } from '../../lib/download';
import { formatBytes } from '../../lib/format';
import { cn } from '../../lib/cn';
import { extractError } from '../../utils/apiError';
import { CATEGORIES, type FactualResult, type Incident, type IncidentCategory } from './types';
import { useAllPersons } from './persons';
import { toLocalInput } from './time';
import { VoiceInput } from './VoiceInput';
import { PrivacyHint } from './IncidentsPage';

interface Form {
  occurred_at: string;
  location: string;
  person_ids: number[];
  category: IncidentCategory;
  original_text: string;
}

const emptyForm = (): Form => ({ occurred_at: toLocalInput(), location: '', person_ids: [], category: 'other', original_text: '' });

const toForm = (i: Incident): Form => ({
  occurred_at: toLocalInput(i.occurred_at),
  location: i.location ?? '',
  person_ids: i.person_ids,
  category: i.category,
  original_text: i.original_text,
});

export const IncidentEditorPage = () => {
  const { id } = useParams();
  const isNew = id === 'new';
  const data = useAsync(() => (isNew ? Promise.resolve(null) : api.get<Incident>(`/incidents/${id}`).then((r) => r.data)), [id]);
  if (data.loading && !data.data) return <Spinner />;
  if (!isNew && !data.data) return <Alert tone="error">{data.error}</Alert>;
  // Remount the editor when another entry is loaded so the form starts from its data.
  return <Editor key={data.data?.id ?? 'new'} incident={data.data} onChanged={data.setData} />;
};

const Editor = ({ incident, onChanged }: { incident: Incident | null; onChanged: (i: Incident) => void }) => {
  const { t } = useTranslation('incidents');
  const { t: tc } = useTranslation('common');
  const navigate = useNavigate();
  const can = useCan();
  const features = useFeatures((s) => s.features);
  const persons = useAllPersons();
  const [form, setForm] = useState<Form>(incident ? toForm(incident) : emptyForm());
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState<{ tone: 'success' | 'error'; text: string } | null>(null);
  const [factual, setFactual] = useState(incident?.factual_text ?? '');
  const [result, setResult] = useState<FactualResult | null>(null);
  const [factualizing, setFactualizing] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [uploading, setUploading] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const aiAvailable = !!features?.llm_enabled && can('ai.use');

  const set = (patch: Partial<Form>) => {
    setForm((f) => ({ ...f, ...patch }));
    setDirty(true);
  };
  const togglePerson = (pid: number) => set({ person_ids: form.person_ids.includes(pid) ? form.person_ids.filter((x) => x !== pid) : [...form.person_ids, pid] });

  const save = async (): Promise<Incident | null> => {
    if (!form.original_text.trim()) return null;
    setSaving(true);
    setMessage(null);
    try {
      const body = { ...form, factual_text: incident ? factual : undefined };
      const res = incident ? await api.put<Incident>(`/incidents/${incident.id}`, body) : await api.post<Incident>('/incidents', body);
      setDirty(false);
      if (!incident) {
        navigate(`/incidents/${res.data.id}`, { replace: true });
      } else {
        onChanged(res.data);
        setMessage({ tone: 'success', text: tc('saved') });
      }
      return res.data;
    } catch (err) {
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
      return null;
    } finally {
      setSaving(false);
    }
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    await save();
  };

  const factualize = async () => {
    if (!incident) return;
    if (dirty && !(await save())) return;
    setFactualizing(true);
    setMessage(null);
    try {
      const res = await api.post<{ incident: Incident; result: FactualResult }>(`/incidents/${incident.id}/factualize`);
      setResult(res.data.result);
      setFactual(res.data.incident.factual_text ?? '');
      onChanged(res.data.incident);
    } catch (err) {
      setMessage({ tone: 'error', text: extractError(err, t('factualize_error')) });
    } finally {
      setFactualizing(false);
    }
  };

  const upload = async (files: FileList | null) => {
    if (!incident || !files?.length) return;
    setUploading(true);
    setMessage(null);
    try {
      for (const file of Array.from(files)) {
        const fd = new FormData();
        fd.append('file', file);
        await api.post(`/incidents/${incident.id}/attachments`, fd);
      }
      const res = await api.get<Incident>(`/incidents/${incident.id}`);
      onChanged(res.data);
    } catch (err) {
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
    } finally {
      setUploading(false);
      if (fileInput.current) fileInput.current.value = '';
    }
  };

  const removeFile = async (fileId: number) => {
    if (!incident) return;
    try {
      await api.delete(`/incidents/${incident.id}/attachments/${fileId}`);
      const res = await api.get<Incident>(`/incidents/${incident.id}`);
      onChanged(res.data);
    } catch (err) {
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
    }
  };

  const remove = async () => {
    if (!incident) return;
    try {
      await api.delete(`/incidents/${incident.id}`);
      navigate('/incidents');
    } catch (err) {
      setConfirmDelete(false);
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
    }
  };

  const personList = persons.data ?? [];

  return (
    <div className="max-w-4xl">
      <Link to="/incidents" className="inline-flex items-center gap-1.5 text-sm text-stone-500 hover:text-stone-800 mb-3 min-h-10">
        <ArrowLeft size={16} /> {t('back')}
      </Link>
      <PageHeader
        title={incident ? t('edit_title') : t('new')}
        actions={
          incident && (
            <Button variant="secondary" icon={<Trash2 size={15} />} onClick={() => setConfirmDelete(true)} className="min-h-10">
              {tc('delete')}
            </Button>
          )
        }
      />
      <PrivacyHint />
      {message && (
        <Alert tone={message.tone} onDismiss={() => setMessage(null)} className="mb-4">
          {message.text}
        </Alert>
      )}

      <form onSubmit={submit} className="space-y-4">
        <Card>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('occurred_at')}>
              <Input type="datetime-local" value={form.occurred_at} onChange={(e) => set({ occurred_at: e.target.value })} required />
            </Field>
            <Field label={tc('category')}>
              <Select value={form.category} onChange={(e) => set({ category: e.target.value as IncidentCategory })}>
                {CATEGORIES.map((c) => (
                  <option key={c} value={c}>
                    {t(`cat_${c}`)}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('location')} className="sm:col-span-2">
              <Input value={form.location} onChange={(e) => set({ location: e.target.value })} maxLength={255} placeholder={t('location_placeholder')} />
            </Field>
            <div className="sm:col-span-2">
              <span className="block text-sm font-medium text-stone-700 mb-1.5">{t('persons')}</span>
              {personList.length === 0 ? (
                <p className="text-sm text-stone-500">{t('no_persons')}</p>
              ) : (
                <div className="flex flex-wrap gap-2">
                  {personList.map((p) => {
                    const active = form.person_ids.includes(p.id);
                    return (
                      <button
                        key={p.id}
                        type="button"
                        onClick={() => togglePerson(p.id)}
                        aria-pressed={active}
                        className={cn(
                          'min-h-10 px-3.5 rounded-full border text-sm transition-colors',
                          active ? 'bg-violet-600 border-violet-600 text-white' : 'bg-white border-stone-200 text-stone-700 hover:bg-stone-50',
                        )}
                      >
                        {p.name}
                        {p.is_child && <span className={cn('ml-1 text-xs', active ? 'text-violet-100' : 'text-stone-400')}>· {tc('child')}</span>}
                      </button>
                    );
                  })}
                </div>
              )}
            </div>
          </div>
        </Card>

        <Card>
          <div className="flex flex-wrap items-center justify-between gap-2 mb-2">
            <span className="text-sm font-medium text-stone-700">{t('text')}</span>
            <VoiceInput onText={(spoken) => set({ original_text: form.original_text ? `${form.original_text.trimEnd()} ${spoken}` : spoken })} />
          </div>
          <Textarea value={form.original_text} onChange={(e) => set({ original_text: e.target.value })} rows={8} maxLength={20000} required placeholder={t('text_placeholder')} />
          <p className="text-xs text-stone-500 mt-1.5">{t('text_hint')}</p>
        </Card>

        <div className="flex justify-end">
          <Button type="submit" icon={<Save size={15} />} loading={saving} disabled={!form.original_text.trim()} className="min-h-10">
            {tc('save')}
          </Button>
        </div>
      </form>

      {incident && (
        <>
          <Card className="mt-6">
            <SectionTitle
              actions={
                <Button icon={<Sparkles size={15} />} onClick={factualize} loading={factualizing} disabled={!aiAvailable} className="min-h-10">
                  {t('factualize')}
                </Button>
              }
            >
              {t('factual_title')}
            </SectionTitle>
            {!aiAvailable && <p className="text-sm text-stone-500 mb-3">{tc('ai_disabled_hint')}</p>}
            <p className="text-sm text-stone-600 mb-3">{t('factual_hint')}</p>
            <div className="grid gap-4 md:grid-cols-2">
              <div>
                <div className="text-xs font-semibold uppercase tracking-wide text-stone-500 mb-1.5">{t('original')}</div>
                <div className="rounded-md border border-stone-200 bg-stone-50 p-3 text-sm text-stone-700 whitespace-pre-wrap break-words min-h-[120px]">{incident.original_text}</div>
              </div>
              <div>
                <div className="text-xs font-semibold uppercase tracking-wide text-violet-700 mb-1.5">{t('factual')}</div>
                <Textarea
                  value={factual}
                  onChange={(e) => {
                    setFactual(e.target.value);
                    setDirty(true);
                  }}
                  rows={6}
                  maxLength={20000}
                  placeholder={t('factual_placeholder')}
                />
              </div>
            </div>
            {result && result.omitted_judgements.length > 0 && (
              <div className="mt-3 rounded-md border border-amber-200 bg-amber-50 p-3">
                <div className="text-xs font-semibold text-amber-800 mb-1">{t('omitted')}</div>
                <ul className="list-disc pl-5 text-sm text-amber-900 space-y-0.5">
                  {result.omitted_judgements.map((j) => (
                    <li key={j}>{j}</li>
                  ))}
                </ul>
              </div>
            )}
            <div className="flex justify-end mt-3">
              <Button variant="secondary" icon={<Save size={15} />} onClick={() => void save()} loading={saving} disabled={!dirty} className="min-h-10">
                {t('save_factual')}
              </Button>
            </div>
          </Card>

          <Card className="mt-4">
            <SectionTitle
              actions={
                <>
                  <input ref={fileInput} type="file" multiple className="hidden" onChange={(e) => void upload(e.target.files)} />
                  <Button variant="secondary" icon={<Upload size={15} />} onClick={() => fileInput.current?.click()} loading={uploading} className="min-h-10">
                    {tc('upload')}
                  </Button>
                </>
              }
            >
              {t('attachments')}
            </SectionTitle>
            {(incident.attachments ?? []).length === 0 ? (
              <p className="text-sm text-stone-500">{t('no_attachments')}</p>
            ) : (
              <ul className="divide-y divide-stone-100">
                {(incident.attachments ?? []).map((f) => (
                  <li key={f.id} className="flex items-center gap-2 py-2">
                    <Paperclip size={14} className="text-stone-400 flex-shrink-0" />
                    <span className="flex-1 min-w-0 truncate text-sm text-stone-800">{f.name}</span>
                    <span className="text-xs text-stone-400">{formatBytes(f.size)}</span>
                    <IconButton label={tc('download')} className="p-2.5" onClick={() => void downloadFile(`/incidents/${incident.id}/attachments/${f.id}`, undefined, f.name)}>
                      <Download size={16} />
                    </IconButton>
                    <IconButton label={tc('delete')} className="p-2.5" onClick={() => void removeFile(f.id)}>
                      <Trash2 size={16} />
                    </IconButton>
                  </li>
                ))}
              </ul>
            )}
          </Card>
        </>
      )}
      {!incident && <p className="text-sm text-stone-500 mt-4">{t('save_first_hint')}</p>}

      <ConfirmDialog open={confirmDelete} onConfirm={() => void remove()} onCancel={() => setConfirmDelete(false)} body={t('delete_body')} />
    </div>
  );
};
