import { useEffect, useRef, useState, type DragEvent } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { ChevronRight, FileText, Folder as FolderIcon, FolderLock, FolderPlus, Image as ImageIcon, Pencil, ScanLine, Search, Trash2, Upload } from 'lucide-react';
import { Alert, Badge, Button, Card, EmptyState, IconButton, Input, PageHeader, Select, Spinner } from '../../ui';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { useAsync } from '../../lib/useAsync';
import { formatBytes } from '../../lib/format';
import { useCan } from '../../store';
import { extractError } from '../../utils/apiError';
import { cn } from '../../lib/cn';
import { documentsApi, folderPath } from './api';
import { CATEGORIES, type DocumentItem, type Folder } from './types';
import { FolderTree } from './components/FolderTree';
import { EditDocumentModal, FolderDialog, PreviewModal, UploadDialog } from './components/DocumentModals';
import { ScannerDialog } from './scanner/ScannerDialog';

const formatPlainDate = (v: string, lang: string) => {
  const [y, m, d] = v.split('-');
  return lang === 'en' ? v : `${d}.${m}.${y}`;
};

/** Document vault: folder tree, search, upload (drag & drop), scanner, preview. */
export const DocumentsPage = () => {
  const { folderId: param } = useParams();
  const folderId = param ? Number(param) : null;
  const navigate = useNavigate();
  const { t, i18n } = useTranslation('documents');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const canWrite = can('documents.write');
  const fileRef = useRef<HTMLInputElement>(null);

  const [search, setSearch] = useState('');
  const [query, setQuery] = useState('');
  const [category, setCategory] = useState('');
  const [upload, setUpload] = useState<File[] | null>(null);
  const [scan, setScan] = useState(false);
  const [preview, setPreview] = useState<DocumentItem | null>(null);
  const [editing, setEditing] = useState<DocumentItem | null>(null);
  const [deleting, setDeleting] = useState<DocumentItem | null>(null);
  const [folderDialog, setFolderDialog] = useState<{ folder?: Folder } | null>(null);
  const [deleteFolder, setDeleteFolder] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [message, setMessage] = useState<string | null>(null);

  useEffect(() => {
    const timer = setTimeout(() => setQuery(search.trim()), 300);
    return () => clearTimeout(timer);
  }, [search]);

  const folders = useAsync(() => documentsApi.folders(), []);
  // A search looks in all folders; otherwise the current folder (or all documents).
  const docs = useAsync(() => documentsApi.list({ folder_id: query ? undefined : (folderId ?? undefined), q: query || undefined, category: category || undefined }), [folderId, query, category]);

  const allFolders = folders.data ?? [];
  const current = allFolders.find((f) => f.id === folderId) ?? null;
  const path = folderPath(allFolders, folderId);
  const subfolders = allFolders.filter((f) => f.parent_id === folderId);
  const defaultFolder = current?.id ?? allFolders.find((f) => f.person_id === null && !f.parents_only)?.id ?? allFolders[0]?.id ?? 0;
  const folderName = (id: number) => allFolders.find((f) => f.id === id)?.name ?? '';

  const refresh = async () => {
    await Promise.all([docs.reload(), folders.reload()]);
  };

  const onDragOver = (e: DragEvent) => {
    e.preventDefault();
    if (canWrite) setDragging(true);
  };

  const onDrop = (e: DragEvent) => {
    e.preventDefault();
    setDragging(false);
    if (!canWrite) return;
    const files = Array.from(e.dataTransfer.files);
    if (files.length) setUpload(files);
  };

  const removeDocument = async () => {
    if (!deleting) return;
    try {
      await documentsApi.remove(deleting.id);
      setDeleting(null);
      await refresh();
    } catch (err) {
      setDeleting(null);
      setMessage(extractError(err, tc('error')));
    }
  };

  const removeFolder = async () => {
    if (!current) return;
    setDeleteFolder(false);
    try {
      await documentsApi.deleteFolder(current.id);
      await folders.reload();
      navigate(current.parent_id ? `/documents/${current.parent_id}` : '/documents');
    } catch (err) {
      setMessage(extractError(err, tc('error')));
    }
  };

  if (folders.loading && !folders.data) return <Spinner />;

  return (
    <div onDragOver={onDragOver} onDragLeave={() => setDragging(false)} onDrop={onDrop}>
      <PageHeader
        title={t('title')}
        icon={<FolderLock size={20} />}
        subtitle={t('subtitle')}
        actions={
          canWrite && (
            <>
              <Button icon={<Upload size={15} />} onClick={() => fileRef.current?.click()}>
                {tc('upload')}
              </Button>
              <Button variant="secondary" icon={<ScanLine size={15} />} onClick={() => setScan(true)}>
                {t('scan')}
              </Button>
              <Button variant="secondary" icon={<FolderPlus size={15} />} onClick={() => setFolderDialog({})}>
                {t('folder_new')}
              </Button>
            </>
          )
        }
      />
      <input
        ref={fileRef}
        type="file"
        multiple
        className="hidden"
        accept="image/*,application/pdf"
        onChange={(e) => {
          const files = Array.from(e.target.files ?? []);
          e.target.value = '';
          if (files.length) setUpload(files);
        }}
      />
      {folders.error && <Alert tone="error">{folders.error}</Alert>}
      {message && (
        <Alert tone="error" className="mb-3" onDismiss={() => setMessage(null)}>
          {message}
        </Alert>
      )}

      <div className="md:grid md:grid-cols-[240px_minmax(0,1fr)] md:gap-5">
        <aside className="hidden md:block">
          <Card padded={false} className="p-2 sticky top-4">
            <FolderTree folders={allFolders} current={folderId} />
          </Card>
        </aside>

        <section className={cn('min-w-0 rounded-lg', dragging && 'ring-2 ring-violet-400 ring-offset-2')}>
          {/* Breadcrumb and sub-folders (main navigation on phones). */}
          <nav className="flex flex-wrap items-center gap-1 text-sm text-stone-500 mb-3">
            <Link to="/documents" className="hover:text-violet-700 py-1">
              {t('all_documents')}
            </Link>
            {path.map((f) => (
              <span key={f.id} className="flex items-center gap-1">
                <ChevronRight size={14} />
                <Link to={`/documents/${f.id}`} className={cn('py-1 hover:text-violet-700', f.id === folderId && 'text-stone-800 font-medium')}>
                  {f.name}
                </Link>
              </span>
            ))}
            {current && canWrite && !current.system_key && (
              <span className="ml-auto flex">
                <IconButton label={t('folder_rename')} className="p-2" onClick={() => setFolderDialog({ folder: current })}>
                  <Pencil size={15} />
                </IconButton>
                <IconButton label={t('folder_delete')} className="p-2" onClick={() => setDeleteFolder(true)}>
                  <Trash2 size={15} />
                </IconButton>
              </span>
            )}
          </nav>
          {subfolders.length > 0 && (
            <div className={cn('flex flex-wrap gap-2 mb-4', folderId !== null ? '' : 'md:hidden')}>
              {subfolders.map((f) => (
                <Link key={f.id} to={`/documents/${f.id}`} className="inline-flex items-center gap-2 rounded-md border border-stone-200 bg-white px-3 py-2 text-sm text-stone-700 hover:border-violet-300 min-h-[40px]">
                  {f.parents_only ? <FolderLock size={15} className="text-amber-600" /> : <FolderIcon size={15} className="text-stone-400" />}
                  {f.name}
                  {f.document_count > 0 && <span className="text-xs text-stone-400">{f.document_count}</span>}
                </Link>
              ))}
            </div>
          )}

          <div className="flex flex-col sm:flex-row gap-2 mb-3">
            <div className="relative flex-1">
              <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2 text-stone-400" />
              <Input className="pl-9" value={search} placeholder={t('search_placeholder')} onChange={(e) => setSearch(e.target.value)} />
            </div>
            <Select className="sm:w-52" value={category} onChange={(e) => setCategory(e.target.value)}>
              <option value="">{t('all_categories')}</option>
              {CATEGORIES.map((c) => (
                <option key={c} value={c}>
                  {t(`category.${c}`)}
                </option>
              ))}
            </Select>
          </div>
          {current?.parents_only && (
            <Alert tone="warning" className="mb-3">
              {t('parents_only_hint')}
            </Alert>
          )}

          {docs.error && <Alert tone="error">{docs.error}</Alert>}
          {docs.loading && !docs.data && <Spinner />}
          {docs.data && docs.data.length === 0 && (
            <EmptyState
              icon={<FileText size={32} />}
              title={query || category ? t('no_results') : t('empty_title')}
              action={
                canWrite &&
                !query && (
                  <Button icon={<Upload size={15} />} onClick={() => fileRef.current?.click()}>
                    {tc('upload')}
                  </Button>
                )
              }
            >
              {!query && !category && (canWrite ? t('empty_hint') : t('empty_hint_readonly'))}
            </EmptyState>
          )}
          {docs.data && docs.data.length > 0 && (
            <Card padded={false}>
              <ul className="divide-y divide-stone-100">
                {docs.data.map((d) => (
                  <li key={d.id} className="flex items-center gap-2 px-2 sm:px-3">
                    <button type="button" className="flex flex-1 min-w-0 items-center gap-3 py-3 text-left" onClick={() => setPreview(d)}>
                      <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-md bg-stone-100 text-stone-500">
                        {d.file?.type.startsWith('image/') ? <ImageIcon size={18} /> : <FileText size={18} />}
                      </span>
                      <span className="min-w-0">
                        <span className="block text-sm font-medium text-stone-800 truncate">{d.title}</span>
                        <span className="flex flex-wrap items-center gap-1.5 mt-0.5 text-xs text-stone-500">
                          <Badge tone="violet">{t(`category.${d.category}`)}</Badge>
                          {d.document_date && <span>{formatPlainDate(d.document_date, i18n.language)}</span>}
                          {(query || folderId === null) && <span className="truncate">· {folderName(d.folder_id)}</span>}
                          {d.file && <span>· {formatBytes(d.file.size)}</span>}
                          {d.tags.map((tag) => (
                            <Badge key={tag}>#{tag}</Badge>
                          ))}
                        </span>
                      </span>
                    </button>
                    {canWrite && (
                      <div className="flex shrink-0">
                        <IconButton label={tc('edit')} className="p-2.5" onClick={() => setEditing(d)}>
                          <Pencil size={16} />
                        </IconButton>
                        <IconButton label={tc('delete')} className="p-2.5" onClick={() => setDeleting(d)}>
                          <Trash2 size={16} />
                        </IconButton>
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            </Card>
          )}
          {canWrite && <p className="hidden md:block text-xs text-stone-400 mt-3 text-center">{t('drop_hint')}</p>}
        </section>
      </div>

      {upload && (
        <UploadDialog
          files={upload}
          folders={allFolders}
          folderId={defaultFolder}
          onClose={() => setUpload(null)}
          onDone={() => {
            setUpload(null);
            void refresh();
          }}
        />
      )}
      {scan && (
        <ScannerDialog
          folders={allFolders}
          folderId={current?.id ?? null}
          onClose={() => setScan(false)}
          onDone={() => {
            setScan(false);
            void refresh();
          }}
        />
      )}
      {preview && <PreviewModal doc={preview} onClose={() => setPreview(null)} />}
      {editing && (
        <EditDocumentModal
          doc={editing}
          folders={allFolders}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            void refresh();
          }}
        />
      )}
      {folderDialog && (
        <FolderDialog
          folder={folderDialog.folder}
          parentId={folderId}
          folders={allFolders}
          onClose={() => setFolderDialog(null)}
          onSaved={(f) => {
            setFolderDialog(null);
            void folders.reload();
            navigate(`/documents/${f.id}`);
          }}
        />
      )}
      <ConfirmDialog open={!!deleting} onCancel={() => setDeleting(null)} onConfirm={removeDocument} />
      <ConfirmDialog open={deleteFolder} onCancel={() => setDeleteFolder(false)} onConfirm={removeFolder} body={t('folder_delete_hint')} />
    </div>
  );
};
