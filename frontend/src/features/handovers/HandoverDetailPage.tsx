import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { ArrowLeft, ArrowRight, BookOpen, CalendarDays, Check, CheckCircle2, MapPin, Pencil, Plus, Save, Trash2, X } from 'lucide-react';
import api from '../../api';
import { Alert, Badge, Button, Card, IconButton, Input, Modal, PageHeader, SectionTitle, Spinner, Textarea } from '../../ui';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { useAsync } from '../../lib/useAsync';
import { formatDateTime } from '../../lib/format';
import { cn } from '../../lib/cn';
import { useCan } from '../../store';
import { extractError } from '../../utils/apiError';
import { HandoverFormModal } from './HandoverFormModal';
import { handoverBody, STATUS_FIELDS, type Direction, type Handover, type HandoverItem, type StatusField } from './types';

type Draft = Partial<Record<StatusField | 'notes', string>>;

const CHIPS: Record<StatusField, string[]> = {
  sleep: ['good', 'restless', 'little'],
  health: ['healthy', 'cold', 'fever'],
  medication: ['given', 'not_needed', 'pending'],
  homework: ['done', 'partly', 'open'],
  mood: ['happy', 'balanced', 'tired', 'sad'],
};

// Keyed by ID: moving to another handover (prev/next links) starts with a fresh
// draft instead of carrying unsaved notes into the other record.
export const HandoverDetailPage = () => {
  const { id = '' } = useParams();
  return <HandoverEditor key={id} id={id} />;
};

const HandoverEditor = ({ id }: { id: string }) => {
  const { t } = useTranslation('handovers');
  const { t: tc } = useTranslation('common');
  const navigate = useNavigate();
  const can = useCan();
  const canWrite = can('handovers.write');
  const data = useAsync(() => api.get<Handover>(`/handovers/${id}`).then((r) => r.data), [id]);
  const [draft, setDraft] = useState<Draft>({});
  const [newItem, setNewItem] = useState<Record<Direction, string>>({ take: '', return: '' });
  const [error, setError] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState(false);
  const [confirm, setConfirm] = useState<'done' | 'delete' | null>(null);

  if (data.loading && !data.data) return <Spinner />;
  if (!data.data) return <Alert tone="error">{data.error}</Alert>;
  const h = data.data;
  const done = h.status === 'done';
  const items = h.items ?? [];
  const dirty = Object.keys(draft).length > 0;
  const value = (f: StatusField | 'notes') => draft[f] ?? h[f] ?? '';
  const setField = (f: StatusField | 'notes', v: string) => setDraft((d) => ({ ...d, [f]: v }));

  const saveFields = async () => {
    const res = await api.put<Handover>(`/handovers/${h.id}`, handoverBody(h, draft));
    setDraft({});
    data.setData(res.data);
  };

  const save = async (e?: FormEvent) => {
    e?.preventDefault();
    setSaving(true);
    setError(null);
    try {
      await saveFields();
      setInfo(tc('saved'));
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setSaving(false);
    }
  };

  // Checklist changes go item by item, so members editing at the same time do not undo
  // each other. The response carries the current checklist of everyone.
  const changeItems = async (optimistic: HandoverItem[], request: () => Promise<{ data: Handover }>) => {
    data.setData({ ...h, items: optimistic });
    try {
      const res = await request();
      data.setData(res.data);
    } catch (err) {
      setError(extractError(err, tc('error')));
      void data.reload();
    }
  };

  const toggleItem = (it: HandoverItem) =>
    changeItems(
      items.map((x) => (x.id === it.id ? { ...x, checked: !x.checked } : x)),
      () => api.patch<Handover>(`/handovers/${h.id}/items/${it.id}`, { checked: !it.checked }),
    );

  const removeItem = (it: HandoverItem) =>
    changeItems(
      items.filter((x) => x.id !== it.id),
      () => api.delete<Handover>(`/handovers/${h.id}/items/${it.id}`),
    );

  const addItem = (dir: Direction) => (e: FormEvent) => {
    e.preventDefault();
    const text = newItem[dir].trim();
    if (!text) return;
    setNewItem((s) => ({ ...s, [dir]: '' }));
    void changeItems([...items, { id: -Date.now(), text, direction: dir, checked: false, sort_order: items.length + 1 }], () =>
      api.post<Handover>(`/handovers/${h.id}/items`, { text, direction: dir }),
    );
  };

  const complete = async () => {
    setConfirm(null);
    setSaving(true);
    setError(null);
    try {
      if (dirty) await saveFields();
      const res = await api.post<Handover>(`/handovers/${h.id}/done`);
      data.setData(res.data);
      setInfo(t('done_info'));
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setSaving(false);
    }
  };

  const remove = async () => {
    setConfirm(null);
    try {
      await api.delete(`/handovers/${h.id}`);
      navigate('/handovers');
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  const editable = canWrite && !done;

  const checklist = (dir: Direction) => {
    const list = items.filter((it) => it.direction === dir);
    return (
      <Card>
        <SectionTitle>
          {t(`dir_${dir}`)} {list.length > 0 && <span className="text-stone-400 font-normal normal-case">({list.filter((i) => i.checked).length}/{list.length})</span>}
        </SectionTitle>
        {list.length === 0 && !editable && <p className="text-sm text-stone-500">{t('no_items')}</p>}
        <ul className="divide-y divide-stone-100">
          {list.map((it) => (
            <li key={it.id} className="flex items-center gap-2 py-1">
              <button
                type="button"
                disabled={!editable || it.id < 0}
                aria-pressed={it.checked}
                aria-label={it.checked ? t('uncheck') : t('check')}
                onClick={() => toggleItem(it)}
                className={cn(
                  'flex-shrink-0 w-9 h-9 rounded-full border-2 flex items-center justify-center transition-colors disabled:cursor-default',
                  it.checked ? 'bg-emerald-500 border-emerald-500 text-white' : 'border-stone-300 text-transparent',
                )}
              >
                <Check size={18} />
              </button>
              <span className={cn('flex-1 min-w-0 text-sm break-words', it.checked ? 'line-through text-stone-400' : 'text-stone-800')}>{it.text}</span>
              {editable && it.id > 0 && (
                <IconButton label={tc('delete')} className="p-2" onClick={() => removeItem(it)}>
                  <X size={16} />
                </IconButton>
              )}
            </li>
          ))}
        </ul>
        {editable && (
          <form onSubmit={addItem(dir)} className="flex gap-2 mt-2">
            <Input value={newItem[dir]} onChange={(e) => setNewItem((s) => ({ ...s, [dir]: e.target.value }))} placeholder={t(`add_${dir}`)} maxLength={1000} aria-label={t(`add_${dir}`)} />
            <Button type="submit" variant="secondary" icon={<Plus size={15} />} disabled={!newItem[dir].trim()} aria-label={tc('add')} />
          </form>
        )}
      </Card>
    );
  };

  return (
    <div className="max-w-3xl space-y-4">
      <Link to="/handovers" className="inline-flex items-center gap-1 text-sm text-stone-500 hover:text-stone-800">
        <ArrowLeft size={15} /> {t('title')}
      </Link>
      <PageHeader
        title={`${t('handover')}${h.person_name ? ` · ${h.person_name}` : ''}`}
        subtitle={
          <span className="flex flex-col gap-1">
            <span className="inline-flex flex-wrap items-center gap-2">
              <span className="font-medium text-stone-700">{formatDateTime(h.scheduled_at)}</span>
              {done ? (
                <Badge tone="green">
                  <CheckCircle2 size={11} /> {t('status_done')}
                </Badge>
              ) : (
                <Badge tone="amber">{t('status_planned')}</Badge>
              )}
              {h.event_id != null && (
                <Badge tone="sky">
                  <CalendarDays size={11} /> {t('in_calendar')}
                </Badge>
              )}
            </span>
            {(h.from_name || h.to_name) && (
              <span className="inline-flex items-center gap-1.5">
                {h.from_name ?? '–'} <ArrowRight size={13} /> {h.to_name ?? '–'}
              </span>
            )}
            {h.location && (
              <span className="inline-flex items-center gap-1">
                <MapPin size={13} /> {h.location}
              </span>
            )}
          </span>
        }
        actions={
          canWrite && (
            <>
              {!done && (
                <Button variant="secondary" size="sm" icon={<Pencil size={14} />} onClick={() => setEditing(true)}>
                  {tc('edit')}
                </Button>
              )}
              <Button variant="ghost" size="sm" icon={<Trash2 size={14} />} onClick={() => setConfirm('delete')}>
                {tc('delete')}
              </Button>
            </>
          )
        }
      />
      {error && (
        <Alert tone="error" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      {info && (
        <Alert tone="success" onDismiss={() => setInfo(null)}>
          {info}
        </Alert>
      )}
      {done && h.post_id != null && (
        <Alert tone="info">
          <span className="inline-flex items-center gap-1.5">
            <BookOpen size={14} /> {t('journal_hint')}
          </span>
        </Alert>
      )}

      <form onSubmit={save}>
        <Card>
          <SectionTitle>{t('status_section')}</SectionTitle>
          <div className="space-y-4">
            {STATUS_FIELDS.map((f) => (
              <div key={f}>
                <div className="text-sm font-medium text-stone-700 mb-1.5">{t(`field_${f}`)}</div>
                {editable ? (
                  <>
                    <div className="flex flex-wrap gap-1.5 mb-2">
                      {CHIPS[f].map((chip) => {
                        const label = t(`chip_${f}_${chip}`);
                        const active = value(f) === label;
                        return (
                          <button
                            key={chip}
                            type="button"
                            onClick={() => setField(f, active ? '' : label)}
                            className={cn(
                              'px-3 py-2 rounded-full border text-sm transition-colors',
                              active ? 'bg-violet-600 border-violet-600 text-white' : 'bg-white border-stone-200 text-stone-700 hover:border-violet-300',
                            )}
                          >
                            {label}
                          </button>
                        );
                      })}
                    </div>
                    <Input value={value(f)} onChange={(e) => setField(f, e.target.value)} maxLength={1000} placeholder={t('field_placeholder')} aria-label={t(`field_${f}`)} />
                  </>
                ) : (
                  <p className="text-sm text-stone-800 whitespace-pre-wrap">{h[f] || '–'}</p>
                )}
              </div>
            ))}
            <div>
              <div className="text-sm font-medium text-stone-700 mb-1.5">{tc('notes')}</div>
              {canWrite ? (
                <Textarea value={value('notes')} onChange={(e) => setField('notes', e.target.value)} maxLength={10000} placeholder={done ? t('notes_after_done') : t('notes_placeholder')} />
              ) : (
                <p className="text-sm text-stone-800 whitespace-pre-wrap">{h.notes || '–'}</p>
              )}
            </div>
            {canWrite && (
              <Button type="submit" variant="secondary" icon={<Save size={15} />} loading={saving} disabled={!dirty}>
                {tc('save')}
              </Button>
            )}
          </div>
        </Card>
      </form>

      <div className="grid md:grid-cols-2 gap-4">
        {checklist('take')}
        {checklist('return')}
      </div>

      {editable && (
        <Button variant="success" size="lg" className="w-full" icon={<CheckCircle2 size={18} />} loading={saving} onClick={() => setConfirm('done')}>
          {t('complete')}
        </Button>
      )}
      {done && h.done_at && <p className="text-xs text-stone-500 text-center">{t('completed_at', { date: formatDateTime(h.done_at) })}</p>}

      {editing && (
        <HandoverFormModal
          handover={h}
          onClose={() => setEditing(false)}
          onSaved={(updated) => {
            setEditing(false);
            data.setData(updated);
          }}
        />
      )}
      <Modal
        open={confirm === 'done'}
        onClose={() => setConfirm(null)}
        title={t('complete_confirm')}
        size="sm"
        footer={
          <>
            <Button variant="secondary" onClick={() => setConfirm(null)}>
              {tc('cancel')}
            </Button>
            <Button variant="success" icon={<CheckCircle2 size={15} />} onClick={complete}>
              {t('complete')}
            </Button>
          </>
        }
      >
        <p className="text-sm text-stone-600">{h.open_items > 0 ? t('complete_open_items', { count: h.open_items }) : t('complete_body')}</p>
      </Modal>
      <ConfirmDialog open={confirm === 'delete'} title={t('delete')} onCancel={() => setConfirm(null)} onConfirm={remove} />
    </div>
  );
};
