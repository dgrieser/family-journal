export interface Participant {
  person_id: number | null;
  user_id: number | null;
  name: string;
}

export type ConfirmationStatus = 'pending' | 'accepted' | 'declined';

export interface Confirmation {
  user_id: number;
  name: string;
  status: ConfirmationStatus;
  comment: string | null;
  requested_by: number | null;
  requested_at: string;
  decided_at: string | null;
}

export type EventSource = 'manual' | 'holiday' | 'campaign' | 'timetable' | 'external' | 'handover';

/** One expanded occurrence (GET /events). Times are RFC 3339 UTC. */
export interface Occurrence {
  id: number;
  occurrence_start: string;
  start: string;
  end: string;
  all_day: boolean;
  title: string;
  description: string | null;
  location: string | null;
  category: string | null;
  color: string | null;
  visibility: 'family' | 'private';
  source: EventSource;
  contact_id: number | null;
  rrule: string | null;
  series: boolean;
  modified: boolean;
  read_only: boolean;
  can_edit: boolean;
  participants: Participant[];
  confirmations: Confirmation[];
  reminders: number[];
  attachment_count: number;
  created_by: number | null;
  updated_by: number | null;
  created_at: string;
  updated_at: string;
}

export interface EventFile {
  id: number;
  name: string;
  type: string;
  size: number;
  created_at: string;
}

/** GET /events/:id */
export interface EventDetail extends Occurrence {
  attachments: EventFile[];
}

export type EditScope = 'this' | 'following' | 'all';

/** Body of POST/PUT /events. Local times are naive "YYYY-MM-DDTHH:mm" in the family timezone. */
export interface EventInput {
  title: string;
  description: string | null;
  location: string | null;
  start: string;
  end: string;
  all_day: boolean;
  rrule: string;
  category: string | null;
  color: string | null;
  visibility: 'family' | 'private';
  person_ids: number[];
  user_ids: number[];
  reminders: number[];
  scope?: EditScope;
  occurrence_start?: string;
}

export interface PendingConfirmation {
  event_id: number;
  title: string;
  start: string;
  end: string;
  all_day: boolean;
  series: boolean;
  requested_by: number | null;
  requested_by_name: string;
  requested_at: string;
}

export interface Holiday {
  date_from: string;
  date_to: string;
  name: string;
  type: 'public' | 'school';
}

export interface FeedFilter {
  person_ids: number[];
  categories: string[];
  include_private: boolean;
}

export interface Feed {
  id: number;
  user_id: number;
  name: string;
  filter: FeedFilter;
  last_used_at: string | null;
  created_at: string;
}

export interface ExternalCalendar {
  id: number;
  user_id: number;
  owner_name: string;
  name: string;
  url?: string;
  color: string | null;
  visibility: 'family' | 'private';
  last_sync_at: string | null;
  last_error: string | null;
  event_count: number;
  created_at: string;
}
