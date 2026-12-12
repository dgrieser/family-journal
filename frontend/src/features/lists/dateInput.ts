import { familyTimeZone } from '../../lib/format';

/**
 * Value for a datetime-local input ("YYYY-MM-DDTHH:MM") of an ISO time in the family
 * timezone. The backend reads such local values in the family timezone again.
 */
export const toLocalInput = (iso?: string | null): string => {
  if (!iso) return '';
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone: familyTimeZone(),
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  }).formatToParts(new Date(iso));
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? '';
  return `${get('year')}-${get('month')}-${get('day')}T${get('hour')}:${get('minute')}`;
};
