import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Download } from 'lucide-react';
import { Alert, Button, Checkbox, Field, Input, Modal, Select, Textarea } from '../../../ui';
import { extractError } from '../../../utils/apiError';
import { formatBytes } from '../../../lib/format';
import { downloadFile } from '../../../lib/download';
import { useCan } from '../../../store';
import { documentsApi, isPreviewable } from '../api';
import { CATEGORIES, type Category, type DocumentItem, type DocumentMeta, type Folder } from '../types';
import { FolderSelect } from './FolderTree';

const splitTags = (v: string) =>
  v
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);

/** Shared metadata fields (title, category, date, tags, notes, folder). */
const MetaFields = ({ meta, setMeta, folders, showTitle = true }: { meta: DocumentMeta & { tagText: string }; setMeta: (m: DocumentMeta & { tagText: string }) => void; folders: Folder[]; showTitle?: boolean }) => {
  const { t } = useTranslation('documents');
  const { t: tc } = useTranslation('common');
  return (
    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
      {showTitle && (
        <Field label={`${tc('title')} *`} className="sm:col-span-2">
          <Input required value={meta.title} onChange={(e) => setMeta({ ...meta, title: e.target.value })} />
        </Field>
      )}
      <Field label={t('folder')}>
        <FolderSelect folders={folders} value={meta.folder_id || null} onChange={(id) => setMeta({ ...meta, folder_id: id ?? 0 })} />
      </Field>
      <Field label={tc('category')}>
        <Select value={meta.category} onChange={(e) => setMeta({ ...meta, category: e.target.value as Category })}>
          {CATEGORIES.map((c) => (
            <option key={c} value={c}>
              {t(`category.${c}`)}
            </option>
          ))}
        </Select>
      </Field>
      <Field label={t('document_date')}>
        <Input type="date" value={meta.document_date ?? ''} onChange={(e) => setMeta({ ...meta, document_date: e.target.value || null })} />
      </Field>
      <Field label={t('tags')} hint={t('tags_hint')}>
        <Input value={meta.tagText} onChange={(e) => setMeta({ ...meta, tagText: e.target.value })} />
      </Field>
      <Field label={tc('notes')} className="sm:col-span-2">
        <Textarea value={meta.notes ?? ''} onChange={(e) => setMeta({ ...meta, notes: e.target.value || null })} />
      </Field>
    </div>
  );
};

const emptyMeta = (folderId: number, title = ''): DocumentMeta & { tagText: string } => ({ folder_id: folderId, title, category: 'other', document_date: null, tags: [], notes: null, tagText: '' });

const stripExt = (name: string) => name.replace(/\.[^.]+$/, '');

/** Upload one or more files with shared metadata (title per file defaults to the file name). */
export const UploadDialog = ({ files, folders, folderId, onClose, onDone }: { files: File[]; folders: Folder[]; folderId: number; onClose: () => void; onDone: () => void }) => {
  const { t } = useTranslation('documents');
  const { t: tc } = useTranslation('common');
  const [meta, setMeta] = useState(() => emptyMeta(folderId, files.length === 1 ? stripExt(files[0].name) : ''));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!meta.folder_id) return setError(t('choose_folder'));
    setBusy(true);
    setError(null);
    try {
      for (const f of files) {
        await documentsApi.upload(f, { ...meta, tags: splitTags(meta.tagText), title: files.length === 1 ? meta.title : stripExt(f.name) });
      }
      onDone();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      title={t('upload_title', { count: files.length })}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="doc-upload" loading={busy}>
            {tc('upload')}
          </Button>
        </>
      }
    >
      <form id="doc-upload" onSubmit={submit} className="space-y-3">
        {error && <Alert tone="error">{error}</Alert>}
        <ul className="text-sm text-stone-600 space-y-1">
          {files.map((f) => (
            <li key={f.name + f.size} className="flex justify-between gap-2">
              <span className="truncate">{f.name}</span>
              <span className="text-stone-400 shrink-0">{formatBytes(f.size)}</span>
            </li>
          ))}
        </ul>
        <MetaFields meta={meta} setMeta={setMeta} folders={folders} showTitle={files.length === 1} />
      </form>
    </Modal>
  );
};

/** Edit metadata and move a document. */
export const EditDocumentModal = ({ doc, folders, onClose, onSaved }: { doc: DocumentItem; folders: Folder[]; onClose: () => void; onSaved: () => void }) => {
  const { t } = useTranslation('documents');
  const { t: tc } = useTranslation('common');
  const [meta, setMeta] = useState({ folder_id: doc.folder_id, title: doc.title, category: doc.category, document_date: doc.document_date, tags: doc.tags, notes: doc.notes, tagText: doc.tags.join(', ') });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const { tagText, ...rest } = meta;
      await documentsApi.update(doc.id, { ...rest, tags: splitTags(tagText) });
      onSaved();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={t('edit_document')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="doc-edit" loading={busy}>
            {tc('save')}
          </Button>
        </>
      }
    >
      <form id="doc-edit" onSubmit={submit} className="space-y-3">
        {error && <Alert tone="error">{error}</Alert>}
        <MetaFields meta={meta} setMeta={setMeta} folders={folders} />
      </form>
    </Modal>
  );
};

/** Inline preview of images and PDFs; other files offer the download. */
export const PreviewModal = ({ doc, onClose }: { doc: DocumentItem; onClose: () => void }) => {
  const { t } = useTranslation('documents');
  const url = documentsApi.fileUrl(doc.id);
  const type = doc.file?.type;
  return (
    <Modal
      open
      onClose={onClose}
      size="xl"
      title={doc.title}
      footer={
        <Button variant="secondary" icon={<Download size={15} />} onClick={() => void downloadFile(`/documents/${doc.id}/file`, { download: 1 }, doc.file?.name ?? doc.title)}>
          {t('download')}
        </Button>
      }
    >
      {!isPreviewable(type) && <p className="text-sm text-stone-500">{t('no_preview')}</p>}
      {type?.startsWith('image/') && <img src={url} alt={doc.title} className="max-w-full max-h-[70vh] mx-auto rounded" />}
      {type === 'application/pdf' && <iframe src={url} title={doc.title} className="w-full h-[70vh] rounded border border-stone-200" />}
    </Modal>
  );
};

/** Create or rename a folder. */
export const FolderDialog = ({ folder, parentId, folders, onClose, onSaved }: { folder?: Folder | null; parentId: number | null; folders: Folder[]; onClose: () => void; onSaved: (f: Folder) => void }) => {
  const { t } = useTranslation('documents');
  const { t: tc } = useTranslation('common');
  const canParents = useCan()('documents.parents');
  const [name, setName] = useState(folder?.name ?? '');
  const [parent, setParent] = useState<number | null>(folder ? folder.parent_id : parentId);
  const [parentsOnly, setParentsOnly] = useState(folder?.own_parents_only ?? false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const body = { name, parent_id: parent, parents_only: parentsOnly };
      const saved = folder ? await documentsApi.updateFolder(folder.id, body) : await documentsApi.createFolder(body);
      onSaved(saved);
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      size="sm"
      title={folder ? t('folder_rename') : t('folder_new')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="folder-form" loading={busy}>
            {tc('save')}
          </Button>
        </>
      }
    >
      <form id="folder-form" onSubmit={submit} className="space-y-3">
        {error && <Alert tone="error">{error}</Alert>}
        <Field label={t('folder_name')}>
          <Input required autoFocus value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label={t('folder_parent')}>
          <FolderSelect folders={folders} value={parent} onChange={setParent} allowRoot rootLabel={t('folder_top')} exclude={folder?.id} />
        </Field>
        {canParents && <Checkbox label={t('parents_only_label')} checked={parentsOnly} onChange={(e) => setParentsOnly(e.target.checked)} />}
      </form>
    </Modal>
  );
};
