/**
 * Time handling for the calendar.
 *
 * The API speaks UTC (RFC 3339); events belong to the family timezone, which can differ
 * from the browser timezone. FullCalendar without a timezone plugin only knows 'local'
 * and 'UTC', and 'local' would use the browser zone (wrong wall times when it differs,
 * and shifted times on the browser's DST gaps). So FullCalendar runs with
 * timeZone: 'UTC' as a floating clock: we pass naive wall-clock strings of the family
 * timezone, and the UTC fields of the Date objects FullCalendar hands back are family
 * wall-clock values. The API reads naive "YYYY-MM-DDTHH:mm" strings in the family
 * timezone, so they can be sent back unchanged.
 */
import { familyTimeZone } from '../../lib/format';

const pad = (n: number) => String(n).padStart(2, '0');

const partsFormatter = () =>
  new Intl.DateTimeFormat('en-CA', {
    timeZone: familyTimeZone(),
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  });

/** Naive wall-clock time "YYYY-MM-DDTHH:mm:ss" of an instant in the family timezone. */
export const toWall = (v: string | Date): string => {
  const d = typeof v === 'string' ? new Date(v) : v;
  const p: Record<string, string> = {};
  for (const part of partsFormatter().formatToParts(d)) p[part.type] = part.value;
  const hour = p.hour === '24' ? '00' : p.hour;
  return `${p.year}-${p.month}-${p.day}T${hour}:${p.minute}:${p.second}`;
};

/** "YYYY-MM-DD" of an instant in the family timezone. */
export const wallDate = (v: string | Date) => toWall(v).slice(0, 10);

/** "HH:mm" of an instant in the family timezone. */
export const wallTime = (v: string | Date) => toWall(v).slice(11, 16);

/** Naive "YYYY-MM-DDTHH:mm" from a FullCalendar date (UTC fields = family wall clock). */
export const fcToWall = (d: Date) =>
  `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}T${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}`;

/** "YYYY-MM-DD" from a FullCalendar date. */
export const fcToDate = (d: Date) => fcToWall(d).slice(0, 10);

/** Current family wall-clock time as a FullCalendar date. */
export const familyNow = () => new Date(`${toWall(new Date())}Z`);

/** Adds days to "YYYY-MM-DD". */
export const addDays = (date: string, days: number) => {
  const d = new Date(`${date}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
};

/** Weekday (0 = Sunday) of "YYYY-MM-DD". */
export const weekdayOf = (date: string) => new Date(`${date}T00:00:00Z`).getUTCDay();

/** Adds minutes to a naive "YYYY-MM-DDTHH:mm" (wall-clock arithmetic). */
export const addMinutes = (wall: string, minutes: number) => {
  const d = new Date(`${wall.slice(0, 16)}:00Z`);
  d.setUTCMinutes(d.getUTCMinutes() + minutes);
  return fcToWall(d);
};

/** Minutes between two naive wall-clock times. */
export const minutesBetween = (a: string, b: string) => Math.round((new Date(`${b.slice(0, 16)}:00Z`).getTime() - new Date(`${a.slice(0, 16)}:00Z`).getTime()) / 60000);
