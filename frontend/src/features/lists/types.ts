export type ListKind = 'packing' | 'shopping' | 'wishlist' | 'todo';
export type ListVisibility = 'family' | 'parents' | 'private';

export const LIST_KINDS: ListKind[] = ['todo', 'shopping', 'packing', 'wishlist'];
export const LIST_VISIBILITIES: ListVisibility[] = ['family', 'parents', 'private'];

export interface TodoList {
  id: number;
  title: string;
  kind: ListKind;
  visibility: ListVisibility;
  pinned: boolean;
  person_id: number | null;
  person_name: string | null;
  created_by_user_id: number | null;
  created_at: string;
  updated_at: string;
  open_count: number;
  total_count: number;
}

export interface ListItem {
  id: number;
  list_id: number;
  text: string;
  quantity: string | null;
  done: boolean;
  done_by_user_id: number | null;
  done_at: string | null;
  assignee_user_id: number | null;
  due_at: string | null;
  remind_at: string | null;
  sort_order: number;
  created_by_user_id: number | null;
}

export interface ListTemplate {
  id: number;
  title: string;
  kind: ListKind;
  item_count: number;
  items?: { id: number; text: string; quantity: string | null }[];
}

/** Public share view (GET /public/share/:token, target type "list"). */
export interface PublicList {
  title: string;
  kind: ListKind;
  items: { id: number; text: string; quantity: string | null; done: boolean }[];
}
