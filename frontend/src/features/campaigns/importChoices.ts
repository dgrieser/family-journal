import type { ImportCommitRow, ImportRow } from './types';

/** What to do with one import row: create a new contact, reuse an existing one or skip it. */
export type ImportChoice = { action: 'create' } | { action: 'existing'; contactId: number } | { action: 'skip' };

/** Default: rows with errors are skipped, phone/website duplicates reuse the contact. */
export const defaultChoices = (rows: ImportRow[]): Record<number, ImportChoice> => {
  const out: Record<number, ImportChoice> = {};
  for (const r of rows) {
    const strong = r.duplicates.find((d) => d.contact_id && d.reason !== 'name');
    const earlier = r.duplicates.find((d) => d.line && d.reason !== 'name');
    if (r.errors.length) out[r.line] = { action: 'skip' };
    else if (strong?.contact_id) out[r.line] = { action: 'existing', contactId: strong.contact_id };
    else if (earlier) out[r.line] = { action: 'skip' };
    else out[r.line] = { action: 'create' };
  }
  return out;
};

export const commitRows = (rows: ImportRow[], choices: Record<number, ImportChoice>): ImportCommitRow[] =>
  rows.map((r) => {
    const c = choices[r.line] ?? { action: 'create' };
    if (c.action === 'skip' || r.errors.length) return { contact: r.contact, skip: true };
    if (c.action === 'existing') return { contact: r.contact, existing_contact_id: c.contactId };
    return { contact: r.contact };
  });
