import { useState } from 'react';
import axios from 'axios';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { ArrowLeft, ChevronRight, Pencil, Trash2 } from 'lucide-react';
import { Alert, Button, Card, IconButton, Modal, SectionTitle, Spinner } from '../../../ui';
import { ConfirmDialog } from '../../../components/ConfirmDialog';
import { useAsync } from '../../../lib/useAsync';
import { useCan } from '../../../store';
import { extractError } from '../../../utils/apiError';
import { contactsApi } from '../api';
import type { Contact, ContactInput } from '../types';
import { CampaignStatusBadge, EntryStatusBadge } from '../components/Badges';
import { ContactDetails } from '../components/ContactDetails';
import { ContactForm } from '../components/ContactForm';

const toInput = (c: Contact): ContactInput => ({
  kind: c.kind,
  name: c.name,
  organization: c.organization,
  specialty: c.specialty,
  website: c.website,
  street: c.street,
  postal_code: c.postal_code,
  city: c.city,
  country: c.country,
  notes: c.notes,
  phones: c.phones,
  emails: c.emails,
  hours: c.hours,
});

export const ContactDetailPage = () => {
  const { id: idParam } = useParams();
  const id = Number(idParam);
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const navigate = useNavigate();
  const can = useCan();
  const canWrite = can('contacts.write');
  const contact = useAsync(() => contactsApi.get(id), [id]);
  const [form, setForm] = useState<ContactInput | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);

  const save = async () => {
    if (!form) return;
    setBusy(true);
    setError(null);
    try {
      contact.setData(await contactsApi.update(id, form));
      setForm(null);
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    setConfirmDelete(false);
    try {
      await contactsApi.remove(id);
      navigate('/contacts');
    } catch (err) {
      setError(axios.isAxiosError(err) && err.response?.status === 409 ? t('contact_in_use') : extractError(err, tc('error')));
    }
  };

  if (contact.loading && !contact.data) return <Spinner />;
  const c = contact.data;
  if (!c) return <Alert tone="error">{contact.error ?? tc('error')}</Alert>;

  return (
    <div className="max-w-2xl space-y-4">
      <div>
        <Link to="/contacts" className="inline-flex items-center gap-1 text-sm text-stone-500 hover:text-stone-800 mb-2">
          <ArrowLeft size={14} /> {t('contacts_title')}
        </Link>
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <h1 className="text-xl font-semibold text-stone-900 break-words">{c.name}</h1>
            <p className="text-sm text-stone-500">{[t(`kind_${c.kind}`), c.specialty, c.organization].filter(Boolean).join(' · ')}</p>
          </div>
          {canWrite && (
            <div className="flex shrink-0">
              <IconButton label={tc('edit')} className="p-2" onClick={() => setForm(toInput(c))}>
                <Pencil size={17} />
              </IconButton>
              <IconButton label={tc('delete')} className="p-2" onClick={() => setConfirmDelete(true)}>
                <Trash2 size={17} />
              </IconButton>
            </div>
          )}
        </div>
      </div>
      {error && !form && (
        <Alert tone="error" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      <Card padded={false} className="p-2">
        {c.phones.length + c.emails.length === 0 && !c.website && !c.street && !c.city && c.hours.length === 0 ? (
          <p className="text-sm text-stone-500 p-2">{t('contact_no_details')}</p>
        ) : (
          <ContactDetails contact={c} />
        )}
      </Card>
      {c.notes && (
        <Card>
          <SectionTitle>{t('contact_notes')}</SectionTitle>
          <p className="text-sm text-stone-700 whitespace-pre-line">{c.notes}</p>
        </Card>
      )}
      <Card>
        <SectionTitle>{t('used_in_campaigns')}</SectionTitle>
        {c.campaigns.length === 0 ? (
          <p className="text-sm text-stone-500">{t('used_in_none')}</p>
        ) : (
          <ul className="divide-y divide-stone-100 -my-2">
            {c.campaigns.map((k) => (
              <li key={k.entry_id}>
                <Link to={`/campaigns/${k.id}`} className="flex items-center gap-2 py-3 min-h-[44px]">
                  <span className="flex-1 min-w-0 text-sm font-medium text-stone-800 break-words">{k.title}</span>
                  <CampaignStatusBadge status={k.status} />
                  <EntryStatusBadge status={k.entry_status} />
                  <ChevronRight size={15} className="text-stone-300" />
                </Link>
              </li>
            ))}
          </ul>
        )}
      </Card>

      <Modal
        open={!!form}
        onClose={() => setForm(null)}
        title={t('contact_edit')}
        size="lg"
        footer={
          <>
            <Button variant="secondary" onClick={() => setForm(null)}>
              {tc('cancel')}
            </Button>
            <Button loading={busy} disabled={!form?.name.trim()} onClick={save}>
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
        {form && <ContactForm value={form} onChange={setForm} />}
      </Modal>
      <ConfirmDialog open={confirmDelete} onCancel={() => setConfirmDelete(false)} onConfirm={remove} body={c.campaigns.length ? t('contact_delete_in_use') : undefined} />
    </div>
  );
};
