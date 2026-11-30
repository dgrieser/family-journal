import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { FileUp, Plus, Sparkles, Trash2 } from 'lucide-react';
import { Alert, Button, IconButton, Input, Modal, Select, Tabs } from '../../../ui';
import { extractError } from '../../../utils/apiError';
import { useFeatures } from '../../../store';
import { emptyLesson, timetableApi } from '../api';
import type { ImportPreview, Lesson, LessonWeek, Timetable } from '../types';
import { SettingsFields, type TimetableSettings } from './TimetableForm';

type Source = 'webuntis' | 'image';

/**
 * Import from a web-untis-cli export (JSON or ICS) or from a photo/PDF via AI. The
 * result opens as an editable preview and is saved as a new timetable.
 */
export const ImportDialog = ({ personId, onClose, onSaved }: { personId: number; onClose: () => void; onSaved: (t: Timetable) => void }) => {
  const { t } = useTranslation('timetable');
  const { t: tc } = useTranslation('common');
  const aiEnabled = !!useFeatures((s) => s.features?.llm_enabled);
  const [source, setSource] = useState<Source>('webuntis');
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<ImportPreview | null>(null);
  const [settings, setSettings] = useState<TimetableSettings | null>(null);
  const [lessons, setLessons] = useState<Lesson[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const read = async (e: FormEvent) => {
    e.preventDefault();
    if (!file) return;
    setBusy(true);
    setError(null);
    try {
      const p = source === 'webuntis' ? await timetableApi.importWebUntis(file) : await timetableApi.importImage(file);
      setPreview(p);
      setSettings({ name: p.name || t('default_name'), valid_from: null, valid_to: null, week_mode: p.week_mode, ab_reference_monday: p.ab_reference_monday });
      setLessons(p.lessons);
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!settings) return;
    setBusy(true);
    setError(null);
    try {
      onSaved(await timetableApi.create({ person_id: personId, ...settings, lessons }));
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const setLesson = (i: number, patch: Partial<Lesson>) => setLessons((ls) => ls.map((l, j) => (j === i ? { ...l, ...patch } : l)));

  return (
    <Modal
      open
      onClose={onClose}
      size="xl"
      title={t('import_title')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          {preview ? (
            <Button type="submit" form="import-save" loading={busy}>
              {t('import_save')}
            </Button>
          ) : (
            <Button type="submit" form="import-read" loading={busy} disabled={!file || (source === 'image' && !aiEnabled)}>
              {t('import_read')}
            </Button>
          )}
        </>
      }
    >
      {error && (
        <Alert tone="error" className="mb-3">
          {error}
        </Alert>
      )}
      {!preview || !settings ? (
        <form id="import-read" onSubmit={read} className="space-y-3">
          <Tabs
            value={source}
            onChange={(v) => {
              setSource(v);
              setFile(null);
            }}
            items={[
              { value: 'webuntis', label: t('import_webuntis') },
              { value: 'image', label: t('import_image') },
            ]}
          />
          {source === 'webuntis' ? (
            <p className="text-sm text-stone-600">{t('import_webuntis_hint')}</p>
          ) : (
            <>
              <p className="text-sm text-stone-600 flex gap-2">
                <Sparkles size={16} className="text-violet-500 shrink-0 mt-0.5" />
                {t('import_image_hint')}
              </p>
              {!aiEnabled && <Alert tone="warning">{tc('ai_disabled_hint')}</Alert>}
            </>
          )}
          <label className="flex items-center gap-3 rounded-md border border-dashed border-stone-300 bg-stone-50 px-4 py-5 cursor-pointer min-h-[56px]">
            <FileUp size={20} className="text-stone-400" />
            <span className="text-sm text-stone-700 truncate">{file ? file.name : t('import_choose_file')}</span>
            <input
              type="file"
              className="hidden"
              disabled={source === 'image' && !aiEnabled}
              accept={source === 'webuntis' ? '.json,.ics,application/json,text/calendar' : 'image/*,application/pdf'}
              onChange={(e) => setFile(e.target.files?.[0] ?? null)}
            />
          </label>
        </form>
      ) : (
        <form id="import-save" onSubmit={save} className="space-y-4">
          <Alert tone="info">{t('import_preview_hint', { count: lessons.length, weeks: preview.weeks, skipped: preview.skipped })}</Alert>
          <SettingsFields s={settings} setS={setSettings} />
          <div className="space-y-2">
            {lessons.map((l, i) => (
              <div key={i} className="grid grid-cols-6 sm:grid-cols-[110px_80px_80px_1fr_1fr_1fr_80px_40px] gap-1.5 items-center rounded-md border border-stone-200 p-1.5">
                <Select className="col-span-2 sm:col-span-1 px-2" value={l.weekday} onChange={(e) => setLesson(i, { weekday: Number(e.target.value) })} aria-label={t('weekday')}>
                  {[1, 2, 3, 4, 5, 6, 7].map((d) => (
                    <option key={d} value={d}>
                      {t(`weekday_long.${d}`)}
                    </option>
                  ))}
                </Select>
                <Input className="col-span-2 sm:col-span-1 px-2" type="time" value={l.starts} onChange={(e) => setLesson(i, { starts: e.target.value })} aria-label={t('starts')} />
                <Input className="col-span-2 sm:col-span-1 px-2" type="time" value={l.ends} onChange={(e) => setLesson(i, { ends: e.target.value })} aria-label={t('ends')} />
                <Input className="col-span-2 sm:col-span-1 px-2" value={l.subject} placeholder={t('subject')} onChange={(e) => setLesson(i, { subject: e.target.value })} aria-label={t('subject')} />
                <Input className="col-span-2 sm:col-span-1 px-2" value={l.teacher} placeholder={t('teacher')} onChange={(e) => setLesson(i, { teacher: e.target.value })} aria-label={t('teacher')} />
                <Input className="col-span-2 sm:col-span-1 px-2" value={l.room} placeholder={t('room')} onChange={(e) => setLesson(i, { room: e.target.value })} aria-label={t('room')} />
                <Select className="col-span-5 sm:col-span-1 px-2" value={l.week} disabled={settings.week_mode !== 'ab'} onChange={(e) => setLesson(i, { week: e.target.value as LessonWeek })} aria-label={t('week')}>
                  <option value="all">{t('week_all_short')}</option>
                  <option value="a">A</option>
                  <option value="b">B</option>
                </Select>
                <IconButton label={tc('delete')} className="p-2 justify-self-end" onClick={() => setLessons((ls) => ls.filter((_, j) => j !== i))}>
                  <Trash2 size={16} />
                </IconButton>
              </div>
            ))}
            <Button variant="secondary" size="sm" icon={<Plus size={14} />} onClick={() => setLessons((ls) => [...ls, emptyLesson()])}>
              {t('add_lesson')}
            </Button>
          </div>
        </form>
      )}
    </Modal>
  );
};
