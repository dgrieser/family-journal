export type ContactKind = 'practice' | 'doctor' | 'clinic' | 'therapist' | 'authority' | 'school' | 'other';
export const CONTACT_KINDS: ContactKind[] = ['practice', 'doctor', 'clinic', 'therapist', 'authority', 'school', 'other'];

export type CampaignStatus = 'active' | 'paused' | 'done' | 'cancelled';
export const CAMPAIGN_STATUSES: CampaignStatus[] = ['active', 'paused', 'done', 'cancelled'];

export type EntryStatus = 'open' | 'no_answer' | 'callback' | 'awaiting_reply' | 'waitlist' | 'appointment' | 'declined' | 'not_suitable';
export const ENTRY_STATUSES: EntryStatus[] = ['open', 'no_answer', 'callback', 'awaiting_reply', 'waitlist', 'appointment', 'declined', 'not_suitable'];

export type Channel = 'phone' | 'email' | 'letter' | 'fax' | 'web_form' | 'in_person' | 'other';
export const CHANNELS: Channel[] = ['phone', 'email', 'letter', 'fax', 'web_form', 'in_person', 'other'];

export type Outcome = 'reached' | 'no_answer' | 'busy' | 'voicemail_left' | 'line_closed' | 'wrong_number' | 'sent' | 'reply_received' | 'bounced';
export const PHONE_OUTCOMES: Outcome[] = ['reached', 'no_answer', 'busy', 'voicemail_left', 'line_closed', 'wrong_number'];
export const WRITTEN_OUTCOMES: Outcome[] = ['sent', 'reply_received', 'bounced'];

export type AppointmentKind = 'first_consultation' | 'diagnostics' | 'follow_up' | 'other';
export const APPOINTMENT_KINDS: AppointmentKind[] = ['first_consultation', 'diagnostics', 'follow_up', 'other'];

export type QueueGroup = 'due' | 'reachable' | 'unknown' | 'open' | 'no_answer' | 'future';

export interface Phone {
  id?: number;
  label: string;
  number: string;
  is_primary: boolean;
}

export interface Email {
  id?: number;
  label: string;
  email: string;
}

export interface Hours {
  kind: 'phone' | 'opening';
  weekday: number; // 1 = Monday ... 7 = Sunday
  opens: string; // HH:MM
  closes: string;
  note: string;
}

export interface ContactCampaign {
  id: number;
  title: string;
  status: CampaignStatus;
  entry_id: number;
  entry_status: EntryStatus;
}

export interface ContactInput {
  kind: ContactKind;
  name: string;
  organization: string;
  specialty: string;
  website: string;
  street: string;
  postal_code: string;
  city: string;
  country: string;
  notes: string;
  phones: Phone[];
  emails: Email[];
  hours: Hours[];
}

export interface Contact extends ContactInput {
  id: number;
  campaigns: ContactCampaign[];
  created_at: string;
  updated_at: string;
}

export interface Campaign {
  id: number;
  title: string;
  goal: string;
  person_id: number | null;
  person_name: string | null;
  status: CampaignStatus;
  followup_days_email: number;
  started_at: string;
  closed_at: string | null;
  result_note: string;
  created_by_user_id: number | null;
  created_at: string;
  updated_at: string;
}

export interface CampaignSummary extends Campaign {
  counts: Record<EntryStatus, number>;
  entries_total: number;
  attempts: number;
  appointment_count: number;
  next_due_at: string | null;
  due_now: number;
}

export interface AttemptSummary {
  occurred_at: string;
  channel: Channel;
  outcome: Outcome;
  spoken_with: string;
  notes: string;
}

export interface Entry {
  id: number;
  campaign_id: number;
  contact_id: number;
  status: EntryStatus;
  priority: number;
  next_action_at: string | null;
  waitlist_position: number | null;
  waitlist_estimate: string;
  note: string;
  sort_order: number;
  created_at: string;
  updated_at: string;
  attempts: number;
  last_attempt: AttemptSummary | null;
  contact: Contact;
}

export interface Appointment {
  id: number;
  entry_id: number;
  event_id: number | null;
  attempt_id: number | null;
  kind: AppointmentKind;
  starts_at: string;
  ends_at: string;
  location: string;
  notes: string;
  created_at: string;
  event_deleted: boolean;
  event_title: string | null;
  contact_id: number;
  contact_name: string;
  campaign_id: number;
}

export interface CampaignDetail extends CampaignSummary {
  entries: Entry[];
  appointments: Appointment[];
}

export interface Attempt {
  id: number;
  entry_id: number;
  occurred_at: string;
  channel: Channel;
  direction: 'outbound' | 'inbound';
  used_value: string;
  outcome: Outcome;
  spoken_with: string;
  duration_minutes: number | null;
  notes: string;
  new_status: EntryStatus | null;
  next_action_at: string | null;
  created_by_user_id: number | null;
  author_name: string | null;
  created_at: string;
  updated_at: string;
  edited: boolean;
  contact_id: number;
  contact_name: string;
  contact_specialty: string;
  contact_city: string;
}

export interface QueueItem {
  entry_id: number;
  campaign_id: number;
  campaign_title: string;
  group: QueueGroup;
  due: boolean;
  status: EntryStatus;
  priority: number;
  next_action_at: string | null;
  reachable_now: boolean | null;
  window_closes: string | null;
  next_window: string | null;
  hours_today: string[];
  attempts: number;
  last_attempt: AttemptSummary | null;
  note: string;
  waitlist_position: number | null;
  waitlist_estimate: string;
  contact: Contact;
}

export interface AttemptDefault {
  status: EntryStatus;
  next_action_at: string | null;
}

export interface DuplicateMatch {
  contact_id?: number;
  line?: number;
  name: string;
  reason: 'phone' | 'website' | 'name';
  in_campaign: boolean;
}

export interface ImportRow {
  line: number;
  contact: ContactInput;
  errors: string[];
  warnings: string[];
  duplicates: DuplicateMatch[];
}

export interface ImportCommitRow {
  contact: ContactInput;
  existing_contact_id?: number | null;
  skip?: boolean;
}

export interface ImportResult {
  created: number;
  reused: number;
  added: number;
  skipped: number;
  contact_ids: number[];
}

export const emptyContact = (): ContactInput => ({
  kind: 'practice',
  name: '',
  organization: '',
  specialty: '',
  website: '',
  street: '',
  postal_code: '',
  city: '',
  country: '',
  notes: '',
  phones: [{ label: '', number: '', is_primary: true }],
  emails: [],
  hours: [],
});
