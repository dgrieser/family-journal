import api from '../../api';
import type {
  Appointment,
  AppointmentKind,
  Attempt,
  AttemptDefault,
  CampaignDetail,
  CampaignStatus,
  CampaignSummary,
  Channel,
  Contact,
  ContactInput,
  Entry,
  EntryStatus,
  ImportCommitRow,
  ImportResult,
  ImportRow,
  Outcome,
  QueueItem,
} from './types';

export interface CampaignInput {
  title: string;
  goal: string;
  person_id: number | null;
  status: CampaignStatus;
  followup_days_email: number;
  result_note: string;
}

export interface AttemptInput {
  occurred_at?: string;
  channel: Channel;
  direction?: 'outbound' | 'inbound';
  used_value?: string;
  outcome: Outcome;
  spoken_with?: string;
  duration_minutes?: number | null;
  notes?: string;
  new_status?: EntryStatus | '';
  /** Omit for the server default, null for "no next action". */
  next_action_at?: string | null;
}

export interface EntryUpdate {
  status?: EntryStatus;
  priority?: number;
  note?: string;
  next_action_at?: string | null;
  waitlist_position?: number | null;
  waitlist_estimate?: string;
}

export interface AppointmentInput {
  date: string;
  time: string;
  duration_minutes: number;
  location: string;
  kind: AppointmentKind;
  notes: string;
  attempt_id?: number | null;
  finish_campaign?: boolean;
  result_note?: string;
}

const data = <T>(p: Promise<{ data: T }>) => p.then((r) => r.data);

export const campaignsApi = {
  list: (filter: 'active' | 'archived' | 'all') => data(api.get<CampaignSummary[]>('/campaigns', { params: { filter } })),
  get: (id: number) => data(api.get<CampaignDetail>(`/campaigns/${id}`)),
  create: (input: CampaignInput) => data(api.post<CampaignDetail>('/campaigns', input)),
  update: (id: number, input: CampaignInput) => data(api.put<CampaignDetail>(`/campaigns/${id}`, input)),
  remove: (id: number) => api.delete(`/campaigns/${id}`),
  queue: (id: number) => data(api.get<QueueItem[]>(`/campaigns/${id}/queue`)),
  crossQueue: () => data(api.get<QueueItem[]>('/campaigns/queue')),
  attempts: (id: number) => data(api.get<Attempt[]>(`/campaigns/${id}/attempts`)),
  addEntries: (id: number, body: { contact_ids?: number[]; contact?: ContactInput; priority?: number }) =>
    data(api.post<Entry[]>(`/campaigns/${id}/entries`, body)),
  updateEntry: (entryId: number, body: EntryUpdate) => data(api.put<Entry>(`/campaign-entries/${entryId}`, body)),
  removeEntry: (entryId: number) => api.delete(`/campaign-entries/${entryId}`),
  entryAttempts: (entryId: number) => data(api.get<Attempt[]>(`/campaign-entries/${entryId}/attempts`)),
  attemptDefaults: (entryId: number) => data(api.get<Record<Outcome, AttemptDefault>>(`/campaign-entries/${entryId}/attempt-defaults`)),
  logAttempt: (entryId: number, body: AttemptInput) => data(api.post<{ attempt: Attempt; entry: Entry }>(`/campaign-entries/${entryId}/attempts`, body)),
  updateAttempt: (id: number, body: AttemptInput) => data(api.put<Attempt>(`/contact-attempts/${id}`, body)),
  removeAttempt: (id: number) => api.delete(`/contact-attempts/${id}`),
  createAppointment: (entryId: number, body: AppointmentInput) => data(api.post<Appointment>(`/campaign-entries/${entryId}/appointments`, body)),
  removeAppointment: (id: number) => api.delete(`/campaign-appointments/${id}`),
};

export const contactsApi = {
  list: (params: { search?: string; kind?: string }) => data(api.get<Contact[]>('/contacts', { params })),
  get: (id: number) => data(api.get<Contact>(`/contacts/${id}`)),
  create: (input: ContactInput) => data(api.post<Contact>('/contacts', input)),
  update: (id: number, input: ContactInput) => data(api.put<Contact>(`/contacts/${id}`, input)),
  remove: (id: number) => api.delete(`/contacts/${id}`),
  previewImport: (body: { csv?: string; rows?: ImportCommitRow[]; campaign_id?: number | null }) =>
    data(api.post<{ rows: ImportRow[] }>('/contacts/import', body, { params: { dry_run: 1 } })),
  commitImport: (body: { rows: ImportCommitRow[]; campaign_id?: number | null }) => data(api.post<ImportResult>('/contacts/import', body)),
};
