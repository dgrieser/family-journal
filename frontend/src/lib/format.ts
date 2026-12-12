import i18n from '../i18n';
import { useAuthStore } from '../store';

/** Family timezone (IANA), falls back to the browser timezone. */
export const familyTimeZone = (): string => useAuthStore.getState().user?.family?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone;

/** Family currency (ISO 4217). */
export const familyCurrency = (): string => useAuthStore.getState().user?.family?.currency || 'EUR';

const locale = () => (i18n.language === 'en' ? 'en-GB' : 'de-DE');

const toDate = (v: string | Date) => (typeof v === 'string' ? new Date(v) : v);

/** 30.11.2026 */
export const formatDate = (v: string | Date, opts: Intl.DateTimeFormatOptions = {}) =>
  new Intl.DateTimeFormat(locale(), { day: '2-digit', month: '2-digit', year: 'numeric', timeZone: familyTimeZone(), ...opts }).format(toDate(v));

/** Formats a date-only value (YYYY-MM-DD) as is, without timezone conversion. */
export const formatDateOnly = (iso: string) =>
  new Intl.DateTimeFormat(locale(), { day: '2-digit', month: '2-digit', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${iso.slice(0, 10)}T00:00:00Z`));

/** 30.11.2026, 14:05 */
export const formatDateTime = (v: string | Date) =>
  new Intl.DateTimeFormat(locale(), { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', timeZone: familyTimeZone() }).format(toDate(v));

/** 14:05 */
export const formatTime = (v: string | Date) =>
  new Intl.DateTimeFormat(locale(), { hour: '2-digit', minute: '2-digit', timeZone: familyTimeZone() }).format(toDate(v));

/** Mo., 30. Nov. */
export const formatDayShort = (v: string | Date) =>
  new Intl.DateTimeFormat(locale(), { weekday: 'short', day: 'numeric', month: 'short', timeZone: familyTimeZone() }).format(toDate(v));

/** 12,50 € from cents. */
export const formatMoney = (cents: number, currency = familyCurrency()) =>
  new Intl.NumberFormat(locale(), { style: 'currency', currency }).format(cents / 100);

/** "vor 3 Tagen" / "in 2 hours" */
export const formatRelative = (v: string | Date) => {
  const diff = toDate(v).getTime() - Date.now();
  const rtf = new Intl.RelativeTimeFormat(locale(), { numeric: 'auto' });
  const abs = Math.abs(diff);
  const min = 60_000;
  const hour = 60 * min;
  const day = 24 * hour;
  if (abs < hour) return rtf.format(Math.round(diff / min), 'minute');
  if (abs < day) return rtf.format(Math.round(diff / hour), 'hour');
  if (abs < 30 * day) return rtf.format(Math.round(diff / day), 'day');
  return formatDate(v);
};

/** YYYY-MM-DD of a date in the family timezone. Built from parts: the en-CA pattern
 * is not the same in every browser (some give 2026/12/01). */
export const isoDate = (v: string | Date) => {
  const parts = new Intl.DateTimeFormat('en', { timeZone: familyTimeZone(), year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(toDate(v));
  const values = Object.fromEntries(parts.map(({ type, value }) => [type, value]));
  return `${values.year.padStart(4, '0')}-${values.month}-${values.day}`;
};

/** Today's date (YYYY-MM-DD) in the family timezone. */
export const todayISO = () => isoDate(new Date());

/** Human file size. */
export const formatBytes = (n: number) => {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
};
