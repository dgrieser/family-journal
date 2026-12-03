import { familyTimeZone } from '../../lib/format';

/** "YYYY-MM-DDTHH:MM" of a moment in the family timezone (value of a datetime-local input). */
export const toLocalInput = (v: string | Date = new Date()) => {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone: familyTimeZone(),
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  }).formatToParts(typeof v === 'string' ? new Date(v) : v);
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? '';
  return `${get('year')}-${get('month')}-${get('day')}T${get('hour')}:${get('minute')}`;
};
