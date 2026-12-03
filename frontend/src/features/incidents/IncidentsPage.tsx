import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import { FileDown, Lock, MapPin, Paperclip, Plus, ShieldAlert, Sparkles } from 'lucide-react';
import api from '../../api';
import { Alert, Badge, Button, Card, EmptyState, Field, Input, PageHeader, Select, Spinner } from '../../ui';
import { useAsync } from '../../lib/useAsync';
import { formatDateTime } from '../../lib/format';
import { CATEGORIES, type Incident, type IncidentCategory } from './types';
import { useAllPersons } from './persons';
import { ExportDialog } from './ExportDialog';

export const PrivacyHint = () => {
  const { t } = useTranslation('incidents');
  return (
    <div className="flex items-start gap-2.5 rounded-lg border border-violet-200 bg-violet-50 px-3.5 py-3 text-sm text-violet-900 mb-4" role="note">
      <Lock size={17} className="mt-0.5 flex-shrink-0" />
      <div>
        <div className="font-semibold">{t('privacy_title')}</div>
        <div className="text-violet-800">{t('privacy_body')}</div>
      </div>
    </div>
  );
};

export const IncidentsPage = () => {
  const { t } = useTranslation('incidents');
  const { t: tc } = useTranslation('common');
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [personId, setPersonId] = useState('');
  const [category, setCategory] = useState<IncidentCategory | ''>('');
  const [exporting, setExporting] = useState(false);
  const navigate = useNavigate();
  const persons = useAllPersons();
  const data = useAsync(
    () =>
      api
        .get<Incident[]>('/incidents', { params: { from: from || undefined, to: to || undefined, person_id: personId || undefined, category: category || undefined } })
        .then((r) => r.data),
    [from, to, personId, category],
  );
  // Newest first on screen; the export stays chronological.
  const items = [...(data.data ?? [])].reverse();
  const filtered = !!(from || to || personId || category);

  return (
    <div className="max-w-3xl">
      <PageHeader
        title={t('title')}
        icon={<ShieldAlert size={20} />}
        subtitle={t('subtitle')}
        actions={
          <>
            <Button variant="secondary" icon={<FileDown size={16} />} onClick={() => setExporting(true)} disabled={items.length === 0} className="min-h-10">
              {tc('export')}
            </Button>
            <Button icon={<Plus size={16} />} onClick={() => navigate('/incidents/new')} className="min-h-10">
              {t('new')}
            </Button>
          </>
        }
      />
      <PrivacyHint />

      <Card className="mb-4">
        <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
          <Field label={tc('from')}>
            <Input type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
          </Field>
          <Field label={tc('to')}>
            <Input type="date" value={to} onChange={(e) => setTo(e.target.value)} />
          </Field>
          <Field label={tc('person')}>
            <Select value={personId} onChange={(e) => setPersonId(e.target.value)}>
              <option value="">{tc('all')}</option>
              {(persons.data ?? []).map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={tc('category')}>
            <Select value={category} onChange={(e) => setCategory(e.target.value as IncidentCategory | '')}>
              <option value="">{tc('all')}</option>
              {CATEGORIES.map((c) => (
                <option key={c} value={c}>
                  {t(`cat_${c}`)}
                </option>
              ))}
            </Select>
          </Field>
        </div>
      </Card>

      {data.error && <Alert tone="error">{data.error}</Alert>}
      {data.loading && !data.data ? (
        <Spinner />
      ) : items.length === 0 ? (
        <EmptyState
          icon={<ShieldAlert size={32} />}
          title={filtered ? t('empty_filtered') : t('empty')}
          action={
            !filtered && (
              <Button icon={<Plus size={16} />} onClick={() => navigate('/incidents/new')}>
                {t('new')}
              </Button>
            )
          }
        >
          {filtered ? t('empty_filtered_hint') : t('empty_hint')}
        </EmptyState>
      ) : (
        <ul className="space-y-2">
          {items.map((i) => (
            <li key={i.id}>
              <Link to={`/incidents/${i.id}`} className="block rounded-lg focus:outline-none focus-visible:ring-2 focus-visible:ring-violet-500">
                <Card className="hover:border-violet-300 transition-colors">
                  <div className="flex flex-wrap items-center gap-2 mb-1.5">
                    <span className="text-sm font-semibold text-stone-900">{formatDateTime(i.occurred_at)}</span>
                    <Badge>{t(`cat_${i.category}`)}</Badge>
                    {i.factual_text && (
                      <Badge tone="violet">
                        <Sparkles size={11} /> {t('factual_badge')}
                      </Badge>
                    )}
                    {i.attachment_count > 0 && (
                      <span className="text-xs text-stone-500 inline-flex items-center gap-1">
                        <Paperclip size={12} /> {i.attachment_count}
                      </span>
                    )}
                  </div>
                  <p className="text-sm text-stone-700 line-clamp-3 whitespace-pre-wrap break-words">{i.factual_text || i.original_text}</p>
                  {(i.location || i.persons.length > 0) && (
                    <div className="flex flex-wrap items-center gap-1.5 mt-2 text-xs text-stone-500">
                      {i.location && (
                        <span className="inline-flex items-center gap-1">
                          <MapPin size={12} /> {i.location}
                        </span>
                      )}
                      {i.persons.map((p) => (
                        <Badge key={p.id} tone={p.is_child ? 'sky' : 'stone'}>
                          {p.name}
                        </Badge>
                      ))}
                    </div>
                  )}
                </Card>
              </Link>
            </li>
          ))}
        </ul>
      )}
      {exporting && <ExportDialog incidents={data.data ?? []} onClose={() => setExporting(false)} />}
    </div>
  );
};
