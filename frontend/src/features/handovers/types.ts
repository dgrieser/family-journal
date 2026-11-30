export type Direction = 'take' | 'return';

export interface HandoverItem {
  id: number;
  text: string;
  direction: Direction;
  checked: boolean;
  sort_order: number;
}

export interface Handover {
  id: number;
  person_id: number | null;
  person_name: string | null;
  from_user_id: number | null;
  from_name: string | null;
  to_user_id: number | null;
  to_name: string | null;
  scheduled_at: string;
  location: string | null;
  event_id: number | null;
  status: 'planned' | 'done';
  sleep: string | null;
  health: string | null;
  medication: string | null;
  homework: string | null;
  mood: string | null;
  notes: string | null;
  done_at: string | null;
  done_by_user_id: number | null;
  post_id: number | null;
  created_by_user_id: number | null;
  open_items: number;
  total_items: number;
  items?: HandoverItem[];
}

export const STATUS_FIELDS = ['sleep', 'health', 'medication', 'homework', 'mood'] as const;
export type StatusField = (typeof STATUS_FIELDS)[number];

/** Body of POST/PUT /handovers. */
export const handoverBody = (h: Handover, patch: Partial<Record<StatusField | 'notes', string | null>> = {}) => ({
  person_id: h.person_id,
  from_user_id: h.from_user_id,
  to_user_id: h.to_user_id,
  scheduled_at: h.scheduled_at,
  location: h.location,
  sleep: h.sleep,
  health: h.health,
  medication: h.medication,
  homework: h.homework,
  mood: h.mood,
  notes: h.notes,
  add_to_calendar: h.event_id != null,
  ...patch,
});
