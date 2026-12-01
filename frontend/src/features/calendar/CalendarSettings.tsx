import { useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Copy, Download, Link2, Lock, RefreshCw, Trash2, Upload } from 'lucide-react';
import { useCan } from '../../store';
import type { Person } from '../../types';
import { Alert, Badge, Button, Checkbox, EmptyState, Field, IconButton, Input, Modal, Select, Spinner, Tabs } from '../../ui';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { downloadFile } from '../../lib/download';
import { formatDateTime, todayISO } from '../../lib/format';
import { useAsync } from '../../lib/useAsync';
import { extractError } from '../../utils/apiError';
import { calendarApi } from './api';
import { CATEGORIES, PALETTE, categoryLabel } from './constants';
import { addDays } from './time';

type Tab = 'feeds' | 'external' | 'transfer';

const CopyField = ({ value }: { value: string }) => {
  const { t } = useTranslation('calendar');
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };
  return (
    <div className="flex gap-2">
      <Input readOnly value={value} onFocus={(e) => e.target.select()} className="font-mono text-xs" />
      <Button variant="secondary" icon={<Copy size={14} />} onClick={() => void copy()}>
        {copied ? t('copied') : t('copy')}
      </Button>
    </div>
  );
};

const FeedsTab = ({ persons }: { persons: Person[] }) => {
  const { t } = useTranslation('calendar');
  const { t: tc } = useTranslation('common');
  const feeds = useAsync(() => calendarApi.feeds(), []);
  const [name, setName] = useState('');
  const [personIds, setPersonIds] = useState<number[]>([]);
  const [categories, setCategories] = useState<string[]>([]);
  const [includePrivate, setIncludePrivate] = useState(false);
  const [url, setUrl] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [deleteId, setDeleteId] = useState<number | null>(null);

  const create = async (e: FormEvent) => {
    e.preventDefault();
    try {
      const res = await calendarApi.createFeed(name.trim() || t('feed_default_name'), { person_ids: personIds, categories, include_private: includePrivate });
      setUrl(res.url);
      setName('');
      setPersonIds([]);
      setCategories([]);
      setIncludePrivate(false);
      await feeds.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };
  const rotate = async (id: number) => {
    try {
      const res = await calendarApi.rotateFeed(id);
      setUrl(res.url);
      await feeds.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };
  const remove = async () => {
    if (deleteId === null) return;
    try {
      await calendarApi.deleteFeed(deleteId);
      await feeds.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setDeleteId(null);
    }
  };
  const personName = (id: number) => persons.find((p) => p.id === id)?.name ?? `#${id}`;

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-stone-600">{t('feeds_hint')}</p>
      {error && (
        <Alert tone="error" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      {url && (
        <Alert tone="success" onDismiss={() => setUrl(null)}>
          <p className="mb-2">{t('feed_url_once')}</p>
          <CopyField value={url} />
        </Alert>
      )}
      {feeds.loading && !feeds.data ? (
        <Spinner />
      ) : (feeds.data ?? []).length === 0 ? (
        <EmptyState icon={<Link2 size={28} />} title={t('feeds_empty')}>
          {t('feeds_empty_hint')}
        </EmptyState>
      ) : (
        <ul className="flex flex-col gap-2">
          {(feeds.data ?? []).map((f) => (
            <li key={f.id} className="flex items-start gap-2 rounded-md border border-stone-200 p-3">
              <div className="flex-1 min-w-0">
                <p className="text-sm font-medium text-stone-800">{f.name}</p>
                <p className="text-xs text-stone-500">
                  {[
                    f.filter.person_ids.length ? f.filter.person_ids.map(personName).join(', ') : t('filter_all_children'),
                    f.filter.categories.length ? f.filter.categories.map((c) => categoryLabel(t, c)).join(', ') : t('filter_all_categories'),
                    f.filter.include_private ? t('feed_with_private') : null,
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
                <p className="text-xs text-stone-400">{f.last_used_at ? t('feed_last_used', { date: formatDateTime(f.last_used_at) }) : t('feed_never_used')}</p>
              </div>
              <IconButton label={t('feed_rotate')} className="p-2" onClick={() => void rotate(f.id)}>
                <RefreshCw size={16} />
              </IconButton>
              <IconButton label={tc('delete')} className="p-2" onClick={() => setDeleteId(f.id)}>
                <Trash2 size={16} />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
      <form onSubmit={create} className="flex flex-col gap-3 rounded-md border border-stone-200 bg-stone-50 p-3">
        <h4 className="text-sm font-semibold text-stone-700">{t('feed_create')}</h4>
        <Field label={t('feed_name')}>
          <Input value={name} maxLength={120} placeholder={t('feed_default_name')} onChange={(e) => setName(e.target.value)} />
        </Field>
        {persons.length > 0 && (
          <div>
            <span className="block text-xs text-stone-500 mb-1.5">{t('feed_persons')}</span>
            <div className="flex flex-wrap gap-x-4 gap-y-2">
              {persons.map((p) => (
                <Checkbox key={p.id} label={p.name} checked={personIds.includes(p.id)} onChange={() => setPersonIds((l) => (l.includes(p.id) ? l.filter((x) => x !== p.id) : [...l, p.id]))} />
              ))}
            </div>
          </div>
        )}
        <div>
          <span className="block text-xs text-stone-500 mb-1.5">{t('feed_categories')}</span>
          <div className="flex flex-wrap gap-x-4 gap-y-2">
            {CATEGORIES.map((c) => (
              <Checkbox key={c} label={categoryLabel(t, c)} checked={categories.includes(c)} onChange={() => setCategories((l) => (l.includes(c) ? l.filter((x) => x !== c) : [...l, c]))} />
            ))}
          </div>
        </div>
        <Checkbox label={t('feed_include_private')} checked={includePrivate} onChange={(e) => setIncludePrivate(e.target.checked)} />
        <div>
          <Button type="submit" icon={<Link2 size={14} />}>
            {t('feed_create')}
          </Button>
        </div>
      </form>
      <ConfirmDialog open={deleteId !== null} onCancel={() => setDeleteId(null)} onConfirm={() => void remove()} body={t('feed_delete_body')} />
    </div>
  );
};

const ExternalTab = ({ onChanged }: { onChanged: () => void }) => {
  const { t } = useTranslation('calendar');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const list = useAsync(() => calendarApi.externals(), []);
  const [form, setForm] = useState({ name: '', url: '', color: PALETTE[5], visibility: 'family' as 'family' | 'private' });
  const [busy, setBusy] = useState(false);
  const [syncing, setSyncing] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [deleteId, setDeleteId] = useState<number | null>(null);
  const writable = can('calendar.write');

  const add = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const cal = await calendarApi.createExternal({ ...form, name: form.name.trim(), url: form.url.trim() });
      if (cal.last_error) setError(t('external_sync_failed', { error: cal.last_error }));
      setForm((f) => ({ ...f, name: '', url: '' }));
      await list.reload();
      onChanged();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };
  const sync = async (id: number) => {
    setSyncing(id);
    try {
      await calendarApi.syncExternal(id);
      await list.reload();
      onChanged();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setSyncing(null);
    }
  };
  const remove = async () => {
    if (deleteId === null) return;
    try {
      await calendarApi.deleteExternal(deleteId);
      await list.reload();
      onChanged();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setDeleteId(null);
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-stone-600">{t('external_hint')}</p>
      {error && (
        <Alert tone="error" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      {list.loading && !list.data ? (
        <Spinner />
      ) : (list.data ?? []).length === 0 ? (
        <EmptyState icon={<Download size={28} />} title={t('external_empty')}>
          {t('external_empty_hint')}
        </EmptyState>
      ) : (
        <ul className="flex flex-col gap-2">
          {(list.data ?? []).map((c) => (
            <li key={c.id} className="flex items-start gap-2 rounded-md border border-stone-200 p-3">
              <span className="mt-1 h-3 w-3 flex-shrink-0 rounded-full" style={{ background: c.color ?? '#78716c' }} />
              <div className="flex-1 min-w-0">
                <p className="text-sm font-medium text-stone-800 flex items-center gap-1.5">
                  {c.name}
                  {c.visibility === 'private' && <Lock size={12} className="text-stone-400" />}
                </p>
                {c.url && <p className="text-xs text-stone-500 truncate">{c.url}</p>}
                <p className="text-xs text-stone-400">
                  {c.owner_name} · {t('external_events', { count: c.event_count })} · {c.last_sync_at ? t('external_synced', { date: formatDateTime(c.last_sync_at) }) : t('external_never_synced')}
                </p>
                {c.last_error && (
                  <Badge tone="red" className="mt-1 whitespace-normal">
                    {c.last_error}
                  </Badge>
                )}
              </div>
              {writable && (
                <>
                  <IconButton label={t('external_sync')} className="p-2" disabled={syncing === c.id} onClick={() => void sync(c.id)}>
                    <RefreshCw size={16} className={syncing === c.id ? 'animate-spin' : undefined} />
                  </IconButton>
                  <IconButton label={tc('delete')} className="p-2" onClick={() => setDeleteId(c.id)}>
                    <Trash2 size={16} />
                  </IconButton>
                </>
              )}
            </li>
          ))}
        </ul>
      )}
      {writable && (
        <form onSubmit={add} className="flex flex-col gap-3 rounded-md border border-stone-200 bg-stone-50 p-3">
          <h4 className="text-sm font-semibold text-stone-700">{t('external_add')}</h4>
          <Field label={t('external_name')}>
            <Input required value={form.name} maxLength={120} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder={t('external_name_placeholder')} />
          </Field>
          <Field label={t('external_url')} hint={t('external_url_hint')}>
            <Input required type="url" inputMode="url" value={form.url} onChange={(e) => setForm({ ...form, url: e.target.value })} placeholder="https://…/calendar.ics" />
          </Field>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <span className="block text-sm font-medium text-stone-700 mb-1.5">{t('color')}</span>
              <div className="flex flex-wrap gap-2">
                {PALETTE.map((c) => (
                  <button
                    key={c}
                    type="button"
                    aria-label={c}
                    aria-pressed={form.color === c}
                    onClick={() => setForm({ ...form, color: c })}
                    className={`h-8 w-8 rounded-full border-2 ${form.color === c ? 'border-stone-800' : 'border-transparent'}`}
                    style={{ background: c }}
                  />
                ))}
              </div>
            </div>
            <Field label={t('visibility')}>
              <Select value={form.visibility} onChange={(e) => setForm({ ...form, visibility: e.target.value as 'family' | 'private' })}>
                <option value="family">{t('visibility_family')}</option>
                <option value="private">{t('visibility_private')}</option>
              </Select>
            </Field>
          </div>
          <div>
            <Button type="submit" loading={busy} icon={<Download size={14} />}>
              {t('external_add')}
            </Button>
          </div>
        </form>
      )}
      <ConfirmDialog open={deleteId !== null} onCancel={() => setDeleteId(null)} onConfirm={() => void remove()} body={t('external_delete_body')} />
    </div>
  );
};

const TransferTab = ({ onChanged }: { onChanged: () => void }) => {
  const { t } = useTranslation('calendar');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const fileInput = useRef<HTMLInputElement>(null);
  const [from, setFrom] = useState(todayISO());
  const [to, setTo] = useState(addDays(todayISO(), 365));
  const [message, setMessage] = useState<{ tone: 'success' | 'error'; text: string } | null>(null);
  const [busy, setBusy] = useState<'import' | 'export' | null>(null);

  const importFile = async (files: FileList | null) => {
    const file = files?.[0];
    if (!file) return;
    setBusy('import');
    try {
      const res = await calendarApi.importFile(file);
      setMessage({ tone: 'success', text: t('import_done', { count: res.imported, skipped: res.skipped }) });
      onChanged();
    } catch (err) {
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
    } finally {
      setBusy(null);
    }
  };
  const exportRange = async () => {
    // The end date is inclusive: a single day (to === from) is a valid range.
    if (!from || !to || to < from) {
      setMessage({ tone: 'error', text: t('error_range') });
      return;
    }
    setBusy('export');
    try {
      await downloadFile('/events/export.ics', { from, to: addDays(to, 1) }, 'calendar.ics');
    } catch (err) {
      setMessage({ tone: 'error', text: extractError(err, tc('error')) });
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="flex flex-col gap-5">
      {message && (
        <Alert tone={message.tone} onDismiss={() => setMessage(null)}>
          {message.text}
        </Alert>
      )}
      {can('calendar.write') && (
        <section>
          <h4 className="text-sm font-semibold text-stone-700 mb-1">{t('import_title')}</h4>
          <p className="text-sm text-stone-600 mb-3">{t('import_hint')}</p>
          <input ref={fileInput} type="file" accept=".ics,text/calendar" className="hidden" onChange={(e) => void importFile(e.target.files).then(() => (e.target.value = ''))} />
          <Button variant="secondary" icon={<Upload size={14} />} loading={busy === 'import'} onClick={() => fileInput.current?.click()}>
            {t('import_choose')}
          </Button>
        </section>
      )}
      <section>
        <h4 className="text-sm font-semibold text-stone-700 mb-1">{t('export_title')}</h4>
        <p className="text-sm text-stone-600 mb-3">{t('export_hint')}</p>
        <div className="grid grid-cols-2 gap-3 mb-3">
          <Field label={tc('from')}>
            <Input type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
          </Field>
          <Field label={tc('to')}>
            <Input type="date" value={to} min={from} onChange={(e) => setTo(e.target.value)} />
          </Field>
        </div>
        <Button variant="secondary" icon={<Download size={14} />} loading={busy === 'export'} onClick={() => void exportRange()}>
          {t('export_button')}
        </Button>
      </section>
    </div>
  );
};

/** Subscription feeds, external calendars, .ics import and export. */
export const CalendarSettings = ({ open, onClose, persons, onChanged }: { open: boolean; onClose: () => void; persons: Person[]; onChanged: () => void }) => {
  const { t } = useTranslation('calendar');
  const [tab, setTab] = useState<Tab>('feeds');
  return (
    <Modal open={open} onClose={onClose} size="lg" title={t('settings_title')}>
      <Tabs
        value={tab}
        onChange={setTab}
        items={[
          { value: 'feeds', label: t('tab_feeds') },
          { value: 'external', label: t('tab_external') },
          { value: 'transfer', label: t('tab_transfer') },
        ]}
      />
      {tab === 'feeds' && <FeedsTab persons={persons} />}
      {tab === 'external' && <ExternalTab onChanged={onChanged} />}
      {tab === 'transfer' && <TransferTab onChanged={onChanged} />}
    </Modal>
  );
};
