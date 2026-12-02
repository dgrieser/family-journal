import { wallDate, weekdayOf } from './time';

export type Freq = 'none' | 'DAILY' | 'WEEKLY' | 'MONTHLY' | 'YEARLY';
export type RepeatEnd = 'never' | 'until' | 'count';

/** Series editor state. */
export interface Repeat {
  freq: Freq;
  interval: number;
  byday: string[];
  end: RepeatEnd;
  until: string;
  count: number;
  /** The stored rule uses parts the editor cannot show; it is kept unless the user changes the series. */
  custom: string | null;
  /**
   * The stored rule as loaded. It is sent back unchanged until a recurrence control is
   * touched, so exact values the editor cannot show (for example an UNTIL one second
   * before a split occurrence) survive unrelated edits.
   */
  original: string | null;
}

export const WEEKDAYS = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU'] as const;
const JS_TO_RRULE = ['SU', 'MO', 'TU', 'WE', 'TH', 'FR', 'SA'];

export const weekdayCode = (date: string) => JS_TO_RRULE[weekdayOf(date)];

export const emptyRepeat = (startDate: string): Repeat => ({ freq: 'none', interval: 1, byday: [weekdayCode(startDate)], end: 'never', until: '', count: 10, custom: null, original: null });

const KNOWN = new Set(['FREQ', 'INTERVAL', 'BYDAY', 'UNTIL', 'COUNT', 'WKST']);

/** UNTIL value (date or UTC date-time) as "YYYY-MM-DD" in the family timezone. */
const untilToDate = (v: string) => {
  if (/^\d{8}$/.test(v)) return `${v.slice(0, 4)}-${v.slice(4, 6)}-${v.slice(6, 8)}`;
  const m = /^(\d{4})(\d{2})(\d{2})T(\d{2})(\d{2})(\d{2})Z$/.exec(v);
  if (!m) return '';
  return wallDate(`${m[1]}-${m[2]}-${m[3]}T${m[4]}:${m[5]}:${m[6]}Z`);
};

export const parseRRule = (rrule: string | null, startDate: string): Repeat => {
  const r = emptyRepeat(startDate);
  if (!rrule) return r;
  r.original = rrule;
  const parts = Object.fromEntries(
    rrule
      .replace(/^RRULE:/, '')
      .split(';')
      .map((p) => p.split('=') as [string, string]),
  );
  const freq = parts.FREQ as Freq;
  if (!['DAILY', 'WEEKLY', 'MONTHLY', 'YEARLY'].includes(freq)) return { ...r, custom: rrule };
  r.freq = freq;
  r.interval = Number(parts.INTERVAL || 1);
  if (parts.BYDAY) {
    const days = parts.BYDAY.split(',');
    if (freq !== 'WEEKLY' || days.some((d: string) => !WEEKDAYS.includes(d as (typeof WEEKDAYS)[number]))) r.custom = rrule;
    else r.byday = days;
  }
  if (parts.UNTIL) {
    r.end = 'until';
    r.until = untilToDate(parts.UNTIL);
  } else if (parts.COUNT) {
    r.end = 'count';
    r.count = Number(parts.COUNT);
  }
  if (Object.keys(parts).some((k) => !KNOWN.has(k))) r.custom = rrule;
  // The editor always writes the default week start (Monday); keep other week starts as they are.
  if (parts.WKST && parts.WKST !== 'MO') r.custom = rrule;
  return r;
};

/** RRULE for the API ("" = no series). A rebuilt UNTIL is a date; the server reads it as the end of that day. */
export const buildRRule = (r: Repeat): string => {
  if (r.custom) return r.custom;
  if (r.original !== null) return r.original;
  if (r.freq === 'none') return '';
  const parts = [`FREQ=${r.freq}`];
  if (r.interval > 1) parts.push(`INTERVAL=${Math.min(Math.max(1, Math.round(r.interval)), 1000)}`);
  if (r.freq === 'WEEKLY' && r.byday.length > 0) parts.push(`BYDAY=${WEEKDAYS.filter((d) => r.byday.includes(d)).join(',')}`);
  if (r.end === 'until' && r.until) parts.push(`UNTIL=${r.until.replace(/-/g, '')}`);
  if (r.end === 'count' && r.count > 0) parts.push(`COUNT=${Math.min(Math.round(r.count), 5000)}`);
  return parts.join(';');
};

/** After moving a weekly series occurrence to another weekday, its BYDAY values shift by
 * the same number of days (MO,WE moved Monday to Tuesday becomes TU,TH). Other
 * frequencies (e.g. monthly on a weekday) stay as they are. */
export const shiftWeekday = (rrule: string, fromDate: string, toDate: string) => {
  if (!/(^|;)FREQ=WEEKLY(;|$)/i.test(rrule)) return rrule;
  const match = /(?:^|;)BYDAY=([A-Z]{2}(?:,[A-Z]{2})*)(?=;|$)/.exec(rrule);
  if (!match) return rrule;
  const days = match[1].split(',');
  if (!days.includes(weekdayCode(fromDate)) || days.some((day) => !JS_TO_RRULE.includes(day))) return rrule;
  const delta = weekdayOf(toDate) - weekdayOf(fromDate);
  const shifted = days.map((day) => JS_TO_RRULE[(JS_TO_RRULE.indexOf(day) + delta + 7) % 7]);
  return rrule.replace(`BYDAY=${match[1]}`, `BYDAY=${WEEKDAYS.filter((d) => shifted.includes(d)).join(',')}`);
};
