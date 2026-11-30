import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { CalendarCheck, ClipboardCheck, Pencil, Save, Trash2 } from 'lucide-react';
import { Alert, Button, Field, Input, Modal, SectionTitle, Select, Spinner, Textarea } from '../../../ui';
import { ConfirmDialog } from '../../../components/ConfirmDialog';
import { useAsync } from '../../../lib/useAsync';
import { useAuthStore, useCan } from '../../../store';
import { extractError } from '../../../utils/apiError';
import { campaignsApi } from '../api';
import type { Attempt, Entry, EntryStatus } from '../types';
import { ENTRY_STATUSES } from '../types';
import { isoToLocalInput, localInputToIso } from '../utils';
import { AttemptList } from './AttemptList';
import { ContactDetails } from './ContactDetails';
import { AttemptEditDialog } from './Dialogs';

/** Details of one campaign entry: contact, status and next action, protocol of the entry. */
export const EntryDialog = ({
  entry,
  onClose,
  onChanged,
  onRecord,
  onAppointment,
}: {
  entry: Entry;
  onClose: () => void;
  onChanged: () => void;
  onRecord: (e: Entry) => void;
  onAppointment: (e: Entry) => void;
}) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const canWrite = can('campaigns.write');
  const userId = useAuthStore((s) => s.user?.id);
  const memberRole = useAuthStore((s) => s.user?.member_role);
  const attempts = useAsync(() => campaignsApi.entryAttempts(entry.id), [entry.id]);
  const [form, setForm] = useState({
    status: entry.status,
    priority: entry.priority,
    next: isoToLocalInput(entry.next_action_at),
    note: entry.note,
    waitPos: entry.waitlist_position != null ? String(entry.waitlist_position) : '',
    waitEstimate: entry.waitlist_estimate,
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [editAttempt, setEditAttempt] = useState<Attempt | null>(null);
  const [deleteAttempt, setDeleteAttempt] = useState<Attempt | null>(null);
  const set = (patch: Partial<typeof form>) => setForm({ ...form, ...patch });
  const canChange = (a: Attempt) => canWrite && (memberRole === 'owner' || memberRole === 'parent' || a.created_by_user_id === userId);

  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      await campaignsApi.updateEntry(entry.id, {
        status: form.status,
        priority: form.priority,
        note: form.note,
        next_action_at: form.next ? localInputToIso(form.next) : null,
        waitlist_position: form.waitPos ? Number(form.waitPos) : null,
        waitlist_estimate: form.waitEstimate,
      });
      onChanged();
      onClose();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    setConfirmRemove(false);
    try {
      await campaignsApi.removeEntry(entry.id);
      onChanged();
      onClose();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  const removeAttempt = async () => {
    if (!deleteAttempt) return;
    const id = deleteAttempt.id;
    setDeleteAttempt(null);
    try {
      await campaignsApi.removeAttempt(id);
      await attempts.reload();
      onChanged();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  const c = entry.contact;
  return (
    <>
      <Modal
        open
        onClose={onClose}
        size="lg"
        title={
          <span className="block min-w-0">
            <span className="block truncate">{c.name}</span>
            {(c.specialty || c.city) && <span className="block text-xs font-normal text-stone-500 truncate">{[c.specialty, c.city].filter(Boolean).join(' · ')}</span>}
          </span>
        }
        footer={
          canWrite ? (
            <>
              <Button variant="ghost" className="mr-auto text-red-600" icon={<Trash2 size={15} />} onClick={() => setConfirmRemove(true)}>
                {t('entry_remove')}
              </Button>
              <Button icon={<Save size={15} />} loading={busy} onClick={save}>
                {tc('save')}
              </Button>
            </>
          ) : undefined
        }
      >
        <div className="space-y-5">
          {error && <Alert tone="error">{error}</Alert>}
          {canWrite && (
            <div className="grid grid-cols-2 gap-2">
              <Button size="lg" icon={<ClipboardCheck size={17} />} onClick={() => onRecord(entry)}>
                {t('record_result_short')}
              </Button>
              <Button size="lg" variant="success" icon={<CalendarCheck size={17} />} onClick={() => onAppointment(entry)}>
                {t('appointment_add')}
              </Button>
            </div>
          )}
          <ContactDetails contact={c} />
          <Link to={`/contacts/${c.id}`} className="inline-flex items-center gap-1.5 text-sm text-violet-700">
            <Pencil size={14} /> {t('contact_open')}
          </Link>

          <div>
            <SectionTitle>{t('entry_settings')}</SectionTitle>
            <fieldset disabled={!canWrite} className="grid grid-cols-2 gap-3">
              <Field label={tc('status')}>
                <Select value={form.status} onChange={(e) => set({ status: e.target.value as EntryStatus })}>
                  {ENTRY_STATUSES.map((s) => (
                    <option key={s} value={s}>
                      {t(`status_${s}`)}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={tc('priority')}>
                <Select value={form.priority} onChange={(e) => set({ priority: Number(e.target.value) })}>
                  {[1, 2, 3].map((p) => (
                    <option key={p} value={p}>
                      {t(`priority_${p}`)}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('next_action')} className="col-span-2">
                <Input type="datetime-local" value={form.next} onChange={(e) => set({ next: e.target.value })} />
              </Field>
              {form.status === 'waitlist' && (
                <>
                  <Field label={t('waitlist_position')}>
                    <Input type="number" min={1} inputMode="numeric" value={form.waitPos} onChange={(e) => set({ waitPos: e.target.value })} />
                  </Field>
                  <Field label={t('waitlist_estimate')}>
                    <Input value={form.waitEstimate} onChange={(e) => set({ waitEstimate: e.target.value })} placeholder={t('waitlist_estimate_placeholder')} />
                  </Field>
                </>
              )}
              <Field label={tc('note')} className="col-span-2">
                <Textarea value={form.note} rows={2} onChange={(e) => set({ note: e.target.value })} placeholder={t('entry_note_placeholder')} />
              </Field>
            </fieldset>
          </div>

          <div>
            <SectionTitle>{t('tab_log')}</SectionTitle>
            {attempts.loading && !attempts.data ? (
              <Spinner />
            ) : (attempts.data ?? []).length === 0 ? (
              <p className="text-sm text-stone-500">{t('log_empty_entry')}</p>
            ) : (
              <AttemptList attempts={attempts.data ?? []} showContact={false} canChange={canChange} onEdit={setEditAttempt} onDelete={setDeleteAttempt} />
            )}
          </div>
        </div>
      </Modal>
      {editAttempt && (
        <AttemptEditDialog
          attempt={editAttempt}
          onClose={() => setEditAttempt(null)}
          onSaved={() => {
            setEditAttempt(null);
            void attempts.reload();
            onChanged();
          }}
        />
      )}
      <ConfirmDialog open={!!deleteAttempt} onCancel={() => setDeleteAttempt(null)} onConfirm={removeAttempt} title={t('attempt_delete_confirm')} body={t('attempt_delete_body')} />
      <ConfirmDialog open={confirmRemove} onCancel={() => setConfirmRemove(false)} onConfirm={remove} title={t('entry_remove_confirm')} body={t('entry_remove_body')} />
    </>
  );
};
