import api from '../../api';
import type { ImportPreview, Lesson, Timetable, TimetableInput, TodayEntry } from './types';

const upload = (path: string, file: File) => {
  const fd = new FormData();
  fd.append('file', file);
  return api.post<ImportPreview>(path, fd).then((r) => r.data);
};

export const timetableApi = {
  list: (personId?: number) => api.get<Timetable[]>('/timetables', { params: personId ? { person_id: personId } : {} }).then((r) => r.data),
  create: (body: TimetableInput) => api.post<Timetable>('/timetables', body).then((r) => r.data),
  update: (id: number, body: TimetableInput) => api.put<Timetable>(`/timetables/${id}`, body).then((r) => r.data),
  remove: (id: number) => api.delete(`/timetables/${id}`),
  today: () => api.get<TodayEntry[]>('/timetables/today').then((r) => r.data),
  importWebUntis: (file: File) => upload('/timetables/import/webuntis', file),
  importImage: (file: File) => upload('/timetables/import/image', file),
};

export const toInput = (t: Timetable, lessons: Lesson[] = t.lessons): TimetableInput => ({
  person_id: t.person_id,
  name: t.name,
  valid_from: t.valid_from,
  valid_to: t.valid_to,
  week_mode: t.week_mode,
  ab_reference_monday: t.ab_reference_monday,
  lessons,
});

export const emptyLesson = (weekday = 1, starts = '08:00', ends = '08:45', period: number | null = null): Lesson => ({
  weekday,
  period,
  starts,
  ends,
  subject: '',
  subject_long: '',
  teacher: '',
  room: '',
  color: '',
  week: 'all',
});

const PALETTE = ['#7c3aed', '#2563eb', '#0891b2', '#059669', '#65a30d', '#ca8a04', '#ea580c', '#dc2626', '#db2777', '#9333ea', '#4f46e5', '#0d9488'];

/** Lesson color: the stored one or a stable color per subject. */
export const subjectColor = (l: Pick<Lesson, 'color' | 'subject'>) => {
  if (l.color) return l.color;
  let h = 0;
  for (const ch of l.subject.toUpperCase()) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return PALETTE[h % PALETTE.length];
};

/** Is the timetable valid on the ISO date? */
export const validOn = (t: Timetable, day: string) => (!t.valid_from || t.valid_from <= day) && (!t.valid_to || t.valid_to >= day);

/** "a" or "b" for the week of the date (same rule as the server). */
export const weekOf = (t: Timetable, day: string): 'a' | 'b' | null => {
  if (t.week_mode !== 'ab') return null;
  const monday = (iso: string) => {
    const d = new Date(`${iso}T00:00:00Z`);
    const wd = d.getUTCDay() || 7;
    d.setUTCDate(d.getUTCDate() - wd + 1);
    return d;
  };
  const m = monday(day);
  if (t.ab_reference_monday) {
    const weeks = Math.round((m.getTime() - monday(t.ab_reference_monday).getTime()) / (7 * 86400000));
    return Math.abs(weeks) % 2 === 0 ? 'a' : 'b';
  }
  // ISO week number parity: odd weeks are A weeks.
  const thursday = new Date(m);
  thursday.setUTCDate(m.getUTCDate() + 3);
  const yearStart = Date.UTC(thursday.getUTCFullYear(), 0, 1);
  const week = Math.ceil(((thursday.getTime() - yearStart) / 86400000 + 1) / 7);
  return week % 2 === 1 ? 'a' : 'b';
};
