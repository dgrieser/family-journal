import api from '../../api';
import type { BookContact, ChildRecord, ChildSummary, ProfileView, RecordPayload, ChildProfile, RecordType } from './types';

export const childrenApi = {
  list: () => api.get<ChildSummary[]>('/children').then((r) => r.data),
  profile: (id: number) => api.get<ProfileView>(`/children/${id}/profile`).then((r) => r.data),
  saveProfile: (id: number, p: ChildProfile) => api.put<ProfileView>(`/children/${id}/profile`, p).then((r) => r.data),
  records: (id: number, type?: RecordType) => api.get<ChildRecord[]>(`/children/${id}/records`, { params: type ? { type } : {} }).then((r) => r.data),
  createRecord: (id: number, p: RecordPayload) => api.post<{ record: ChildRecord; post_id?: number }>(`/children/${id}/records`, p).then((r) => r.data),
  updateRecord: (recordId: number, p: RecordPayload) => api.put<ChildRecord>(`/child-records/${recordId}`, p).then((r) => r.data),
  deleteRecord: (recordId: number) => api.delete(`/child-records/${recordId}`),
  /** Contact book search; the contact book is a separate feature and may be missing. */
  searchContacts: (search: string) => api.get<BookContact[] | { items: BookContact[] }>('/contacts', { params: { search } }).then((r) => (Array.isArray(r.data) ? r.data : r.data.items ?? [])),
};

/** Full years since birth (YYYY-MM-DD) or null. */
export const ageOf = (birth: string | null): number | null => {
  if (!birth) return null;
  const [y, m, d] = birth.split('-').map(Number);
  const now = new Date();
  let age = now.getFullYear() - y;
  if (now.getMonth() + 1 < m || (now.getMonth() + 1 === m && now.getDate() < d)) age--;
  return age >= 0 ? age : null;
};

/** Formats a YYYY-MM-DD date without timezone shifts. */
export const formatPlainDate = (v: string | null | undefined, lang: string) => {
  if (!v) return '';
  const [y, m, d] = v.split('-');
  return lang === 'en' ? `${y}-${m}-${d}` : `${d}.${m}.${y}`;
};

/** Primary phone number of a contact book entry. */
export const primaryPhone = (c: BookContact) => (c.phones ?? []).find((p) => p.is_primary)?.number ?? c.phones?.[0]?.number ?? '';

/** One-line summary of a record for lists. */
export const recordSummary = (r: ChildRecord, t: (k: string) => string, lang: string): { title: string; detail: string } => {
  const d = r.data;
  const s = (k: string) => (d[k] === undefined || d[k] === null ? '' : String(d[k]));
  const date = (k: string) => formatPlainDate(s(k), lang);
  const join = (...parts: string[]) => parts.filter(Boolean).join(' · ');
  switch (r.type) {
    case 'diagnosis':
      return { title: join(s('name'), s('icd10')), detail: join(date('diagnosed_on'), s('by')) };
    case 'medication':
      return { title: join(s('name'), s('dose')), detail: join(s('schedule'), [date('since'), date('until')].filter(Boolean).join(' – '), s('prescribed_by')) };
    case 'allergy':
      return { title: s('name'), detail: join(s('severity') ? t(`severity.${s('severity')}`) : '', s('reaction')) };
    case 'vaccination':
      return { title: s('name'), detail: join(date('date'), s('batch')) };
    case 'emergency_contact':
      return { title: s('name'), detail: join(s('relation'), s('phone')) };
    case 'doctor':
      return { title: s('name'), detail: join(s('specialty'), s('phone')) };
    case 'therapy':
      return { title: s('name'), detail: join(s('provider'), s('frequency'), [date('since'), date('until')].filter(Boolean).join(' – ')) };
    default:
      return { title: date('date'), detail: '' };
  }
};
