export const CATEGORIES = ['medical_report', 'prescription', 'school', 'authority', 'insurance', 'court', 'contract', 'other'] as const;
export type Category = (typeof CATEGORIES)[number];

export interface Folder {
  id: number;
  parent_id: number | null;
  name: string;
  person_id: number | null;
  /** Effective flag (own or inherited). */
  parents_only: boolean;
  own_parents_only: boolean;
  system_key: string | null;
  document_count: number;
}

export interface DocumentItem {
  id: number;
  folder_id: number;
  title: string;
  category: Category;
  document_date: string | null;
  file_id: number | null;
  tags: string[];
  notes: string | null;
  created_by_user_id: number | null;
  created_at: string;
  updated_at: string;
  file: { name: string; type: string; size: number } | null;
}

export interface DocumentMeta {
  folder_id: number;
  title: string;
  category: Category;
  document_date: string | null;
  tags: string[];
  notes: string | null;
}

export interface DocumentFilter {
  folder_id?: number;
  q?: string;
  category?: string;
  tag?: string;
  from?: string;
  to?: string;
}
