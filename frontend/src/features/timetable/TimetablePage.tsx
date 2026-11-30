import { useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Download, Pencil, Plus, School, Trash2 } from 'lucide-react';
import { Alert, Badge, Button, Card, EmptyState, PageHeader, Select, Spinner, Tabs } from '../../ui';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import api from '../../api';
import type { PaginatedResponse, Person } from '../../types';
import { useAsync } from '../../lib/useAsync';
import { todayISO } from '../../lib/format';
import { useCan } from '../../store';
import { extractError } from '../../utils/apiError';
import { emptyLesson, timetableApi, toInput, validOn, weekOf } from './api';
import type { Lesson, Timetable } from './types';
import { WeekGrid } from './components/WeekGrid';
import { LessonForm } from './components/LessonForm';
import { TimetableForm, type TimetableSettings } from './components/TimetableForm';
import { ImportDialog } from './components/ImportDialog';

const formatPlainDate = (v: string, lang: string) => (lang === 'en' ? v : v.split('-').reverse().join('.'));

/** Weekly timetable per child with editor, A/B toggle and imports. */
export const TimetablePage = () => {
  const { t, i18n } = useTranslation('timetable');
  const { t: tc } = useTranslation('common');
  const canWrite = useCan()('timetable.write');
  // Loaded here (not via useChildren) to tell "loading" from "no children".
  const kids = useAsync(() => api.get<PaginatedResponse<Person>>('/persons', { params: { children: true, pageSize: 100 } }).then((r) => r.data.items), []);
  const children = useMemo(() => kids.data ?? [], [kids.data]);
  const [params, setParams] = useSearchParams();
  const childId = Number(params.get('child')) || children[0]?.id || 0;
  const list = useAsync(() => (childId ? timetableApi.list(childId) : Promise.resolve([] as Timetable[])), [childId]);
  const [selected, setSelected] = useState<number | null>(null);
  const [week, setWeek] = useState<'a' | 'b' | null>(null);
  const [lessonEdit, setLessonEdit] = useState<{ index: number | null; lesson: Lesson } | null>(null);
  const [settings, setSettings] = useState<{ timetable: Timetable | null } | null>(null);
  const [importing, setImporting] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const today = todayISO();
  const timetables = useMemo(() => list.data ?? [], [list.data]);
  // Default: the timetable valid today, else the first one.
  const current = timetables.find((x) => x.id === selected) ?? timetables.find((x) => validOn(x, today)) ?? timetables[0] ?? null;
  const currentWeek = current ? weekOf(current, today) : null;
  const shownWeek = current?.week_mode === 'ab' ? (week ?? currentWeek ?? 'a') : null;

  const saveLessons = async (lessons: Lesson[]) => {
    if (!current) return;
    setBusy(true);
    setError(null);
    try {
      await timetableApi.update(current.id, toInput(current, lessons));
      setLessonEdit(null);
      await list.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const saveSettings = async (s: TimetableSettings) => {
    setBusy(true);
    setError(null);
    try {
      const target = settings?.timetable;
      const saved = target ? await timetableApi.update(target.id, { ...toInput(target), ...s }) : await timetableApi.create({ person_id: childId, ...s, lessons: [] });
      setSettings(null);
      setSelected(saved.id);
      await list.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    if (!current) return;
    setConfirmDelete(false);
    try {
      await timetableApi.remove(current.id);
      setSelected(null);
      await list.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  if (kids.loading && !kids.data) return <Spinner />;
  if (kids.error) return <Alert tone="error">{kids.error}</Alert>;
  if (children.length === 0) {
    return (
      <div>
        <PageHeader title={t('title')} icon={<School size={20} />} />
        <EmptyState
          icon={<School size={32} />}
          title={t('no_children')}
          action={
            <Link to="/persons">
              <Button>{t('no_children_action')}</Button>
            </Link>
          }
        >
          {t('no_children_hint')}
        </EmptyState>
      </div>
    );
  }

  return (
    <div>
      <PageHeader
        title={t('title')}
        icon={<School size={20} />}
        actions={
          canWrite && (
            <>
              <Button icon={<Plus size={15} />} onClick={() => setSettings({ timetable: null })}>
                {t('new_timetable')}
              </Button>
              <Button variant="secondary" icon={<Download size={15} />} onClick={() => setImporting(true)}>
                {t('import')}
              </Button>
            </>
          )
        }
      />
      {children.length > 1 && (
        <Tabs
          value={String(childId)}
          onChange={(v) => {
            setSelected(null);
            setWeek(null);
            setParams({ child: v });
          }}
          items={children.map((c) => ({ value: String(c.id), label: c.name }))}
        />
      )}
      {error && (
        <Alert tone="error" className="mb-3" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      {list.error && <Alert tone="error">{list.error}</Alert>}
      {list.loading && !list.data && <Spinner />}
      {list.data && !current && (
        <EmptyState
          icon={<School size={32} />}
          title={t('empty_title')}
          action={
            canWrite && (
              <div className="flex flex-wrap justify-center gap-2">
                <Button icon={<Download size={15} />} onClick={() => setImporting(true)}>
                  {t('import')}
                </Button>
                <Button variant="secondary" icon={<Plus size={15} />} onClick={() => setSettings({ timetable: null })}>
                  {t('new_timetable')}
                </Button>
              </div>
            )
          }
        >
          {canWrite ? t('empty_hint') : t('empty_hint_readonly')}
        </EmptyState>
      )}
      {current && (
        <Card>
          <div className="flex flex-col sm:flex-row sm:items-center gap-2 mb-3">
            {timetables.length > 1 ? (
              <Select className="sm:w-64" value={current.id} onChange={(e) => setSelected(Number(e.target.value))}>
                {timetables.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.name}
                  </option>
                ))}
              </Select>
            ) : (
              <h2 className="text-base font-semibold text-stone-800">{current.name}</h2>
            )}
            <div className="flex flex-wrap items-center gap-1.5 text-xs">
              {(current.valid_from || current.valid_to) && (
                <Badge>
                  {current.valid_from ? formatPlainDate(current.valid_from, i18n.language) : '…'} – {current.valid_to ? formatPlainDate(current.valid_to, i18n.language) : '…'}
                </Badge>
              )}
              {validOn(current, today) ? <Badge tone="green">{t('valid_now')}</Badge> : <Badge tone="amber">{t('not_valid_now')}</Badge>}
              {currentWeek && <Badge tone="violet">{t('this_week', { week: currentWeek.toUpperCase() })}</Badge>}
            </div>
            {canWrite && (
              <div className="flex gap-1 sm:ml-auto">
                <Button size="sm" variant="ghost" icon={<Pencil size={14} />} onClick={() => setSettings({ timetable: current })}>
                  {tc('edit')}
                </Button>
                <Button size="sm" variant="ghost" icon={<Trash2 size={14} />} onClick={() => setConfirmDelete(true)}>
                  {tc('delete')}
                </Button>
              </div>
            )}
          </div>
          {current.week_mode === 'ab' && (
            <div className="inline-flex rounded-md border border-stone-200 p-0.5 mb-3" role="group" aria-label={t('week')}>
              {(['a', 'b'] as const).map((w) => (
                <button
                  key={w}
                  type="button"
                  onClick={() => setWeek(w)}
                  className={`px-4 py-2 text-sm rounded min-h-[40px] ${shownWeek === w ? 'bg-violet-600 text-white' : 'text-stone-600 hover:bg-stone-100'}`}
                >
                  {t(w === 'a' ? 'week_a' : 'week_b')}
                </button>
              ))}
            </div>
          )}
          {current.lessons.length === 0 && <p className="text-sm text-stone-500 mb-3">{canWrite ? t('no_lessons_hint') : t('no_lessons')}</p>}
          <WeekGrid
            lessons={current.lessons}
            week={shownWeek}
            canEdit={canWrite}
            onLesson={(index) => setLessonEdit({ index, lesson: current.lessons[index] })}
            onEmpty={(weekday, row) => setLessonEdit({ index: null, lesson: { ...emptyLesson(weekday, row.starts, row.ends, row.period), week: shownWeek ?? 'all' } })}
          />
          {canWrite && (
            <Button className="mt-3" variant="secondary" size="sm" icon={<Plus size={14} />} onClick={() => setLessonEdit({ index: null, lesson: { ...emptyLesson(), week: 'all' } })}>
              {t('add_lesson')}
            </Button>
          )}
        </Card>
      )}

      {lessonEdit && current && (
        <LessonForm
          lesson={lessonEdit.lesson}
          abMode={current.week_mode === 'ab'}
          isNew={lessonEdit.index === null}
          onClose={() => setLessonEdit(null)}
          onSave={(l) => void saveLessons(lessonEdit.index === null ? [...current.lessons, l] : current.lessons.map((x, i) => (i === lessonEdit.index ? l : x)))}
          onDelete={lessonEdit.index === null ? undefined : () => void saveLessons(current.lessons.filter((_, i) => i !== lessonEdit.index))}
        />
      )}
      {settings && (
        <TimetableForm
          title={settings.timetable ? t('edit_timetable') : t('new_timetable')}
          initial={
            settings.timetable
              ? { name: settings.timetable.name, valid_from: settings.timetable.valid_from, valid_to: settings.timetable.valid_to, week_mode: settings.timetable.week_mode, ab_reference_monday: settings.timetable.ab_reference_monday }
              : { name: t('default_name'), valid_from: null, valid_to: null, week_mode: 'none', ab_reference_monday: null }
          }
          busy={busy}
          error={error}
          onClose={() => setSettings(null)}
          onSave={(s) => void saveSettings(s)}
        />
      )}
      {importing && (
        <ImportDialog
          personId={childId}
          onClose={() => setImporting(false)}
          onSaved={(saved) => {
            setImporting(false);
            setSelected(saved.id);
            void list.reload();
          }}
        />
      )}
      <ConfirmDialog open={confirmDelete} onCancel={() => setConfirmDelete(false)} onConfirm={remove} />
    </div>
  );
};
