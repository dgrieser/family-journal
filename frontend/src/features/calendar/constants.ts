import type { TFunction } from 'i18next';
import type { Occurrence } from './types';

export const CATEGORIES = ['appointment', 'medical', 'therapy', 'school', 'care', 'handover', 'birthday', 'vacation', 'other'] as const;

export const CATEGORY_COLORS: Record<string, string> = {
  appointment: '#7c3aed',
  medical: '#dc2626',
  therapy: '#db2777',
  school: '#2563eb',
  care: '#059669',
  handover: '#d97706',
  birthday: '#ea580c',
  vacation: '#0891b2',
  other: '#57534e',
};

export const PALETTE = ['#7c3aed', '#2563eb', '#0891b2', '#059669', '#65a30d', '#d97706', '#ea580c', '#dc2626', '#db2777', '#57534e'];

export const REMINDER_PRESETS = [0, 5, 15, 30, 60, 120, 1440, 2880, 10080];

export const eventColor = (o: Pick<Occurrence, 'color' | 'category' | 'source'>) =>
  o.color || (o.category && CATEGORY_COLORS[o.category]) || (o.source === 'external' ? '#78716c' : '#7c3aed');

/** Label of a category key; unknown (imported or custom) categories are shown as they are. */
export const categoryLabel = (t: TFunction, c: string) => ((CATEGORIES as readonly string[]).includes(c) ? t(`category_${c}`) : c);

/** "15 Minuten vorher", "1 Tag vorher", "Zum Beginn". */
export const reminderLabel = (t: TFunction, minutes: number) => {
  if (minutes === 0) return t('reminder_at_start');
  if (minutes % 10080 === 0) return t('reminder_weeks', { count: minutes / 10080 });
  if (minutes % 1440 === 0) return t('reminder_days', { count: minutes / 1440 });
  if (minutes % 60 === 0) return t('reminder_hours', { count: minutes / 60 });
  return t('reminder_minutes', { count: minutes });
};

export const HOLIDAY_KEY = 'fj_calendar_holidays';
export const readBool = (key: string, fallback: boolean) => {
  try {
    const v = localStorage.getItem(key);
    return v === null ? fallback : v === '1';
  } catch {
    return fallback;
  }
};
export const writeBool = (key: string, v: boolean) => {
  try {
    localStorage.setItem(key, v ? '1' : '0');
  } catch {
    /* storage unavailable */
  }
};
