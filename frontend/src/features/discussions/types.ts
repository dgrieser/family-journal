export type Topic = 'school' | 'health' | 'holidays' | 'money' | 'other';
export const TOPICS: Topic[] = ['school', 'health', 'holidays', 'money', 'other'];

export type DiscussionStatus = 'open' | 'closed';

export interface Participant {
  user_id: number;
  email: string;
  display_name: string | null;
}

export interface Discussion {
  id: number;
  title: string;
  topic: Topic;
  status: DiscussionStatus;
  result_note: string | null;
  person_id: number | null;
  person_name: string | null;
  related_type: string | null;
  related_id: number | null;
  created_by: number | null;
  closed_by: number | null;
  closed_at: string | null;
  last_message_at: string | null;
  created_at: string;
  updated_at: string;
  message_count: number;
  unread: number;
  participants: Participant[];
}

export interface DiscussionMessage {
  id: number;
  discussion_id: number;
  user_id: number | null;
  kind: 'message' | 'closed' | 'reopened';
  text: string;
  created_at: string;
  author: string;
}

export interface DiscussionDetail extends Discussion {
  messages: DiscussionMessage[];
  /** May change participants. */
  can_manage: boolean;
  /** May write, close and reopen. */
  can_post: boolean;
}

export const topicTone = (t: Topic) =>
  t === 'school' ? 'blue' : t === 'health' ? 'green' : t === 'holidays' ? 'sky' : t === 'money' ? 'amber' : 'stone';
