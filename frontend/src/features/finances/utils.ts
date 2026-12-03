import type { TFunction } from 'i18next';
import type { FamilyMember } from '../../types';

/** Translated category name: default categories by key, custom ones by name. */
export const categoryLabel = (t: TFunction, key: string | null | undefined, name: string | null | undefined) =>
  key ? t(`cat_${key}`, { defaultValue: name ?? key }) : (name ?? '');

/** Owners and parents share the costs. */
export const splitMembers = (members: FamilyMember[]) => members.filter((m) => m.role === 'owner' || m.role === 'parent');

/** "12,50" / "12.5" -> 1250 cents; NaN when invalid. */
export const parseAmount = (v: string): number => {
  const s = v.trim().replace(/\s/g, '');
  if (!s) return NaN;
  const normalized = s.includes(',') ? s.replace(/\./g, '').replace(',', '.') : s;
  if (!/^\d+(\.\d{0,2})?$/.test(normalized)) return NaN;
  return Math.round(parseFloat(normalized) * 100);
};

/** 1250 -> "12,50" (de) or "12.50" (en) for inputs. */
export const amountInput = (cents: number, lang: string) => {
  const s = (cents / 100).toFixed(2);
  return lang === 'en' ? s : s.replace('.', ',');
};
