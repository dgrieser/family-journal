import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Field, Input, Modal, Select } from '../../../ui';
import { subjectColor } from '../api';
import type { Lesson, LessonWeek } from '../types';

interface Props {
  lesson: Lesson;
  abMode: boolean;
  isNew: boolean;
  onClose: () => void;
  onSave: (l: Lesson) => void;
  onDelete?: () => void;
}

/** Edit one lesson (opened from a grid cell). */
export const LessonForm = ({ lesson, abMode, isNew, onClose, onSave, onDelete }: Props) => {
  const { t } = useTranslation('timetable');
  const { t: tc } = useTranslation('common');
  const [l, setL] = useState<Lesson>(lesson);
  const set = <K extends keyof Lesson>(k: K, v: Lesson[K]) => setL((x) => ({ ...x, [k]: v }));

  const submit = (e: FormEvent) => {
    e.preventDefault();
    onSave(l);
  };

  return (
    <Modal
      open
      onClose={onClose}
      title={isNew ? t('add_lesson') : t('edit_lesson')}
      footer={
        <>
          {onDelete && (
            <Button variant="danger" className="mr-auto" onClick={onDelete}>
              {tc('delete')}
            </Button>
          )}
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="lesson-form">
            {tc('save')}
          </Button>
        </>
      }
    >
      <form id="lesson-form" onSubmit={submit} className="grid grid-cols-2 gap-3">
        <Field label={`${t('subject')} *`}>
          <Input required autoFocus value={l.subject} onChange={(e) => set('subject', e.target.value)} />
        </Field>
        <Field label={t('subject_long')}>
          <Input value={l.subject_long} onChange={(e) => set('subject_long', e.target.value)} />
        </Field>
        <Field label={t('weekday')}>
          <Select value={l.weekday} onChange={(e) => set('weekday', Number(e.target.value))}>
            {[1, 2, 3, 4, 5, 6, 7].map((d) => (
              <option key={d} value={d}>
                {t(`weekday_long.${d}`)}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('period')}>
          <Input type="number" min={0} max={20} inputMode="numeric" value={l.period ?? ''} onChange={(e) => set('period', e.target.value === '' ? null : Number(e.target.value))} />
        </Field>
        <Field label={t('starts')}>
          <Input type="time" required value={l.starts} onChange={(e) => set('starts', e.target.value)} />
        </Field>
        <Field label={t('ends')}>
          <Input type="time" required value={l.ends} onChange={(e) => set('ends', e.target.value)} />
        </Field>
        <Field label={t('teacher')}>
          <Input value={l.teacher} onChange={(e) => set('teacher', e.target.value)} />
        </Field>
        <Field label={t('room')}>
          <Input value={l.room} onChange={(e) => set('room', e.target.value)} />
        </Field>
        <Field label={t('color')}>
          <div className="flex items-center gap-2">
            <input type="color" className="h-10 w-12 rounded border border-stone-200" value={subjectColor(l)} onChange={(e) => set('color', e.target.value)} />
            {l.color && (
              <Button size="sm" variant="ghost" onClick={() => set('color', '')}>
                {t('color_auto')}
              </Button>
            )}
          </div>
        </Field>
        {abMode && (
          <Field label={t('week')}>
            <Select value={l.week} onChange={(e) => set('week', e.target.value as LessonWeek)}>
              <option value="all">{t('week_all')}</option>
              <option value="a">{t('week_a')}</option>
              <option value="b">{t('week_b')}</option>
            </Select>
          </Field>
        )}
      </form>
    </Modal>
  );
};
