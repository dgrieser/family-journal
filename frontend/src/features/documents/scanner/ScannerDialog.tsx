import { useRef, useState, type ChangeEvent, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowDown, ArrowUp, Camera, Crop, ImagePlus, Trash2 } from 'lucide-react';
import { Alert, Button, Checkbox, Field, IconButton, Input, Modal, Select } from '../../../ui';
import { extractError } from '../../../utils/apiError';
import { documentsApi } from '../api';
import { CATEGORIES, type Category, type Folder } from '../types';
import { FolderSelect } from '../components/FolderTree';
import { CornerEditor } from './CornerEditor';
import { applyFilter, defaultQuad, isValidQuad, outputSize, warp, type Quad } from './perspective';

/** Longest side of the working copy of a photo (keeps memory and warp time low). */
const MAX_SOURCE = 2400;
/** Same limit as MaxScanPages in the backend. */
const MAX_SCAN_PAGES = 40;

interface Page {
  id: string;
  source: HTMLCanvasElement;
  quad: Quad;
  warped: HTMLCanvasElement;
  thumb: string;
}

const loadImage = (file: File) =>
  new Promise<HTMLCanvasElement>((resolve, reject) => {
    const url = URL.createObjectURL(file);
    const img = new Image();
    img.onload = () => {
      const scale = Math.min(1, MAX_SOURCE / Math.max(img.naturalWidth, img.naturalHeight));
      const c = document.createElement('canvas');
      c.width = Math.round(img.naturalWidth * scale);
      c.height = Math.round(img.naturalHeight * scale);
      c.getContext('2d')?.drawImage(img, 0, 0, c.width, c.height);
      URL.revokeObjectURL(url);
      resolve(c);
    };
    img.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error('image'));
    };
    img.src = url;
  });

const warpPage = (source: HTMLCanvasElement, quad: Quad) => {
  const ctx = source.getContext('2d');
  if (!ctx) throw new Error('canvas');
  const { width, height } = outputSize(quad);
  const out = document.createElement('canvas');
  out.width = width;
  out.height = height;
  out.getContext('2d')?.putImageData(warp(ctx.getImageData(0, 0, source.width, source.height), quad, width, height), 0, 0);
  const thumb = document.createElement('canvas');
  const s = 240 / Math.max(width, height);
  thumb.width = Math.round(width * s);
  thumb.height = Math.round(height * s);
  thumb.getContext('2d')?.drawImage(out, 0, 0, thumb.width, thumb.height);
  return { warped: out, thumb: thumb.toDataURL('image/jpeg', 0.7) };
};

const toJpeg = (canvas: HTMLCanvasElement, greyscale: boolean, contrast: number) =>
  new Promise<Blob>((resolve, reject) => {
    const c = document.createElement('canvas');
    c.width = canvas.width;
    c.height = canvas.height;
    const ctx = c.getContext('2d');
    if (!ctx) return reject(new Error('canvas'));
    ctx.drawImage(canvas, 0, 0);
    if (greyscale || contrast !== 1) ctx.putImageData(applyFilter(ctx.getImageData(0, 0, c.width, c.height), greyscale, contrast), 0, 0);
    c.toBlob((b) => (b ? resolve(b) : reject(new Error('encode'))), 'image/jpeg', 0.85);
  });

let nextId = 0;

/**
 * Scan flow: take photos or pick images, select the four page corners per page
 * (perspective correction), optionally greyscale and contrast, reorder or delete
 * pages, then upload all pages as JPEG to /documents/scan (merged into one PDF).
 */
export const ScannerDialog = ({ folders, folderId, onClose, onDone }: { folders: Folder[]; folderId: number | null; onClose: () => void; onDone: () => void }) => {
  const { t } = useTranslation('documents');
  const { t: tc } = useTranslation('common');
  const cameraRef = useRef<HTMLInputElement>(null);
  const pickRef = useRef<HTMLInputElement>(null);
  const [pages, setPages] = useState<Page[]>([]);
  const [editing, setEditing] = useState<{ id: string; quad: Quad } | null>(null);
  const [greyscale, setGreyscale] = useState(false);
  const [contrast, setContrast] = useState(1);
  const [title, setTitle] = useState('');
  const [folder, setFolder] = useState<number | null>(folderId);
  const [category, setCategory] = useState<Category>('other');
  const [date, setDate] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const addFiles = async (list: FileList | null) => {
    if (!list?.length || busy) return;
    // The server accepts at most MAX_SCAN_PAGES pages; do not process more.
    if (pages.length + list.length > MAX_SCAN_PAGES) {
      setError(t('scan_too_many', { max: MAX_SCAN_PAGES }));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const added: Page[] = [];
      for (const file of Array.from(list)) {
        const source = await loadImage(file);
        const quad = defaultQuad(source.width, source.height, 0);
        added.push({ id: `p${nextId++}`, source, quad, ...warpPage(source, quad) });
      }
      setPages((p) => [...p, ...added]);
      setEditing({ id: added[0].id, quad: defaultQuad(added[0].source.width, added[0].source.height) });
    } catch {
      setError(t('scan_image_error'));
    } finally {
      setBusy(false);
    }
  };

  const onFiles = (e: ChangeEvent<HTMLInputElement>) => {
    const input = e.currentTarget;
    void addFiles(input.files).finally(() => {
      input.value = '';
    });
  };

  const applyCorners = () => {
    if (!editing) return;
    const page = pages.find((p) => p.id === editing.id);
    if (!page) return;
    // Compute the warp outside the state update so a bad selection can be corrected.
    let warped: ReturnType<typeof warpPage>;
    try {
      if (!isValidQuad(editing.quad)) throw new Error('invalid corners');
      warped = warpPage(page.source, editing.quad);
    } catch {
      setError(t('scan_corners_invalid'));
      return;
    }
    setError(null);
    setPages((ps) => ps.map((p) => (p.id === editing.id ? { ...p, quad: editing.quad, ...warped } : p)));
    setEditing(null);
  };

  const move = (i: number, dir: -1 | 1) =>
    setPages((ps) => {
      const next = [...ps];
      const j = i + dir;
      if (j < 0 || j >= next.length) return ps;
      [next[i], next[j]] = [next[j], next[i]];
      return next;
    });

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!folder) return setError(t('choose_folder'));
    if (pages.length === 0) return setError(t('scan_no_pages'));
    setBusy(true);
    setError(null);
    try {
      const blobs: Blob[] = [];
      for (const p of pages) blobs.push(await toJpeg(p.warped, greyscale, contrast));
      await documentsApi.scan(blobs, { folder_id: folder, title: title.trim() || t('scan_default_title'), category, document_date: date || null });
      onDone();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const editPage = editing ? pages.find((p) => p.id === editing.id) : undefined;
  const thumbFilter = `${greyscale ? 'grayscale(1) ' : ''}contrast(${contrast})`;

  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={t('scan_title')}
      footer={
        editPage ? (
          <>
            <Button variant="secondary" onClick={() => setEditing(null)}>
              {tc('cancel')}
            </Button>
            <Button icon={<Crop size={15} />} onClick={applyCorners}>
              {t('scan_apply_corners')}
            </Button>
          </>
        ) : (
          <>
            <Button variant="secondary" onClick={onClose}>
              {tc('cancel')}
            </Button>
            <Button type="submit" form="scan-form" loading={busy} disabled={pages.length === 0}>
              {t('scan_save', { count: pages.length })}
            </Button>
          </>
        )
      }
    >
      <input ref={cameraRef} type="file" accept="image/*" capture="environment" className="hidden" onChange={onFiles} />
      <input ref={pickRef} type="file" accept="image/jpeg,image/png" multiple className="hidden" onChange={onFiles} />
      {error && (
        <Alert tone="error" className="mb-3" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      {editPage && editing ? (
        <div className="space-y-2">
          <p className="text-sm text-stone-600">{t('scan_corners_hint')}</p>
          <CornerEditor source={editPage.source} quad={editing.quad} onChange={(quad) => setEditing({ ...editing, quad })} />
        </div>
      ) : (
        <form id="scan-form" onSubmit={submit} className="space-y-4">
          <div className="flex flex-wrap gap-2">
            <Button size="lg" icon={<Camera size={18} />} onClick={() => cameraRef.current?.click()} loading={busy}>
              {t('scan_take_photo')}
            </Button>
            <Button size="lg" variant="secondary" icon={<ImagePlus size={18} />} onClick={() => pickRef.current?.click()}>
              {t('scan_pick_images')}
            </Button>
          </div>
          {pages.length === 0 ? (
            <p className="text-sm text-stone-500">{t('scan_empty')}</p>
          ) : (
            <ol className="grid grid-cols-2 sm:grid-cols-3 gap-3">
              {pages.map((p, i) => (
                <li key={p.id} className="rounded-md border border-stone-200 p-2 bg-stone-50">
                  <img src={p.thumb} alt={t('scan_page', { n: i + 1 })} className="w-full h-36 object-contain bg-white" style={{ filter: thumbFilter }} />
                  <div className="flex items-center justify-between mt-1">
                    <span className="text-xs text-stone-500">{t('scan_page', { n: i + 1 })}</span>
                    <div className="flex">
                      <IconButton label={t('scan_corners')} className="p-2" onClick={() => setEditing({ id: p.id, quad: p.quad })}>
                        <Crop size={16} />
                      </IconButton>
                      <IconButton label={t('move_up')} className="p-2" disabled={i === 0} onClick={() => move(i, -1)}>
                        <ArrowUp size={16} />
                      </IconButton>
                      <IconButton label={t('move_down')} className="p-2" disabled={i === pages.length - 1} onClick={() => move(i, 1)}>
                        <ArrowDown size={16} />
                      </IconButton>
                      <IconButton label={tc('delete')} className="p-2" onClick={() => setPages((ps) => ps.filter((x) => x.id !== p.id))}>
                        <Trash2 size={16} />
                      </IconButton>
                    </div>
                  </div>
                </li>
              ))}
            </ol>
          )}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 items-end">
            <Checkbox label={t('scan_greyscale')} checked={greyscale} onChange={(e) => setGreyscale(e.target.checked)} />
            <Field label={t('scan_contrast', { value: contrast.toFixed(1) })}>
              <input type="range" min={0.6} max={2} step={0.1} value={contrast} onChange={(e) => setContrast(Number(e.target.value))} className="w-full h-10 accent-violet-600" />
            </Field>
            <Field label={tc('title')}>
              <Input value={title} placeholder={t('scan_default_title')} onChange={(e) => setTitle(e.target.value)} />
            </Field>
            <Field label={t('folder')}>
              <FolderSelect folders={folders} value={folder} onChange={setFolder} allowRoot rootLabel={t('choose_folder')} />
            </Field>
            <Field label={tc('category')}>
              <Select value={category} onChange={(e) => setCategory(e.target.value as Category)}>
                {CATEGORIES.map((c) => (
                  <option key={c} value={c}>
                    {t(`category.${c}`)}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('document_date')}>
              <Input type="date" value={date} onChange={(e) => setDate(e.target.value)} />
            </Field>
          </div>
        </form>
      )}
    </Modal>
  );
};
