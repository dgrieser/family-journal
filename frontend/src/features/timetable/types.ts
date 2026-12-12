export type WeekMode = 'none' | 'ab';
export type LessonWeek = 'all' | 'a' | 'b';

/** Weekly lesson; weekday 1 = Monday … 7 = Sunday, times HH:MM in the family timezone. */
export interface Lesson {
  id?: number;
  weekday: number;
  period: number | null;
  starts: string;
  ends: string;
  subject: string;
  subject_long: string;
  teacher: string;
  room: string;
  color: string;
  week: LessonWeek;
}

export interface Timetable {
  id: number;
  person_id: number;
  person_name: string;
  name: string;
  valid_from: string | null;
  valid_to: string | null;
  week_mode: WeekMode;
  ab_reference_monday: string | null;
  lessons: Lesson[];
}

export interface TimetableInput {
  person_id: number;
  name: string;
  valid_from: string | null;
  valid_to: string | null;
  week_mode: WeekMode;
  ab_reference_monday: string | null;
  lessons: Lesson[];
}

export interface ImportPreview {
  source: 'webuntis_json' | 'webuntis_ics' | 'image';
  name: string;
  week_mode: WeekMode;
  ab_reference_monday: string | null;
  lessons: Lesson[];
  weeks: number;
  skipped: number;
}

export interface TodayEntry {
  child: { id: number; name: string };
  timetable_id: number;
  week: 'a' | 'b' | null;
  lessons: Lesson[];
}
