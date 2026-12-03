import api from '../../api';
import type { EditScope, EventDetail, EventInput, ExternalCalendar, Feed, FeedFilter, Holiday, Occurrence, PendingConfirmation } from './types';

export interface ListParams {
  from: string;
  to: string;
  persons?: number[];
  categories?: string[];
}

const join = (v?: (string | number)[]) => (v && v.length ? v.join(',') : undefined);

export const calendarApi = {
  list: (p: ListParams) =>
    api.get<Occurrence[]>('/events', { params: { from: p.from, to: p.to, persons: join(p.persons), categories: join(p.categories) } }).then((r) => r.data),
  get: (id: number) => api.get<EventDetail>(`/events/${id}`).then((r) => r.data),
  create: (input: EventInput) => api.post<EventDetail>('/events', input).then((r) => r.data),
  update: (id: number, input: EventInput) => api.put<EventDetail>(`/events/${id}`, input).then((r) => r.data),
  remove: (id: number, scope?: EditScope, occurrenceStart?: string) =>
    api.delete(`/events/${id}`, { params: { scope, occurrence_start: occurrenceStart } }),
  requestConfirmations: (id: number, userIds: number[]) => api.post<EventDetail>(`/events/${id}/confirmations`, { user_ids: userIds }).then((r) => r.data),
  respond: (id: number, status: 'accepted' | 'declined', comment: string | null) =>
    api.put<EventDetail>(`/events/${id}/confirmations/me`, { status, comment }).then((r) => r.data),
  withdraw: (id: number, userId: number) => api.delete(`/events/${id}/confirmations/${userId}`),
  pending: () => api.get<PendingConfirmation[]>('/events/confirmations/pending').then((r) => r.data),
  uploadAttachment: (id: number, file: File) => {
    const form = new FormData();
    form.append('file', file);
    return api.post(`/events/${id}/attachments`, form);
  },
  deleteAttachment: (id: number, fileId: number) => api.delete(`/events/${id}/attachments/${fileId}`),
  holidays: (from: string, to: string) => api.get<Holiday[]>('/holidays', { params: { from, to } }).then((r) => r.data),
  importFile: (file: File) => {
    const form = new FormData();
    form.append('file', file);
    return api.post<{ imported: number; skipped: number }>('/events/import', form).then((r) => r.data);
  },
  feeds: () => api.get<Feed[]>('/calendar/feeds').then((r) => r.data),
  createFeed: (name: string, filter: FeedFilter) => api.post<{ feed: Feed; url: string }>('/calendar/feeds', { name, ...filter }).then((r) => r.data),
  rotateFeed: (id: number) => api.post<{ feed: Feed; url: string }>(`/calendar/feeds/${id}/rotate`).then((r) => r.data),
  deleteFeed: (id: number) => api.delete(`/calendar/feeds/${id}`),
  externals: () => api.get<ExternalCalendar[]>('/calendar/external').then((r) => r.data),
  createExternal: (body: { name: string; url: string; color: string | null; visibility: 'family' | 'private' }) =>
    api.post<ExternalCalendar>('/calendar/external', body).then((r) => r.data),
  syncExternal: (id: number) => api.post<ExternalCalendar>(`/calendar/external/${id}/sync`).then((r) => r.data),
  deleteExternal: (id: number) => api.delete(`/calendar/external/${id}`),
};
