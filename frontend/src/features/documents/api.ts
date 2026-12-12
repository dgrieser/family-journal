import api from '../../api';
import { apiUrl } from '../../lib/download';
import type { DocumentFilter, DocumentItem, DocumentMeta, Folder } from './types';

const metaForm = (m: Partial<DocumentMeta>) => {
  const fd = new FormData();
  if (m.folder_id) fd.append('folder_id', String(m.folder_id));
  if (m.title) fd.append('title', m.title);
  if (m.category) fd.append('category', m.category);
  if (m.document_date) fd.append('document_date', m.document_date);
  if (m.tags?.length) fd.append('tags', m.tags.join(','));
  if (m.notes) fd.append('notes', m.notes);
  return fd;
};

export const documentsApi = {
  folders: () => api.get<Folder[]>('/document-folders').then((r) => r.data),
  createFolder: (body: { name: string; parent_id: number | null; parents_only: boolean }) => api.post<Folder>('/document-folders', body).then((r) => r.data),
  updateFolder: (id: number, body: { name: string; parent_id: number | null; parents_only: boolean }) => api.put<Folder>(`/document-folders/${id}`, body).then((r) => r.data),
  deleteFolder: (id: number) => api.delete(`/document-folders/${id}`),
  list: (f: DocumentFilter) => api.get<DocumentItem[]>('/documents', { params: f }).then((r) => r.data),
  upload: (file: File, meta: Partial<DocumentMeta>) => {
    const fd = metaForm(meta);
    fd.append('file', file);
    return api.post<DocumentItem>('/documents', fd).then((r) => r.data);
  },
  scan: (pages: Blob[], meta: Partial<DocumentMeta>) => {
    const fd = metaForm(meta);
    pages.forEach((p, i) => fd.append('files[]', p, `page-${i + 1}.jpg`));
    return api.post<DocumentItem>('/documents/scan', fd).then((r) => r.data);
  },
  update: (id: number, meta: DocumentMeta) => api.put<DocumentItem>(`/documents/${id}`, meta).then((r) => r.data),
  remove: (id: number) => api.delete(`/documents/${id}`),
  fromAttachment: (body: { attachment_id: number; folder_id: number; title?: string }) => api.post<DocumentItem>('/documents/from-attachment', body).then((r) => r.data),
  fileUrl: (id: number) => apiUrl(`/documents/${id}/file`),
};

/** Path from the root to the folder (inclusive). */
export const folderPath = (folders: Folder[], id: number | null): Folder[] => {
  const byId = new Map(folders.map((f) => [f.id, f]));
  const out: Folder[] = [];
  const seen = new Set<number>();
  let cur = id !== null ? byId.get(id) : undefined;
  while (cur && !seen.has(cur.id)) {
    seen.add(cur.id);
    out.unshift(cur);
    cur = cur.parent_id !== null ? byId.get(cur.parent_id) : undefined;
  }
  return out;
};

/** Folders in tree order with their depth, for selects and the sidebar. */
export const flattenTree = (folders: Folder[]): { folder: Folder; depth: number }[] => {
  const children = new Map<number | null, Folder[]>();
  const ids = new Set(folders.map((f) => f.id));
  for (const f of folders) {
    const parent = f.parent_id !== null && ids.has(f.parent_id) ? f.parent_id : null;
    children.set(parent, [...(children.get(parent) ?? []), f]);
  }
  const out: { folder: Folder; depth: number }[] = [];
  const walk = (parent: number | null, depth: number) => {
    for (const f of children.get(parent) ?? []) {
      out.push({ folder: f, depth });
      walk(f.id, depth + 1);
    }
  };
  walk(null, 0);
  return out;
};

export const isPreviewable = (type: string | undefined) => !!type && (type.startsWith('image/') || type === 'application/pdf');
