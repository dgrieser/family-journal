import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Folder as FolderIcon, FolderLock, Files } from 'lucide-react';
import { cn } from '../../../lib/cn';
import { Select } from '../../../ui';
import { flattenTree } from '../api';
import type { Folder } from '../types';

/** Sidebar tree of folders (desktop). */
export const FolderTree = ({ folders, current }: { folders: Folder[]; current: number | null }) => {
  const { t } = useTranslation('documents');
  const item = (active: boolean) =>
    cn('flex items-center gap-2 rounded-md px-2.5 py-2 text-sm min-h-[40px]', active ? 'bg-violet-50 text-violet-700 font-medium' : 'text-stone-600 hover:bg-stone-100');
  return (
    <nav className="space-y-0.5">
      <Link to="/documents" className={item(current === null)}>
        <Files size={16} /> {t('all_documents')}
      </Link>
      {flattenTree(folders).map(({ folder, depth }) => (
        <Link key={folder.id} to={`/documents/${folder.id}`} className={item(current === folder.id)} style={{ paddingLeft: 10 + depth * 14 }}>
          {folder.parents_only ? <FolderLock size={16} className="text-amber-600 shrink-0" /> : <FolderIcon size={16} className="shrink-0" />}
          <span className="truncate flex-1">{folder.name}</span>
          {folder.document_count > 0 && <span className="text-xs text-stone-400">{folder.document_count}</span>}
        </Link>
      ))}
    </nav>
  );
};

/** Folder select with indentation. */
export const FolderSelect = ({ folders, value, onChange, allowRoot, rootLabel, exclude }: { folders: Folder[]; value: number | null; onChange: (id: number | null) => void; allowRoot?: boolean; rootLabel?: string; exclude?: number }) => (
  <Select value={value ?? ''} onChange={(e) => onChange(e.target.value ? Number(e.target.value) : null)}>
    {allowRoot && <option value="">{rootLabel}</option>}
    {flattenTree(folders)
      .filter(({ folder }) => folder.id !== exclude)
      .map(({ folder, depth }) => (
        <option key={folder.id} value={folder.id}>
          {'  '.repeat(depth)}
          {folder.name}
        </option>
      ))}
  </Select>
);
