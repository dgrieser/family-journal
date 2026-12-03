import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import { BookUser, ChevronRight, Phone, Plus, Search, Upload } from 'lucide-react';
import { Alert, Badge, Button, EmptyState, Input, Modal, PageHeader, Select, Spinner, Tabs } from '../../../ui';
import { useAsync } from '../../../lib/useAsync';
import { useCan } from '../../../store';
import { extractError } from '../../../utils/apiError';
import { contactsApi } from '../api';
import type { ContactInput, ImportResult } from '../types';
import { CONTACT_KINDS, emptyContact } from '../types';
import { primaryPhone, telHref } from '../utils';
import { useDebounced } from '../useDebounced';
import { ContactForm } from '../components/ContactForm';
import { ImportPanel } from '../components/ImportPanel';

/** Contact book of the family. */
export const ContactsPage = () => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const navigate = useNavigate();
  const canWrite = can('contacts.write');
  const [search, setSearch] = useState('');
  const [kind, setKind] = useState('');
  const query = useDebounced(search, 250);
  const list = useAsync(() => contactsApi.list({ search: query, kind }), [query, kind]);
  const [creating, setCreating] = useState(false);
  const [contact, setContact] = useState<ContactInput>(emptyContact);
  const [importMode, setImportMode] = useState<'paste' | 'csv' | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [message, setMessage] = useState<string | null>(null);

  const create = async () => {
    setBusy(true);
    setError(null);
    try {
      const c = await contactsApi.create(contact);
      setCreating(false);
      setContact(emptyContact());
      navigate(`/contacts/${c.id}`);
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const imported = (r: ImportResult) => {
    setImportMode(null);
    setMessage(t('import_done_book', { created: r.created, reused: r.reused }));
    void list.reload();
  };

  const contacts = list.data ?? [];
  return (
    <div className="max-w-3xl">
      <PageHeader
        title={t('contacts_title')}
        icon={<BookUser size={20} />}
        subtitle={t('contacts_subtitle')}
        actions={
          canWrite ? (
            <>
              <Button variant="secondary" icon={<Upload size={15} />} onClick={() => setImportMode('paste')}>
                {t('import')}
              </Button>
              <Button icon={<Plus size={15} />} onClick={() => setCreating(true)}>
                {t('contact_new')}
              </Button>
            </>
          ) : undefined
        }
      />
      {message && (
        <Alert tone="success" onDismiss={() => setMessage(null)} className="mb-3">
          {message}
        </Alert>
      )}
      <div className="flex gap-2 mb-4">
        <div className="relative flex-1 min-w-0">
          <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2 text-stone-400" />
          <Input className="pl-9" type="search" value={search} onChange={(e) => setSearch(e.target.value)} placeholder={t('contacts_search')} />
        </div>
        <Select className="w-36 shrink-0" value={kind} onChange={(e) => setKind(e.target.value)} aria-label={t('contact_kind')}>
          <option value="">{t('kind_all')}</option>
          {CONTACT_KINDS.map((k) => (
            <option key={k} value={k}>
              {t(`kind_${k}`)}
            </option>
          ))}
        </Select>
      </div>
      {list.error && <Alert tone="error">{list.error}</Alert>}
      {list.loading && !list.data ? (
        <Spinner />
      ) : contacts.length === 0 ? (
        <EmptyState
          icon={<BookUser size={32} />}
          title={query || kind ? t('contacts_none_found') : t('contacts_book_empty')}
          action={
            canWrite && !query && !kind ? (
              <Button icon={<Plus size={15} />} onClick={() => setCreating(true)}>
                {t('contact_new')}
              </Button>
            ) : undefined
          }
        >
          {!query && !kind ? t('contacts_empty_hint') : undefined}
        </EmptyState>
      ) : (
        <ul className="space-y-2">
          {contacts.map((c) => {
            const phone = primaryPhone(c);
            return (
              <li key={c.id} className="rounded-lg border border-stone-200 bg-white flex items-stretch">
                <Link to={`/contacts/${c.id}`} className="flex-1 min-w-0 p-3 flex items-center gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="font-medium text-stone-900 break-words">{c.name}</div>
                    <div className="text-xs text-stone-500 break-words">{[t(`kind_${c.kind}`), c.specialty, c.city].filter(Boolean).join(' · ')}</div>
                    {c.campaigns.length > 0 && (
                      <div className="mt-1 flex flex-wrap gap-1">
                        {c.campaigns.map((k) => (
                          <Badge key={k.entry_id} tone="violet">
                            {k.title}
                          </Badge>
                        ))}
                      </div>
                    )}
                  </div>
                  <ChevronRight size={16} className="text-stone-300 shrink-0" />
                </Link>
                {phone && (
                  <a href={telHref(phone)} aria-label={`${t('call')} ${phone}`} className="flex items-center justify-center w-14 border-l border-stone-100 text-emerald-600 hover:bg-emerald-50 rounded-r-lg">
                    <Phone size={20} />
                  </a>
                )}
              </li>
            );
          })}
        </ul>
      )}

      <Modal
        open={creating}
        onClose={() => setCreating(false)}
        title={t('contact_new')}
        size="lg"
        footer={
          <>
            <Button variant="secondary" onClick={() => setCreating(false)}>
              {tc('cancel')}
            </Button>
            <Button loading={busy} disabled={!contact.name.trim()} onClick={create}>
              {tc('save')}
            </Button>
          </>
        }
      >
        {error && (
          <Alert tone="error" className="mb-3">
            {error}
          </Alert>
        )}
        {creating && <ContactForm value={contact} onChange={setContact} />}
      </Modal>

      <Modal open={importMode !== null} onClose={() => setImportMode(null)} title={t('import')} size="lg">
        {importMode && (
          <>
            <Tabs
              value={importMode}
              onChange={setImportMode}
              items={[
                { value: 'paste', label: t('add_paste') },
                { value: 'csv', label: t('add_csv') },
              ]}
            />
            <ImportPanel key={importMode} mode={importMode} onDone={imported} />
          </>
        )}
      </Modal>
    </div>
  );
};
