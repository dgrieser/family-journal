export type IncidentCategory = 'handover' | 'communication' | 'agreement' | 'health' | 'school' | 'behavior' | 'safety' | 'other';
export const CATEGORIES: IncidentCategory[] = ['handover', 'communication', 'agreement', 'health', 'school', 'behavior', 'safety', 'other'];

export interface IncidentPerson {
  id: number;
  name: string;
  is_child: boolean;
}

export interface IncidentFile {
  id: number;
  name: string;
  type: string;
  size: number;
  created_at: string;
}

export interface Incident {
  id: number;
  occurred_at: string;
  location: string | null;
  person_ids: number[];
  persons: IncidentPerson[];
  category: IncidentCategory;
  original_text: string;
  factual_text: string | null;
  created_at: string;
  updated_at: string;
  attachment_count: number;
  attachments?: IncidentFile[];
}

export interface FactualResult {
  protocol: string;
  facts: string[];
  omitted_judgements: string[];
}
