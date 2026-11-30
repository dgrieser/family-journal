import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FolderInput } from 'lucide-react';
import api from '../api';
import { Alert, Button, Field, Input, Modal, Select } from '../ui';
import { useAsync } from '../lib/useAsync';
import { extractError } from '../utils/apiError';

interface Folder {
  id: number;
  parent_id: number | null;
  name: string;
}

/** Copies a journal attachment into the document vault. */
export const SaveToVaultDialog = ({ attachment, onClose }: { attachment: { id: number; file_name: string } | null; onClose: () => void }) => {
  const { t } = useTranslation();
  const { t: tc } = useTranslation('common');
  const open = attachment != null;
  const folders = useAsync(() => (open ? api.get<Folder[]>('/document-folders').then((r) => r.data) : Promise.resolve([])), [open]);
  const [folderId, setFolderId] = useState<number | ''>('');
  const [title, setTitle] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);
  const [busy, setBusy] = useState(false);

  const close = () => {
    setFolderId('');
    setTitle('');
    setError(null);
    setDone(false);
    onClose();
  };

  const save = async () => {
    if (!attachment || !folderId) return;
    setBusy(true);
    setError(null);
    try {
      await api.post('/documents/from-attachment', { attachment_id: attachment.id, folder_id: folderId, title: title || undefined });
      setDone(true);
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const list = folders.data ?? [];
  const path = (f: Folder): string => {
    const parent = list.find((p) => p.id === f.parent_id);
    return parent ? `${path(parent)} / ${f.name}` : f.name;
  };

  return (
    <Modal
      open={open}
      onClose={close}
      title={t('save_to_vault')}
      footer={
        done ? (
          <Button onClick={close}>{tc('close')}</Button>
        ) : (
          <>
            <Button variant="secondary" onClick={close}>
              {tc('cancel')}
            </Button>
            <Button icon={<FolderInput size={15} />} disabled={!folderId} loading={busy} onClick={save}>
              {tc('save')}
            </Button>
          </>
        )
      }
    >
      {done ? (
        <Alert tone="success">{t('saved_to_vault')}</Alert>
      ) : (
        <div className="space-y-3">
          {error && <Alert tone="error">{error}</Alert>}
          <Field label={t('folder')}>
            <Select value={folderId} onChange={(e) => setFolderId(e.target.value ? Number(e.target.value) : '')}>
              <option value="">–</option>
              {list
                .map((f) => ({ f, label: path(f) }))
                .sort((a, b) => a.label.localeCompare(b.label))
                .map(({ f, label }) => (
                  <option key={f.id} value={f.id}>
                    {label}
                  </option>
                ))}
            </Select>
          </Field>
          <Field label={tc('title')}>
            <Input value={title} placeholder={attachment?.file_name} onChange={(e) => setTitle(e.target.value)} />
          </Field>
        </div>
      )}
    </Modal>
  );
};
