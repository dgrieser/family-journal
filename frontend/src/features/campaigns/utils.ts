import { familyTimeZone, formatDayShort, formatTime } from '../../lib/format';
import type { Contact, ContactInput, EntryStatus, Hours, CampaignStatus } from './types';
import { emptyContact } from './types';

type Tone = 'stone' | 'violet' | 'green' | 'amber' | 'red' | 'blue' | 'sky';

export const entryStatusTone: Record<EntryStatus, Tone> = {
  open: 'stone',
  no_answer: 'amber',
  callback: 'blue',
  awaiting_reply: 'sky',
  waitlist: 'violet',
  appointment: 'green',
  declined: 'red',
  not_suitable: 'red',
};

export const campaignStatusTone: Record<CampaignStatus, Tone> = {
  active: 'green',
  paused: 'amber',
  done: 'blue',
  cancelled: 'stone',
};

/** Offset (ms) of the family timezone from UTC at the given instant. */
const tzOffset = (utcMs: number, timeZone: string) => {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone,
    hourCycle: 'h23',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).formatToParts(new Date(utcMs));
  const get = (type: string) => Number(parts.find((p) => p.type === type)?.value);
  const asUtc = Date.UTC(get('year'), get('month') - 1, get('day'), get('hour'), get('minute'), get('second'));
  return asUtc - utcMs;
};

/** "YYYY-MM-DDTHH:MM" (wall clock in the family timezone) -> ISO string in UTC. */
export const localInputToIso = (value: string): string | null => {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(value);
  if (!m) return null;
  const tz = familyTimeZone();
  const guess = Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]), Number(m[4]), Number(m[5]));
  let utc = guess - tzOffset(guess, tz);
  utc = guess - tzOffset(utc, tz);
  return new Date(utc).toISOString();
};

/** ISO string -> "YYYY-MM-DDTHH:MM" in the family timezone (for datetime-local inputs). */
export const isoToLocalInput = (iso: string | null | undefined): string => {
  if (!iso) return '';
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone: familyTimeZone(),
    hourCycle: 'h23',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).formatToParts(new Date(iso));
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? '';
  return `${get('year')}-${get('month')}-${get('day')}T${get('hour')}:${get('minute')}`;
};

/** Current time in ms (wrapped so event handlers do not read the clock during render). */
export const nowMs = () => Date.now();

/** Is the instant today in the family timezone? */
export const isToday = (iso: string) => isoToLocalInput(iso).slice(0, 10) === isoToLocalInput(new Date().toISOString()).slice(0, 10);

/** "Di., 1. Dez. 08:00" or "<today> 14:00". */
export const whenText = (iso: string, today: string) => (isToday(iso) ? `${today} ${formatTime(iso)}` : `${formatDayShort(iso)} ${formatTime(iso)}`);

export const primaryPhone = (c: Pick<Contact, 'phones'>) => c.phones.find((p) => p.is_primary)?.number ?? c.phones[0]?.number ?? '';

/** tel: link; keeps + and digits only. */
/** tel: link; drops the national trunk "(0)" after a country code (+49 (0)30 dials +4930). */
export const telHref = (number: string) => {
  const dial = number.replace(/^\s*((?:\+|00)[1-9]\d{0,2})[\s./-]*\(0\)/, '$1');
  return `tel:${dial.replace(/[^\d+]/g, '')}`;
};

export const mailtoHref = (email: string, subject: string, body: string) =>
  `mailto:${encodeURIComponent(email)}?subject=${encodeURIComponent(subject)}&body=${encodeURIComponent(body)}`;

export const addressLine = (c: Pick<ContactInput, 'street' | 'postal_code' | 'city'>) =>
  [c.street, [c.postal_code, c.city].filter(Boolean).join(' ')].filter(Boolean).join(', ');

export const mapsHref = (c: Pick<ContactInput, 'street' | 'postal_code' | 'city' | 'name'>) =>
  `https://www.google.com/maps/search/?api=1&query=${encodeURIComponent([c.name, addressLine(c)].filter(Boolean).join(', '))}`;

export const websiteHref = (url: string) => (/^https?:\/\//i.test(url) ? url : `https://${url}`);

export const websiteLabel = (url: string) => url.replace(/^https?:\/\/(www\.)?/i, '').replace(/\/$/, '');

/**
 * Groups hour rows to compact text, e.g. "Mo–Fr 08:00–10:00, Di 14:00–16:00".
 * dayNames: short names for weekdays 1..7.
 */
export const summarizeHours = (hours: Hours[], kind: Hours['kind'], dayNames: string[]): string => {
  const rows = hours.filter((h) => h.kind === kind);
  if (rows.length === 0) return '';
  const byDay = new Map<number, string>();
  for (let d = 1; d <= 7; d++) {
    const ranges = rows
      .filter((h) => h.weekday === d)
      .map((h) => `${h.opens}–${h.closes}`)
      .sort();
    if (ranges.length) byDay.set(d, ranges.join(', '));
  }
  const groups: { from: number; to: number; text: string }[] = [];
  for (const [day, text] of byDay) {
    const last = groups[groups.length - 1];
    if (last && last.text === text && last.to === day - 1) last.to = day;
    else groups.push({ from: day, to: day, text });
  }
  return groups
    .map((g) => {
      const days = g.from === g.to ? dayNames[g.from - 1] : `${dayNames[g.from - 1]}–${dayNames[g.to - 1]}`;
      return `${days} ${g.text}`;
    })
    .join(' · ');
};

const urlRe = /^(https?:\/\/)?(www\.)?[\w-]+(\.[\w-]+)+(\/\S*)?$/i;
const phoneRe = /^[+(]?[\d][\d\s()/.-]{4,}$/;
const emailRe = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const plzCityRe = /(\d{4,5})\s+(.+)$/;

/**
 * Parses a pasted list, one contact per line: "Name; Telefon; Website; Adresse".
 * Fields may come in any order after the name; they are recognised by their form
 * (phone, URL, email, "Street 1, 12345 City"). Separators: ";", tab or "|".
 */
export const parsePasteList = (text: string): ContactInput[] => {
  const out: ContactInput[] = [];
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line) continue;
    const fields = line
      .split(/[;\t|]/)
      .map((f) => f.trim())
      .filter(Boolean);
    if (fields.length === 0) continue;
    const c = emptyContact();
    c.phones = [];
    c.name = fields[0];
    const rest: string[] = [];
    for (const f of fields.slice(1)) {
      if (emailRe.test(f)) c.emails.push({ label: '', email: f });
      else if (phoneRe.test(f)) c.phones.push({ label: '', number: f, is_primary: c.phones.length === 0 });
      else if (urlRe.test(f) && !c.website) c.website = f;
      else rest.push(f);
    }
    if (rest.length) {
      const address = rest.join(', ');
      const m = plzCityRe.exec(address);
      if (m) {
        c.postal_code = m[1];
        c.city = m[2].trim();
        c.street = address.slice(0, m.index).replace(/[,\s]+$/, '');
      } else {
        c.street = address;
      }
    }
    out.push(c);
  }
  return out;
};
