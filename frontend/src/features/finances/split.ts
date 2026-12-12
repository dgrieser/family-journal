import type { FamilyMember } from '../../types';
import type { Category, Share, SplitMode } from './types';

export interface SplitValue {
  mode: SplitMode;
  /** Percent text per user ID (custom mode). */
  percent: Record<number, string>;
}

/** Percent strings from basis points. */
export const percentFromShares = (shares: Share[]): Record<number, string> =>
  Object.fromEntries(shares.map((s) => [s.user_id, String(s.basis_points / 100)]));

/** Basis points from the editor; null when a value is not a number. */
export const sharesFromPercent = (percent: Record<number, string>, members: FamilyMember[]): Share[] | null => {
  const out: Share[] = [];
  for (const m of members) {
    const raw = (percent[m.user_id] ?? '').trim().replace(',', '.');
    const v = raw === '' ? 0 : Number(raw);
    if (!Number.isFinite(v) || v < 0) return null;
    out.push({ user_id: m.user_id, basis_points: Math.round(v * 100) });
  }
  return out;
};

/**
 * The split a new expense or plan starts with for a category: its default split
 * when all its shares belong to current members (same rule as the server), else
 * an equal split.
 */
export const categoryDefaultSplit = (categories: Category[], categoryId: number | null, members: FamilyMember[]): SplitValue => {
  const shares = categories.find((c) => c.id === categoryId)?.default_shares;
  if (shares?.length && shares.every((s) => members.some((m) => m.user_id === s.user_id))) {
    return { mode: 'custom', percent: percentFromShares(shares) };
  }
  return { mode: 'equal', percent: {} };
};
