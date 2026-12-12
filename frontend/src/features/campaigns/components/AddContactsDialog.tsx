import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BookUser, Check, Search, UserPlus } from 'lucide-react';
import { Alert, Button, Input, Modal, Spinner, Tabs } from '../../../ui';
import { cn } from '../../../lib/cn';
import { useAsync } from '../../../lib/useAsync';
import { useCan } from '../../../store';
import { extractError } from '../../../utils/apiError';
import { campaignsApi, contactsApi } from '../api';
import type { ContactInput, ImportResult } from '../types';
import { emptyContact } from '../types';
import { ContactForm } from './ContactForm';
import { ImportPanel } from './ImportPanel';
import { useDebounced } from '../useDebounced';

type Tab = 'book' | 'new' | 'csv' | 'paste';

/** Adds contacts to a campaign: from the contact book, as a new contact, by CSV or by a pasted list. */
export const AddContactsDialog = ({ open, onClose, campaignId, existingContactIds, onAdded }: { open: boolean; onClose: () => void; campaignId: number; existingContactIds: number[]; onAdded: (message: string) => void }) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const canCreate = can('contacts.write');
  const [tab, setTab] = useState<Tab>('book');
  const [search, setSearch] = useState('');
  const query = useDebounced(search, 250);
  const [selected, setSelected] = useState<number[]>([]);
  const [contact, setContact] = useState<ContactInput>(emptyContact);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const contacts = useAsync(() => (open ? contactsApi.list({ search: query }) : Promise.resolve([])), [open, query]);

  const close = () => {
    setSelected([]);
    setContact(emptyContact());
    setError(null);
    setSearch('');
    setTab('book');
    onClose();
  };

  const addSelected = async () => {
    setBusy(true);
    setError(null);
    try {
      const added = await campaignsApi.addEntries(campaignId, { contact_ids: selected });
      onAdded(t('added_count', { count: added.length }));
      close();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const addNew = async () => {
    setBusy(true);
    setError(null);
    try {
      await campaignsApi.addEntries(campaignId, { contact });
      onAdded(t('added_count', { count: 1 }));
      close();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const imported = (r: ImportResult) => {
    onAdded(t('import_done', { created: r.created, reused: r.reused, added: r.added }));
    close();
  };

  const existing = new Set(existingContactIds);
  const tabs: { value: Tab; label: string }[] = [{ value: 'book', label: t('add_from_book') }];
  if (canCreate) tabs.push({ value: 'new', label: t('add_new') }, { value: 'paste', label: t('add_paste') }, { value: 'csv', label: t('add_csv') });

  return (
    <Modal
      open={open}
      onClose={close}
      title={t('add_contacts')}
      size="lg"
      footer={
        tab === 'book' ? (
          <Button icon={<Check size={15} />} disabled={selected.length === 0} loading={busy} onClick={addSelected}>
            {t('add_selected', { count: selected.length })}
          </Button>
        ) : tab === 'new' ? (
          <Button icon={<UserPlus size={15} />} disabled={!contact.name.trim()} loading={busy} onClick={addNew}>
            {t('add_new_save')}
          </Button>
        ) : undefined
      }
    >
      <Tabs value={tab} onChange={setTab} items={tabs} />
      {error && (
        <Alert tone="error" className="mb-3">
          {error}
        </Alert>
      )}
      {tab === 'book' && (
        <div className="space-y-3">
          <div className="relative">
            <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2 text-stone-400" />
            <Input className="pl-9" value={search} onChange={(e) => setSearch(e.target.value)} placeholder={t('contacts_search')} autoFocus />
          </div>
          {contacts.loading && !contacts.data ? (
            <Spinner />
          ) : (contacts.data ?? []).length === 0 ? (
            <div className="text-center text-sm text-stone-500 py-8">
              <BookUser className="mx-auto mb-2 text-stone-300" size={28} />
              {query ? t('contacts_none_found') : t('contacts_book_empty')}
              {canCreate && (
                <div className="mt-3">
                  <Button variant="secondary" size="sm" icon={<UserPlus size={14} />} onClick={() => setTab('new')}>
                    {t('add_new')}
                  </Button>
                </div>
              )}
            </div>
          ) : (
            <ul className="divide-y divide-stone-100 border border-stone-200 rounded-md">
              {(contacts.data ?? []).map((c) => {
                const inCampaign = existing.has(c.id);
                const checked = selected.includes(c.id);
                return (
                  <li key={c.id}>
                    <button
                      type="button"
                      disabled={inCampaign}
                      onClick={() => setSelected(checked ? selected.filter((id) => id !== c.id) : [...selected, c.id])}
                      className={cn('w-full flex items-center gap-3 px-3 py-3 text-left min-h-[52px]', inCampaign ? 'opacity-50' : 'hover:bg-stone-50', checked && 'bg-violet-50')}
                    >
                      <span className={cn('h-5 w-5 rounded border flex items-center justify-center shrink-0', checked || inCampaign ? 'bg-violet-600 border-violet-600 text-white' : 'border-stone-300')}>
                        {(checked || inCampaign) && <Check size={13} />}
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="block text-sm font-medium text-stone-900 truncate">{c.name}</span>
                        <span className="block text-xs text-stone-500 truncate">{[c.specialty, c.city].filter(Boolean).join(' · ')}</span>
                      </span>
                      {inCampaign && <span className="text-xs text-stone-500 shrink-0">{t('already_in_campaign')}</span>}
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      )}
      {tab === 'new' && <ContactForm value={contact} onChange={setContact} />}
      {tab === 'csv' && <ImportPanel mode="csv" campaignId={campaignId} onDone={imported} />}
      {tab === 'paste' && <ImportPanel mode="paste" campaignId={campaignId} onDone={imported} />}
    </Modal>
  );
};
